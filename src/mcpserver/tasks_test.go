package mcpserver

import (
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

func TestGetCreateUpdateTaskAnnotations(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)
	checkAnnotations(t, cs, "get_task", readOnly())
	checkAnnotations(t, cs, "create_task", writes())
	checkAnnotations(t, cs, "update_task", writes())
}
