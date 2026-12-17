package mcpserver

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/tracker"
)

// getTaskByTool is the task id as get_task answers it.
func getTaskByTool(t *testing.T, cs *mcp.ClientSession, id string) taskJSON {
	t.Helper()
	return resultOf[taskJSON](t, call(t, cs, "get_task", map[string]any{"id": id}))
}

func TestGetTask(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD",
		tracker.NewTask{Summary: "Parent"},
		tracker.NewTask{
			Summary: "Child", Description: "Details", Status: tracker.StatusInReview,
			Links: []tracker.NewLink{{Kind: tracker.LinkParent, TaskID: "BRD-1"}},
		},
	)
	if _, err := ts.deps.Service.AddComment("BRD-2", "alice", "Looks good"); err != nil {
		t.Fatal(err)
	}
	cs := session(t, ts.Server)

	got := getTaskByTool(t, cs, "BRD-2")
	stored, err := ts.deps.Service.Task("BRD-2")
	if err != nil {
		t.Fatal(err)
	}
	if want := toTask(stored); mustJSON(t, got) != mustJSON(t, want) {
		t.Errorf("get_task = %s, want %s", mustJSON(t, got), mustJSON(t, want))
	}
	wantLink := linkedTaskJSON{Kind: "parent", ID: "BRD-1", Summary: "Parent", Status: "todo"}
	if got.Description != "Details" || len(got.Links) != 1 || got.Links[0] != wantLink {
		t.Errorf("description, links = %q, %+v; want Details and %+v", got.Description, got.Links, wantLink)
	}
	if len(got.Comments) != 1 || got.Comments[0].Author != "alice" || got.Comments[0].Body != "Looks good" {
		t.Errorf("comments = %+v, want alice's", got.Comments)
	}
}

func TestGetTaskNotFound(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD")
	cs := session(t, ts.Server)

	got := errorOf(t, call(t, cs, "get_task", map[string]any{"id": "BRD-9"}))
	if got.Code != "not_found" {
		t.Errorf("error = %+v, want not_found", got)
	}
}

func TestCreateTaskDefaultsToTodoAtTheEndOfTheColumn(t *testing.T) {
	t.Parallel()
	for name, args := range map[string]map[string]any{
		"status left out": {"project_key": "BRD", "summary": "New"},
		"status null":     {"project_key": "BRD", "summary": "New", "status": nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer()
			ts.seedProject(t, "BRD", tracker.NewTask{Summary: "First"})
			cs := session(t, ts.Server)

			got := resultOf[taskJSON](t, call(t, cs, "create_task", args))
			if got.ID != "BRD-2" || got.Summary != "New" || got.Status != "todo" || got.Rank != 1 || got.Description != "" {
				t.Errorf("created %+v, want BRD-2 New, todo at rank 1", got)
			}
			if stored := getTaskByTool(t, cs, "BRD-2"); mustJSON(t, stored) != mustJSON(t, got) {
				t.Errorf("stored %s, returned %s", mustJSON(t, stored), mustJSON(t, got))
			}
		})
	}
}

func TestCreateTaskWithAStatusAndDescription(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD",
		tracker.NewTask{Summary: "Todo"},
		tracker.NewTask{Summary: "Done", Status: tracker.StatusDone},
	)
	cs := session(t, ts.Server)

	got := resultOf[taskJSON](t, call(t, cs, "create_task", map[string]any{
		"project_key": "BRD", "summary": "New", "description": "Why", "status": "done",
	}))
	if got.Status != "done" || got.Rank != 1 || got.Description != "Why" {
		t.Errorf("created %+v, want done at rank 1 with its description", got)
	}
}

func TestCreateTaskWithLinks(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD",
		tracker.NewTask{Summary: "Old parent"},
		tracker.NewTask{Summary: "Child", Links: []tracker.NewLink{{Kind: tracker.LinkParent, TaskID: "BRD-1"}}},
		tracker.NewTask{Summary: "Blocker"},
		tracker.NewTask{Summary: "Parent"},
	)
	cs := session(t, ts.Server)

	got := resultOf[taskJSON](t, call(t, cs, "create_task", map[string]any{
		"project_key": "BRD", "summary": "New", "links": []map[string]any{
			{"kind": "parent", "task_id": "BRD-4"},
			{"kind": "child", "task_id": "BRD-2"},
			{"kind": "blocked_by", "task_id": "BRD-3"},
		},
	}))
	want := []linkedTaskJSON{
		{Kind: "parent", ID: "BRD-4", Summary: "Parent", Status: "todo"},
		{Kind: "child", ID: "BRD-2", Summary: "Child", Status: "todo"},
		{Kind: "blocked_by", ID: "BRD-3", Summary: "Blocker", Status: "todo"},
	}
	if mustJSON(t, got.Links) != mustJSON(t, want) {
		t.Errorf("links = %s, want %s", mustJSON(t, got.Links), mustJSON(t, want))
	}
	// The child link replaced BRD-2's parent.
	if old := getTaskByTool(t, cs, "BRD-1"); len(old.Links) != 0 {
		t.Errorf("old parent still has links %+v", old.Links)
	}
}

