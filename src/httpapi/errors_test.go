package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"board/config"
	"board/tracker"
)

func TestErrorMapping(t *testing.T) {
	for _, c := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"corrupt", fmt.Errorf("load: %w: %w", tracker.ErrCorrupt, tracker.ErrInvalid), 500, "corrupt_data"},
		{"corrupt wins in either order", fmt.Errorf("load: %w: %w", tracker.ErrInvalid, tracker.ErrCorrupt), 500, "corrupt_data"},
		{"invalid setting", fmt.Errorf("settings: %w", config.ErrInvalid), 500, "corrupt_data"},
		{"invalid setting wins over invalid", fmt.Errorf("%w: %w", tracker.ErrInvalid, config.ErrInvalid), 500, "corrupt_data"},
		{"not found", fmt.Errorf("task: %w", tracker.ErrNotFound), 404, "not_found"},
		{"invalid", fmt.Errorf("summary: %w", tracker.ErrInvalid), 422, "invalid"},
		{"cycle", fmt.Errorf("parent: %w", tracker.ErrCycle), 422, "cycle"},
		{"exists", fmt.Errorf("project: %w", tracker.ErrExists), 409, "exists"},
		{"conflict", fmt.Errorf("task: %w", tracker.ErrConflict), 409, "conflict"},
		{"conflict error", &tracker.ConflictError{}, 409, "conflict"},
		{"bad request", fmt.Errorf("body: %w", errBadRequest), 400, "bad_request"},
		{"method not allowed", errMethodNotAllowed, 405, "method_not_allowed"},
		{"too large", errTooLarge, 413, "too_large"},
		{"unsupported media type", errUnsupportedMedia, 415, "unsupported_media_type"},
		{"forbidden host", errForbiddenHost, 403, "forbidden_host"},
		{"forbidden origin", errForbiddenOrigin, 403, "forbidden_origin"},
		{"upstream", fmt.Errorf("check: %w", errUpstream), 502, "upstream_error"},
		{"unavailable", errUnavailable, 503, "unavailable"},
		{"anything else", errors.New("disk on fire"), 500, "internal"},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeError(rec, c.err)
			if rec.Code != c.status {
				t.Fatalf("status = %d, want %d", rec.Code, c.status)
			}
			rec.Header().Set("X-Content-Type-Options", "nosniff")
			got := wantError(t, rec, c.status, c.code)
			if got.Message != c.err.Error() {
				t.Errorf("message = %q, want the error text %q", got.Message, c.err.Error())
			}
		})
	}
}

// Store errors reach the client through the table. A store error from loading bad data is corrupt_data, not
// the caller's mistake; any other is internal.
func TestStoreErrorsThroughAnEndpoint(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	for _, c := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{
			"corrupt",
			fmt.Errorf(`tasks row "PROJ-3": invalid status "doing": %w: %w`, tracker.ErrCorrupt, tracker.ErrInvalid),
			500,
			"corrupt_data",
		},
		{"other", errors.New("disk I/O error"), 500, "internal"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f.store.FailOn(func(op, _ string) error {
				if op == "LoadTasks" {
					return c.err
				}
				return nil
			})
			defer f.store.FailOn(nil)
			got := wantError(t, f.do("GET", "/api/v1/projects", ""), c.status, c.code)
			if got.Message != "list projects: "+c.err.Error() {
				t.Errorf("message = %q", got.Message)
			}
		})
	}
}

func TestWriteJSONEncodingError(t *testing.T) {
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, map[string]any{"bad": make(chan int)})
	rec.Header().Set("X-Content-Type-Options", "nosniff")
	wantError(t, rec, http.StatusInternalServerError, "internal")
}
