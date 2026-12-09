package httpapi

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestGuardHost(t *testing.T) {
	f := newFixture(t)
	for _, host := range []string{"localhost", "localhost:7878", "LocalHost:7878", "127.0.0.1", "127.0.0.1:7878", "[::1]", "[::1]:7878"} {
		t.Run("allowed "+host, func(t *testing.T) {
			req := newRequest("GET", "/api/v1/info", "")
			req.Host = host
			wantStatus(t, f.serve(req), http.StatusOK)
		})
	}
	for _, host := range []string{
		"evil.example", "evil.example:7878", "localhost.evil.example", "127.0.0.1.nip.io:7878", "",
		"::1", "localhost:", "localhost:x", "localhost:7878:7878", "[::1]x", "10.0.0.5:7878", "0.0.0.0:7878",
	} {
		t.Run("refused "+host, func(t *testing.T) {
			req := newRequest("GET", "/api/v1/info", "")
			req.Host = host
			wantError(t, f.serve(req), http.StatusForbidden, "forbidden_host")
		})
	}
}

func TestGuardRefusesForeignOrigins(t *testing.T) {
	f := newFixture(t)
	for _, origin := range []string{
		"https://evil.example", "null", "http://localhost.evil.example", "http://127.0.0.1.nip.io",
		"", "ftp://localhost", "http://localhost/", "http://localhost:5173/app", "http://user@localhost",
		"http://localhost?x", "http://localhost#x", "localhost:5173", "http://[::1", "http://localhost:x",
	} {
		t.Run(origin, func(t *testing.T) {
			req := newRequest("GET", "/api/v1/info", "")
			req.Header.Set("Origin", origin)
			rec := f.serve(req)
			wantError(t, rec, http.StatusForbidden, "forbidden_origin")
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
				t.Errorf("Access-Control-Allow-Origin = %q on a refused origin", got)
			}
		})
	}
	t.Run("two origins", func(t *testing.T) {
		req := newRequest("GET", "/api/v1/info", "")
		req.Header.Add("Origin", "http://localhost:5173")
		req.Header.Add("Origin", "https://evil.example")
		wantError(t, f.serve(req), http.StatusForbidden, "forbidden_origin")
	})
}