func TestCreateTaskFailuresCreateNothing(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD", tracker.NewTask{Summary: "Existing"})
	cs := session(t, ts.Server)

	tests := []struct {
		name string
		args map[string]any
		code string
	}{
		{"link to an unknown task", map[string]any{"project_key": "BRD", "summary": "New", "links": []map[string]any{
			{"kind": "child", "task_id": "BRD-1"},
			{"kind": "blocks", "task_id": "BRD-9"},
		}}, "invalid"},
		{"empty summary", map[string]any{"project_key": "BRD", "summary": " "}, "invalid"},
		{"unknown project", map[string]any{"project_key": "NOPE", "summary": "New"}, "not_found"},
	}
	for _, tt := range tests {
		if got := errorOf(t, call(t, cs, "create_task", tt.args)); got.Code != tt.code {
			t.Errorf("%s: error = %+v, want %s", tt.name, got, tt.code)
		}
	}
	board, err := ts.deps.Service.Board("BRD")
	if err != nil {
		t.Fatal(err)
	}
	if n := len(board.Columns[0].Tasks); n != 1 || board.Project.NextTaskNumber != 2 {
		t.Errorf("todo has %d tasks, next number %d; want 1 and 2", n, board.Project.NextTaskNumber)
	}
	if got := getTaskByTool(t, cs, "BRD-1"); len(got.Links) != 0 {
		t.Errorf("BRD-1 has links %+v", got.Links)
	}
}

func TestCreateTaskDescriptionExplainsEveryLinkKind(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)

	got := listedTool(t, cs, "create_task").Description
	for _, k := range tracker.LinkKinds {
		if want := "- " + string(k) + ": " + linkSentences[k] + "\n"; !strings.Contains(got, want) {
			t.Errorf("description lacks %q", want)
		}
	}
}

func TestCreateTaskDescriptionSaysToConfirmBeforeReplacingAParent(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)

	got := listedTool(t, cs, "create_task").Description
	want := "Before adding a child link, use get_task to check whether the other task (task_id) already has a " +
		"parent, and if it does, confirm with the user before replacing it."
	if !strings.Contains(got, want) {
		t.Errorf("create_task description %q lacks %q", got, want)
	}
}

// updateTaskServer has BRD-1 in todo, with a description, ahead of BRD-2, and BRD-3 in done. The clock has moved
// on since, so a write sets a new updated_at.
func updateTaskServer(t *testing.T) *testServer {
	t.Helper()
	ts := newTestServer()
	// Nanoseconds, so that a base_updated_at that loses precision would conflict.
	ts.clock.Advance(123456789 * time.Nanosecond)
	ts.seedProject(t, "BRD",
		tracker.NewTask{Summary: "One", Description: "First"},
		tracker.NewTask{Summary: "Two"},
		tracker.NewTask{Summary: "Three", Status: tracker.StatusDone},
	)
	ts.clock.Advance(time.Minute)
	return ts
}

func TestUpdateTaskChangesOnlyTheGivenFields(t *testing.T) {
	t.Parallel()
	tests := []struct {
		field, value string
		change       func(*taskJSON)
	}{
		{"summary", "Renamed", func(w *taskJSON) { w.Summary = "Renamed" }},
		{"description", "Rewritten", func(w *taskJSON) { w.Description = "Rewritten" }},
		{"description", "", func(w *taskJSON) { w.Description = "" }},
		// The end of the new column is after BRD-3.
		{"status", "done", func(w *taskJSON) { w.Status, w.Rank = "done", 1 }},
	}
	for _, tt := range tests {
		t.Run(tt.field+" "+tt.value, func(t *testing.T) {
			t.Parallel()
			ts := updateTaskServer(t)
			cs := session(t, ts.Server)
			before := getTaskByTool(t, cs, "BRD-1")

			got := resultOf[taskJSON](t, call(t, cs, "update_task", map[string]any{
				"id": "BRD-1", tt.field: tt.value, "base_updated_at": before.UpdatedAt.Format(time.RFC3339Nano),
			}))
			want := before
			want.UpdatedAt = ts.clock.Now()
			tt.change(&want)
			if mustJSON(t, got) != mustJSON(t, want) {
				t.Errorf("update_task = %s, want %s", mustJSON(t, got), mustJSON(t, want))
			}
			if stored := getTaskByTool(t, cs, "BRD-1"); mustJSON(t, stored) != mustJSON(t, want) {
				t.Errorf("stored %s, want %s", mustJSON(t, stored), mustJSON(t, want))
			}
		})
	}
}

