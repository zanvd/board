package mcpserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"board/config"
	"board/tracker"
)

func TestToolErrorCodes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		err  error
		code string
	}{
		{"corrupt", fmt.Errorf("load: %w: %w", tracker.ErrCorrupt, tracker.ErrInvalid), "corrupt_data"},
		// sqlitestore wraps ErrInvalid first and ErrCorrupt after it; ErrCorrupt must still win.
		{"corrupt after invalid", fmt.Errorf(`tasks row "PROJ-3": %w: %w`, tracker.ErrInvalid, tracker.ErrCorrupt), "corrupt_data"},
		{"bad setting", fmt.Errorf(`settings table, row "x": %w`, config.ErrInvalid), "corrupt_data"},
		{"not found", fmt.Errorf("task %q: %w", "BRD-9", tracker.ErrNotFound), "not_found"},
		{"invalid", fmt.Errorf("summary must not be empty: %w", tracker.ErrInvalid), "invalid"},
		{"cycle", fmt.Errorf("add parent: %w", tracker.ErrCycle), "cycle"},
		{"exists", fmt.Errorf("project %q: %w", "BRD", tracker.ErrExists), "exists"},
		{"conflict", fmt.Errorf("patch: %w", tracker.ErrConflict), "conflict"},
		{"update check", fmt.Errorf("%w: %v", errUpstream, errors.New("dial tcp: refused")), "upstream_error"},
		{"anything else", errors.New("disk on fire"), "internal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := decodeToolError(t, toolError(tt.err))
			want := errorDetail{Code: tt.code, Message: tt.err.Error()}
			if got.Code != want.Code || got.Message != want.Message || got.Current != nil {
				t.Errorf("error = %+v, want %+v", got, want)
			}
		})
	}
}

func TestToolErrorConflictCarriesTheStoredTask(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 3, 4, 5, 6, 7, 123456789, time.FixedZone("CET", 3600))
	stored := tracker.TaskDetail{Task: tracker.Task{
		ID: "BRD-3", ProjectKey: "BRD", Number: 3, Summary: "Stored", Description: "theirs",
		Status: tracker.StatusInReview, Rank: 2, CreatedAt: at, UpdatedAt: at.Add(time.Minute),
	}}
	err := fmt.Errorf("update BRD-3: %w", &tracker.ConflictError{Current: stored})

	wrapped := toolError(err)
	if !errors.Is(wrapped, tracker.ErrConflict) {
		t.Errorf("tool error %v doesn't wrap ErrConflict", wrapped)
	}
	got := decodeToolError(t, wrapped)
	if got.Code != "conflict" || got.Message != err.Error() {
		t.Errorf("code, message = %q, %q; want conflict, %q", got.Code, got.Message, err.Error())
	}
	if got.Current == nil {
		t.Fatal("conflict carries no current task")
	}
	if want := toTask(stored); mustJSON(t, *got.Current) != mustJSON(t, want) {
		t.Errorf("current = %s, want %s", mustJSON(t, *got.Current), mustJSON(t, want))
	}
	if !got.Current.UpdatedAt.Equal(at.Add(time.Minute)) || got.Current.UpdatedAt.Location() != time.UTC {
		t.Errorf("current updated_at = %v, want %v in UTC", got.Current.UpdatedAt, at.Add(time.Minute))
	}
}

// TestToolErrorCurrentThatCannotBeEncoded drops the stored task rather than the error.
func TestToolErrorCurrentThatCannotBeEncoded(t *testing.T) {
	t.Parallel()
	far := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	err := &tracker.ConflictError{Current: tracker.TaskDetail{Task: tracker.Task{ID: "BRD-3", CreatedAt: far, UpdatedAt: far}}}
	got := decodeToolError(t, toolError(err))
	if got.Code != "conflict" || got.Message != err.Error() || got.Current != nil {
		t.Errorf("error = %+v, want conflict, %q and no current", got, err.Error())
	}
}

// decodeToolError decodes the text a tool error carries, which must be exactly the error body.
func decodeToolError(t *testing.T, err error) errorDetail {
	t.Helper()
	var raw map[string]map[string]json.RawMessage
	if jerr := json.Unmarshal([]byte(err.Error()), &raw); jerr != nil {
		t.Fatalf("tool error text %q isn't JSON: %v", err.Error(), jerr)
	}
	if len(raw) != 1 || raw["error"] == nil {
		t.Fatalf("tool error text %s isn't {\"error\":{...}}", err.Error())
	}
	var body errorBody
	if jerr := json.Unmarshal([]byte(err.Error()), &body); jerr != nil {
		t.Fatalf("decode tool error %q: %v", err.Error(), jerr)
	}
	return body.Error
}
