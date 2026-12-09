package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"testing"

	"board/update"
)

func TestUpdateCheck(t *testing.T) {
	for _, c := range []struct {
		name string
		res  update.Result
		err  error
		want updateResultJSON
	}{
		{
			"newer",
			update.Result{Latest: "v0.2.0", URL: "https://example.com/r", Newer: true},
			nil,
			updateResultJSON{Current: "v0.1.0", Configured: true, Latest: "v0.2.0",
				URL: "https://example.com/r", Newer: true},
		},
		{
			"not configured",
			update.Result{},
			fmt.Errorf("wrapped: %w", update.ErrNotConfigured),
			updateResultJSON{Current: "v0.1.0"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			f.checker.res, f.checker.err = c.res, c.err
			if got := wantJSON[updateResultJSON](t, f.do("POST", "/api/v1/update-check", ""), http.StatusOK); got != c.want {
				t.Errorf("result = %+v, want %+v", got, c.want)
			}
		})
	}
	t.Run("upstream error", func(t *testing.T) {
		f := newFixture(t)
		f.checker.err = errors.New("github said 500")
		wantError(t, f.do("POST", "/api/v1/update-check", ""), http.StatusBadGateway, "upstream_error")
	})
	t.Run("GET never calls out", func(t *testing.T) {
		f := newFixture(t)
		wantError(t, f.do("GET", "/api/v1/update-check", ""), http.StatusMethodNotAllowed, "method_not_allowed")
		if f.checker.calls != 0 {
			t.Errorf("checker called %d times", f.checker.calls)
		}
	})
}