func TestUpdateTaskNullFieldsChangeNothing(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD", tracker.NewTask{Summary: "One", Description: "First", Status: tracker.StatusInReview})
	// The clock has moved on, so a write would set a new updated_at.
	ts.clock.Advance(time.Minute)
	cs := session(t, ts.Server)
	before := getTaskByTool(t, cs, "BRD-1")

	// A nil map value is sent as an explicit null, which is not the same as leaving the field out.
	got := resultOf[taskJSON](t, call(t, cs, "update_task", map[string]any{
		"id": "BRD-1", "summary": nil, "description": nil, "status": nil,
		"base_updated_at": before.UpdatedAt.Format(time.RFC3339Nano),
	}))
	if mustJSON(t, got) != mustJSON(t, before) {
		t.Errorf("update_task = %s, want %s", mustJSON(t, got), mustJSON(t, before))
	}
	if stored := getTaskByTool(t, cs, "BRD-1"); mustJSON(t, stored) != mustJSON(t, before) {
		t.Errorf("stored %s, want %s", mustJSON(t, stored), mustJSON(t, before))
	}
}

func TestUpdateTaskConflict(t *testing.T) {
	t.Parallel()
	ts := updateTaskServer(t)
	cs := session(t, ts.Server)
	base := getTaskByTool(t, cs, "BRD-1").UpdatedAt.Format(time.RFC3339Nano)
	other := "Changed elsewhere"
	at, err := time.Parse(time.RFC3339Nano, base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ts.deps.Service.PatchTask("BRD-1", tracker.TaskPatch{Summary: &other, BaseUpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	stored := getTaskByTool(t, cs, "BRD-1")

	got := errorOf(t, call(t, cs, "update_task", map[string]any{"id": "BRD-1", "summary": "Mine", "base_updated_at": base}))
	if got.Code != "conflict" || got.Current == nil {
		t.Fatalf("error = %+v, want conflict with current", got)
	}
	if mustJSON(t, *got.Current) != mustJSON(t, stored) {
		t.Errorf("current = %s, want %s", mustJSON(t, *got.Current), mustJSON(t, stored))
	}
	if now := getTaskByTool(t, cs, "BRD-1"); now.Summary != other {
		t.Errorf("summary = %q after a conflict, want %q", now.Summary, other)
	}

	// Overwriting is a resend with current's updated_at.
	overwritten := resultOf[taskJSON](t, call(t, cs, "update_task", map[string]any{
		"id": "BRD-1", "summary": "Mine", "base_updated_at": got.Current.UpdatedAt.Format(time.RFC3339Nano),
	}))
	if overwritten.Summary != "Mine" {
		t.Errorf("summary = %q after overwriting, want Mine", overwritten.Summary)
	}
}

func TestStatusMoveMakesUpdatedAtStale(t *testing.T) {
	t.Parallel()
	ts := updateTaskServer(t)
	cs := session(t, ts.Server)
	base := getTaskByTool(t, cs, "BRD-1").UpdatedAt.Format(time.RFC3339Nano)
	update := func(summary, base string) *mcp.CallToolResult {
		return call(t, cs, "update_task", map[string]any{"id": "BRD-1", "summary": summary, "base_updated_at": base})
	}

	// A reorder within the column doesn't change updated_at.
	confirmationOf(t, call(t, cs, "move_task", map[string]any{"id": "BRD-1", "status": "todo"}))
	base = resultOf[taskJSON](t, update("Reordered", base)).UpdatedAt.Format(time.RFC3339Nano)

	ts.clock.Advance(time.Minute)
	confirmationOf(t, call(t, cs, "move_task", map[string]any{"id": "BRD-1", "status": "in_progress"}))
	if got := errorOf(t, update("Moved", base)); got.Code != "conflict" {
		t.Errorf("error = %+v, want conflict", got)
	}
	resultOf[taskJSON](t, update("Moved", getTaskByTool(t, cs, "BRD-1").UpdatedAt.Format(time.RFC3339Nano)))
}

func TestMoveAndUpdateTaskDescriptionsSayWhereUpdatedAtComesFrom(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)

	const stale = "A change of status changes the task's updated_at (a reorder within the column doesn't), " +
		"so call get_task again before update_task, and base your changes on what it returns."
	if got := listedTool(t, cs, "move_task").Description; !strings.Contains(got, stale) {
		t.Errorf("move_task description %q lacks %q", got, stale)
	}
	const source = "from the latest result of get_task, create_task or update_task"
	update := listedTool(t, cs, "update_task")
	if !strings.Contains(update.Description, source) {
		t.Errorf("update_task description %q lacks %q", update.Description, source)
	}
	if got := mustJSON(t, update.InputSchema); !strings.Contains(got, source) {
		t.Errorf("update_task input schema %s lacks %q", got, source)
	}
}

func TestUpdateTaskErrors(t *testing.T) {
	t.Parallel()
	ts := updateTaskServer(t)
	cs := session(t, ts.Server)
	base := getTaskByTool(t, cs, "BRD-1").UpdatedAt.Format(time.RFC3339Nano)

	tests := []struct {
		name string
		args map[string]any
		code string
	}{
		{"malformed base", map[string]any{"id": "BRD-1", "summary": "New", "base_updated_at": "yesterday"}, "invalid"},
		{"empty base", map[string]any{"id": "BRD-1", "summary": "New", "base_updated_at": ""}, "invalid"},
		{"empty summary", map[string]any{"id": "BRD-1", "summary": "", "base_updated_at": base}, "invalid"},
		{"unknown task", map[string]any{"id": "BRD-9", "summary": "New", "base_updated_at": base}, "not_found"},
	}
	for _, tt := range tests {
		if got := errorOf(t, call(t, cs, "update_task", tt.args)); got.Code != tt.code {
			t.Errorf("%s: error = %+v, want %s", tt.name, got, tt.code)
		}
	}
	if now := getTaskByTool(t, cs, "BRD-1"); now.Summary != "One" {
		t.Errorf("summary = %q after failed updates, want One", now.Summary)
	}
	// The schema requires base_updated_at.
	schemaRejectionOf(t, call(t, cs, "update_task", map[string]any{"id": "BRD-1", "summary": "New"}))
}

func TestTaskToolAnnotations(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)
	checkAnnotations(t, cs, "get_task", readOnly())
	checkAnnotations(t, cs, "create_task", writes())
	checkAnnotations(t, cs, "update_task", writes())
	checkAnnotations(t, cs, "delete_task", destructive())
	checkAnnotations(t, cs, "move_task", writes())
}

// moveDeleteColumn is the IDs of BRD's column status, from the top.
func moveDeleteColumn(t *testing.T, ts *testServer, status tracker.Status) []string {
	t.Helper()
	b, err := ts.deps.Service.Board("BRD")
	if err != nil {
		t.Fatalf("load board: %v", err)
	}
	var ids []string
	for _, c := range b.Columns {
		if c.Status != status {
			continue
		}
		for _, task := range c.Tasks {
			ids = append(ids, task.ID)
		}
	}
	return ids
}

func TestDeleteTask(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD",
		tracker.NewTask{Summary: "One"},
		tracker.NewTask{Summary: "Two", Links: []tracker.NewLink{{Kind: tracker.LinkBlocks, TaskID: "BRD-1"}}},
	)
	cs := session(t, ts.Server)

	if got, want := confirmationOf(t, call(t, cs, "delete_task", map[string]any{"id": "BRD-1"})), "Deleted BRD-1."; got != want {
		t.Errorf("confirmation = %q, want %q", got, want)
	}
	if _, err := ts.deps.Service.Task("BRD-1"); !errors.Is(err, tracker.ErrNotFound) {
		t.Errorf("load deleted task: err = %v, want ErrNotFound", err)
	}
	other, err := ts.deps.Service.Task("BRD-2")
	if err != nil {
		t.Fatalf("load BRD-2: %v", err)
	}
	if len(other.Links) != 0 {
		t.Errorf("BRD-2 links = %v, want none", other.Links)
	}
}

