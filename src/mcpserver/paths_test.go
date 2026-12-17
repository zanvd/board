package mcpserver

import (
	"fmt"
	"maps"
	"testing"

	"board/tracker"
)

var (
	malformedTaskIDs    = []string{"", "BRD", "brd-1", "BRD-0", "BRD-01", "BRD-1 ", "BRD-99999999999999999999"}
	malformedKeys       = []string{"", "b", "brd", "1BRD", "BRD-1", "TOOLONGKEY1"}
	malformedCommentIDs = []int64{0, -1}
)

// TestMalformedPathValues covers every tool input that the HTTP API takes from the path. Some calls have
// another bad value too, which must not win: the HTTP API reads its path first.
func TestMalformedPathValues(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD", tracker.NewTask{Summary: "One"}, tracker.NewTask{Summary: "Two"})
	cs := session(t, ts.Server)

	const base = "2026-01-02T03:04:05Z"
	tests := []struct {
		tool  string
		input string // the input under test
		args  map[string]any
	}{
		{"get_task", "id", map[string]any{}},
		{"update_task", "id", map[string]any{"summary": "New", "base_updated_at": base}},
		{"update_task", "id", map[string]any{"summary": "", "base_updated_at": "yesterday"}},
		{"move_task", "id", map[string]any{"status": "done"}},
		{"delete_task", "id", map[string]any{}},
		{"add_comment", "id", map[string]any{"body": "Hello"}},
		{"add_comment", "id", map[string]any{"body": "", "author": ""}},
		{"edit_comment", "id", map[string]any{"comment_id": 1, "body": ""}},
		{"delete_comment", "id", map[string]any{"comment_id": 1}},
		{"add_link", "id", map[string]any{"kind": "blocks", "task_id": "BRD-2"}},
		{"add_link", "id", map[string]any{"kind": "blocks", "task_id": "nope"}},
		{"remove_link", "id", map[string]any{"kind": "blocks", "task_id": "BRD-2"}},
		{"remove_link", "task_id", map[string]any{"id": "BRD-1", "kind": "blocks"}},
		{"create_task", "project_key", map[string]any{"summary": "New"}},
		{"create_task", "project_key", map[string]any{"summary": ""}},
		{"get_project", "key", map[string]any{}},
		{"rename_project", "key", map[string]any{"name": "New"}},
		{"rename_project", "key", map[string]any{"name": ""}},
		{"delete_project", "key", map[string]any{}},
		{"get_board", "key", map[string]any{}},
		{"edit_comment", "comment_id", map[string]any{"id": "BRD-1", "body": "Hello"}},
		{"edit_comment", "comment_id", map[string]any{"id": "BRD-1", "body": ""}},
		{"delete_comment", "comment_id", map[string]any{"id": "BRD-1"}},
	}
	for _, tt := range tests {
		var values []any
		switch tt.input {
		case "id", "task_id":
			for _, v := range malformedTaskIDs {
				values = append(values, v)
			}
		case "key", "project_key":
			for _, v := range malformedKeys {
				values = append(values, v)
			}
		case "comment_id":
			for _, v := range malformedCommentIDs {
				values = append(values, v)
			}
		}
		for _, v := range values {
			args := maps.Clone(tt.args)
			args[tt.input] = v
			name := fmt.Sprintf("%s %s", tt.tool, mustJSON(t, args))
			if got := errorOf(t, call(t, cs, tt.tool, args)); got.Code != "not_found" {
				t.Errorf("%s: error = %+v, want not_found", name, got)
			}
		}
	}
}

// TestMalformedBodyTaskIDs covers the task IDs that the HTTP API takes from the body, which stay invalid.
func TestMalformedBodyTaskIDs(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD", tracker.NewTask{Summary: "One"})
	cs := session(t, ts.Server)

	for _, id := range malformedTaskIDs {
		calls := map[string]map[string]any{
			"add_link": {"id": "BRD-1", "kind": "blocks", "task_id": id},
			"create_task": {"project_key": "BRD", "summary": "New", "links": []map[string]any{
				{"kind": "blocks", "task_id": id},
			}},
		}
		for tool, args := range calls {
			if got := errorOf(t, call(t, cs, tool, args)); got.Code != "invalid" {
				t.Errorf("%s with task_id %q: error = %+v, want invalid", tool, id, got)
			}
		}
	}
}
