package mcpserver

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"board/tracker"
)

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

func TestMoveDeleteAnnotationsAndDescriptions(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)
	checkAnnotations(t, cs, "move_task", writes())
	checkAnnotations(t, cs, "delete_task", destructive())

	for name, wants := range map[string][]string{
		"move_task":   {"Priority means position in the column", "0 is the top"},
		"delete_task": {"Permanently deletes", "comments and links", "confirm with the user first"},
	} {
		got := listedTool(t, cs, name).Description
		for _, want := range wants {
			if !strings.Contains(got, want) {
				t.Errorf("%s description %q lacks %q", name, got, want)
			}
		}
	}
}