func TestGuardCORSForLoopbackOrigins(t *testing.T) {
	f := newFixture(t)
	for _, origin := range []string{"http://localhost:5173", "https://localhost", "http://127.0.0.1:8000", "http://[::1]:3000"} {
		t.Run(origin, func(t *testing.T) {
			req := newRequest("POST", "/api/v1/projects", `{"key":"PROJ","name":"Project"}`)
			req.Header.Set("Origin", origin)
			rec := f.serve(req)
			wantStatus(t, rec, http.StatusCreated)
			h := rec.Header()
			for name, want := range map[string]string{
				"Access-Control-Allow-Origin":   origin,
				"Access-Control-Expose-Headers": "Location",
				"Vary":                          "Origin",
			} {
				if got := h.Get(name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
			if got := h.Get("Access-Control-Allow-Credentials"); got != "" {
				t.Errorf("Access-Control-Allow-Credentials = %q, want none", got)
			}
			if err := f.svc.DeleteProject("PROJ"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// The web UI must be able to read an error, so an error answer to an allowed origin carries CORS headers too.
func TestGuardCORSOnErrors(t *testing.T) {
	f := newFixture(t)
	textBody := newRequest("POST", "/api/v1/projects", "x")
	textBody.Header.Set("Content-Type", "text/plain")
	for name, req := range map[string]*http.Request{
		"404": newRequest("GET", "/api/v1/nope", ""),
		"405": newRequest("PUT", "/api/v1/info", ""),
		"415": textBody,
		"422": newRequest("POST", "/api/v1/projects", `{"key":"bad","name":"x"}`),
	} {
		t.Run(name, func(t *testing.T) {
			req.Header.Set("Origin", "http://localhost:5173")
			rec := f.serve(req)
			if rec.Code < 400 {
				t.Fatalf("status = %d, want an error", rec.Code)
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
				t.Errorf("Access-Control-Allow-Origin = %q", got)
			}
		})
	}
}

func TestGuardAllowsNoOrigin(t *testing.T) {
	f := newFixture(t)
	rec := f.do("GET", "/api/v1/info", "")
	wantStatus(t, rec, http.StatusOK)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin = %q without an Origin", got)
	}
}

func TestGuardPreflight(t *testing.T) {
	f := newFixture(t)
	// Any path, known or not, answers a preflight.
	for _, path := range []string{"/api/v1/projects", "/api/v1/tasks/PROJ-1", "/nowhere"} {
		t.Run(path, func(t *testing.T) {
			req := newRequest("OPTIONS", path, "")
			req.Header.Set("Origin", "http://localhost:5173")
			req.Header.Set("Access-Control-Request-Method", "PATCH")
			req.Header.Set("Access-Control-Request-Headers", "content-type")
			rec := f.serve(req)
			wantStatus(t, rec, http.StatusNoContent)
			h := rec.Header()
			for name, want := range map[string]string{
				"Access-Control-Allow-Origin":  "http://localhost:5173",
				"Access-Control-Allow-Methods": "GET, POST, PATCH, DELETE",
				"Access-Control-Allow-Headers": "Content-Type",
				"Access-Control-Max-Age":       "600",
			} {
				if got := h.Get(name); got != want {
					t.Errorf("%s = %q, want %q", name, got, want)
				}
			}
			if rec.Body.Len() != 0 {
				t.Errorf("body = %q, want none", rec.Body)
			}
		})
	}
	t.Run("foreign origin", func(t *testing.T) {
		req := newRequest("OPTIONS", "/api/v1/projects", "")
		req.Header.Set("Origin", "https://evil.example")
		wantError(t, f.serve(req), http.StatusForbidden, "forbidden_origin")
	})
}

func TestGuardBodies(t *testing.T) {
	f := newFixture(t)
	post := func(contentType, body string) *http.Request {
		req := newRequest("POST", "/api/v1/projects", body)
		req.Header.Set("Content-Type", contentType)
		return req
	}
	t.Run("text/plain", func(t *testing.T) {
		wantError(t, f.serve(post("text/plain", `{"key":"PROJ","name":"P"}`)), http.StatusUnsupportedMediaType, "unsupported_media_type")
	})
	t.Run("form", func(t *testing.T) {
		wantError(t, f.serve(post("application/x-www-form-urlencoded", "key=PROJ")), http.StatusUnsupportedMediaType, "unsupported_media_type")
	})
	t.Run("no content type", func(t *testing.T) {
		req := newRequest("POST", "/api/v1/projects", `{"key":"PROJ","name":"P"}`)
		req.Header.Del("Content-Type")
		wantError(t, f.serve(req), http.StatusUnsupportedMediaType, "unsupported_media_type")
	})
	t.Run("malformed content type", func(t *testing.T) {
		wantError(t, f.serve(post("application/json; charset", `{}`)), http.StatusUnsupportedMediaType, "unsupported_media_type")
	})
	t.Run("json with charset", func(t *testing.T) {
		wantStatus(t, f.serve(post("Application/JSON; charset=utf-8", `{"key":"CS","name":"P"}`)), http.StatusCreated)
	})
	t.Run("no body needs no content type", func(t *testing.T) {
		req := newRequest("DELETE", "/api/v1/projects/CS", "")
		req.Header.Set("Content-Type", "text/plain")
		wantStatus(t, f.serve(req), http.StatusNoContent)
	})

	big := `{"key":"BIG","name":"` + strings.Repeat("x", maxBody) + `"}`
	t.Run("over 1 MiB", func(t *testing.T) {
		wantError(t, f.serve(post("application/json", big)), http.StatusRequestEntityTooLarge, "too_large")
	})
	t.Run("over 1 MiB with unknown length", func(t *testing.T) {
		req := post("application/json", "")
		req.Body = io.NopCloser(strings.NewReader(big))
		req.ContentLength = -1
		wantError(t, f.serve(req), http.StatusRequestEntityTooLarge, "too_large")
	})
	t.Run("unknown length within the limit", func(t *testing.T) {
		req := post("application/json", "")
		req.Body = io.NopCloser(strings.NewReader(`{"key":"OK","name":"P"}`))
		req.ContentLength = -1
		wantStatus(t, f.serve(req), http.StatusCreated)
	})
	if _, err := f.svc.Project("BIG"); err == nil {
		t.Error("a body over the limit created its project")
	}
}

// Every response carries nosniff, whatever produced it. wantStatus checks it on each.
func TestGuardNosniffOnEveryResponse(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	foreignHost := newRequest("GET", "/api/v1/info", "")
	foreignHost.Host = "evil.example"
	textBody := newRequest("POST", "/api/v1/projects", "x")
	textBody.Header.Set("Content-Type", "text/plain")
	preflight := newRequest("OPTIONS", "/api/v1/info", "")
	preflight.Header.Set("Origin", "http://localhost")
	for _, c := range []struct {
		name   string
		req    *http.Request
		status int
	}{
		{"200", newRequest("GET", "/api/v1/projects", ""), http.StatusOK},
		{"204", newRequest("PATCH", "/api/v1/projects/PROJ", `{"name":"New"}`), http.StatusNoContent},
		{"preflight", preflight, http.StatusNoContent},
		{"403", foreignHost, http.StatusForbidden},
		{"404", newRequest("GET", "/api/v1/nope", ""), http.StatusNotFound},
		{"405", newRequest("PUT", "/api/v1/info", ""), http.StatusMethodNotAllowed},
		{"415", textBody, http.StatusUnsupportedMediaType},
		{"422", newRequest("POST", "/api/v1/projects", `{"key":"bad","name":"x"}`), http.StatusUnprocessableEntity},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantStatus(t, f.serve(c.req), c.status)
		})
	}
}

func TestLoopbackHost(t *testing.T) {
	for host, want := range map[string]bool{
		"localhost": true, "LOCALHOST:1": true, "127.0.0.1:65535": true, "[::1]": true, "[::1]:0": true,
		"127.0.0.2": false, "[::2]": false, "localhost.": false, "::1": false, "[::1]:": false, "": false,
		"[0:0:0:0:0:0:0:1]": false, "127.1": false, "0x7f.0.0.1": false,
	} {
		if got := loopbackHost(host); got != want {
			t.Errorf("loopbackHost(%q) = %v, want %v", host, got, want)
		}
	}
}
