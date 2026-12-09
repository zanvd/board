package httpapi

import (
	"net/http"
	"testing"
)

func TestRouterNotFoundIsJSONWithoutRedirect(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	for _, path := range []string{
		"/", "/api/v1/nope", "/api/v2/info", "/api/v1/info/", "/api/v1/projects/", "/api/v1/projects/PROJ/",
		"/api/v1/projects/PROJ/board/", "/api/v1/../v1/info", "/api/v1/./info", "/api//v1/info",
		"/api/v1/projects/PROJ/x/../board",
	} {
		t.Run(path, func(t *testing.T) {
			rec := f.do("GET", path, "")
			wantError(t, rec, http.StatusNotFound, "not_found")
			if loc := rec.Header().Get("Location"); loc != "" {
				t.Errorf("Location = %q, want no redirect", loc)
			}
		})
	}
}

func TestRouterMethodNotAllowed(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct{ method, path, allow string }{
		{"POST", "/api/v1/info", "GET, HEAD"},
		{"DELETE", "/api/v1/projects", "GET, HEAD, POST"},
		{"POST", "/api/v1/projects/PROJ", "DELETE, GET, HEAD, PATCH"},
		{"OPTIONS", "/api/v1/info", "GET, HEAD"}, // without an Origin it isn't a preflight
	} {
		t.Run(c.method+" "+c.path, func(t *testing.T) {
			rec := f.do(c.method, c.path, "")
			wantError(t, rec, http.StatusMethodNotAllowed, "method_not_allowed")
			if got := rec.Header().Get("Allow"); got != c.allow {
				t.Errorf("Allow = %q, want %q", got, c.allow)
			}
		})
	}
}

func TestRouterPassesPathValues(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	body := wantJSON[projectSummaryJSON](t, f.do("GET", "/api/v1/projects/PROJ", ""), http.StatusOK)
	if body.Key != "PROJ" {
		t.Errorf("key = %q, want PROJ", body.Key)
	}
}