func TestDeleteTaskNotFound(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD")
	cs := session(t, ts.Server)

	got := errorOf(t, call(t, cs, "delete_task", map[string]any{"id": "BRD-9"}))
	if got.Code != "not_found" {
		t.Errorf("error = %+v, want code not_found", got)
	}
}

func TestMoveTask(t *testing.T) {
	t.Parallel()
	// BRD-1 is moved. BRD-2 and BRD-3 are in progress.
	todo, doing := tracker.StatusTodo, tracker.StatusInProgress
	tests := []struct {
		name  string
		args  map[string]any
		reply string
		todo  []string
		doing []string
	}{
		{
			name:  "to the top",
			args:  map[string]any{"status": "in_progress", "position": 0},
			reply: "Moved BRD-1 to in_progress at position 0.",
			todo:  []string{"BRD-4", "BRD-5"},
			doing: []string{"BRD-1", "BRD-2", "BRD-3"},
		},
		{
			name:  "to a position",
			args:  map[string]any{"status": "in_progress", "position": 1},
			reply: "Moved BRD-1 to in_progress at position 1, or the end of the column if it is shorter.",
			todo:  []string{"BRD-4", "BRD-5"},
			doing: []string{"BRD-2", "BRD-1", "BRD-3"},
		},
		{
			name:  "without a position",
			args:  map[string]any{"status": "in_progress"},
			reply: "Moved BRD-1 to the end of in_progress.",
			todo:  []string{"BRD-4", "BRD-5"},
			doing: []string{"BRD-2", "BRD-3", "BRD-1"},
		},
		{
			name:  "with a null position",
			args:  map[string]any{"status": "in_progress", "position": nil},
			reply: "Moved BRD-1 to the end of in_progress.",
			todo:  []string{"BRD-4", "BRD-5"},
			doing: []string{"BRD-2", "BRD-3", "BRD-1"},
		},
		{
			name:  "past the end",
			args:  map[string]any{"status": "in_progress", "position": 99},
			reply: "Moved BRD-1 to in_progress at position 99, or the end of the column if it is shorter.",
			todo:  []string{"BRD-4", "BRD-5"},
			doing: []string{"BRD-2", "BRD-3", "BRD-1"},
		},
		{
			name:  "before the top",
			args:  map[string]any{"status": "in_progress", "position": -3},
			reply: "Moved BRD-1 to in_progress at position 0.",
			todo:  []string{"BRD-4", "BRD-5"},
			doing: []string{"BRD-1", "BRD-2", "BRD-3"},
		},
		{
			// The position is counted without BRD-1, so 1 is between the other two.
			name:  "within the column",
			args:  map[string]any{"status": "todo", "position": 1},
			reply: "Moved BRD-1 to todo at position 1, or the end of the column if it is shorter.",
			todo:  []string{"BRD-4", "BRD-1", "BRD-5"},
			doing: []string{"BRD-2", "BRD-3"},
		},
		{
			name:  "within the column without a position",
			args:  map[string]any{"status": "todo"},
			reply: "Moved BRD-1 to the end of todo.",
			todo:  []string{"BRD-4", "BRD-5", "BRD-1"},
			doing: []string{"BRD-2", "BRD-3"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ts := newTestServer()
			ts.seedProject(t, "BRD",
				tracker.NewTask{Summary: "One"},
				tracker.NewTask{Summary: "Two", Status: doing},
				tracker.NewTask{Summary: "Three", Status: doing},
				tracker.NewTask{Summary: "Four"},
				tracker.NewTask{Summary: "Five"},
			)
			cs := session(t, ts.Server)
			tt.args["id"] = "BRD-1"

			if got := confirmationOf(t, call(t, cs, "move_task", tt.args)); got != tt.reply {
				t.Errorf("confirmation = %q, want %q", got, tt.reply)
			}
			if got := moveDeleteColumn(t, ts, todo); !slices.Equal(got, tt.todo) {
				t.Errorf("todo = %v, want %v", got, tt.todo)
			}
			if got := moveDeleteColumn(t, ts, doing); !slices.Equal(got, tt.doing) {
				t.Errorf("in_progress = %v, want %v", got, tt.doing)
			}
		})
	}
}

func TestMoveTaskInvalidStatus(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD", tracker.NewTask{Summary: "One"})
	cs := session(t, ts.Server)

	got := schemaRejectionOf(t, call(t, cs, "move_task", map[string]any{"id": "BRD-1", "status": "blocked"}))
	if !strings.Contains(got, "status") {
		t.Errorf("rejection %q doesn't name status", got)
	}
	if got := moveDeleteColumn(t, ts, tracker.StatusTodo); !slices.Equal(got, []string{"BRD-1"}) {
		t.Errorf("todo = %v, want the task unmoved", got)
	}
}

func TestMoveTaskUnknownTask(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD")
	cs := session(t, ts.Server)

	got := errorOf(t, call(t, cs, "move_task", map[string]any{"id": "BRD-9", "status": "done"}))
	if got.Code != "not_found" {
		t.Errorf("error = %+v, want code not_found", got)
	}
}
