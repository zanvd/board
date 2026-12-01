package update_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"board/update"
)

type redirect struct{ target string }

func (r redirect) Do(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme = "http"
	req.URL.Host = strings.TrimPrefix(r.target, "http://")
	return http.DefaultClient.Do(req)
}

func serve(t *testing.T, status int, body string) (update.Doer, *http.Request) {
	t.Helper()
	var got http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = *r.Clone(context.Background())
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return redirect{srv.URL}, &got
}

func release(tag string) string {
	return `{"tag_name":"` + tag + `","html_url":"https://example.test/r/` + tag + `"}`
}

func TestCheck(t *testing.T) {
	tests := []struct {
		name, current, tag string
		wantLatest         string
		wantNewer          bool
	}{
		{"newer", "v0.1.0", "v0.2.0", "v0.2.0", true},
		{"same", "v0.1.0", "v0.1.0", "v0.1.0", false},
		{"older", "v0.2.0", "v0.1.0", "v0.1.0", false},
		{"dev", "dev", "v0.2.0", "v0.2.0", false},
		{"bare commit hash", "a1b2c3d", "v0.2.0", "v0.2.0", false},
		{"dirty hash", "a1b2c3d-dirty", "v0.2.0", "v0.2.0", false},
		{"describe suffix equals tag", "v0.1.0-3-gabc1234", "v0.1.0", "v0.1.0", false},
		{"describe suffix older than release", "v0.1.0-3-gabc1234-dirty", "v0.2.0", "v0.2.0", true},
		{"dirty tag", "v0.1.0-dirty", "v0.1.0", "v0.1.0", false},
		{"tag without v", "v0.1.0", "0.2.0", "v0.2.0", true},
		{"current without v", "0.2.0", "v0.2.0", "v0.2.0", false},
		{"prerelease current", "v0.2.0-rc.1", "v0.2.0", "v0.2.0", true},
		{"numeric hash", "1234567", "v0.2.0", "v0.2.0", false},
		{"numeric dirty hash", "1234567-dirty", "v0.2.0", "v0.2.0", false},
		{"empty current", "", "v0.2.0", "v0.2.0", false},
		{"prerelease with suffix, same", "v1.0.0-rc.1-2-gabc", "v1.0.0-rc.1", "v1.0.0-rc.1", false},
		{"prerelease with suffix, release", "v1.0.0-rc.1-2-gabc", "v1.0.0", "v1.0.0", true},
		{"non-semver tag", "v0.1.0", "nightly", "vnightly", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, req := serve(t, 200, release(tt.tag))
			c := update.Checker{Client: client, Repo: "o/r", Current: tt.current}
			res, err := c.Check(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if res.Latest != tt.wantLatest || res.Newer != tt.wantNewer {
				t.Errorf("got %+v, want latest %q newer %v", res, tt.wantLatest, tt.wantNewer)
			}
			if res.URL != "https://example.test/r/"+tt.tag {
				t.Errorf("URL = %q", res.URL)
			}
			if req.URL.Path != "/repos/o/r/releases/latest" {
				t.Errorf("path = %q", req.URL.Path)
			}
			if req.Header.Get("Accept") != "application/vnd.github+json" {
				t.Errorf("Accept = %q", req.Header.Get("Accept"))
			}
			if !strings.HasPrefix(req.Header.Get("User-Agent"), "board/") {
				t.Errorf("User-Agent = %q", req.Header.Get("User-Agent"))
			}
		})
	}
}

func TestCheckNotConfigured(t *testing.T) {
	c := update.Checker{Client: failingDoer{}, Current: "v0.1.0"}
	if _, err := c.Check(context.Background()); !errors.Is(err, update.ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
}

type failingDoer struct{}

func (failingDoer) Do(*http.Request) (*http.Response, error) {
	return nil, errors.New("must not be called")
}

func TestCheckErrors(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"404", 404, `{"message":"Not Found"}`, "404"},
		{"500", 500, "", "500"},
		{"malformed JSON", 200, `{"tag_name":`, "decode"},
		{"missing tag", 200, `{}`, "tag_name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client, _ := serve(t, tt.status, tt.body)
			c := update.Checker{Client: client, Repo: "o/r", Current: "v0.1.0"}
			_, err := c.Check(context.Background())
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to mention %q", err, tt.want)
			}
		})
	}
}

func TestCheckTransportError(t *testing.T) {
	c := update.Checker{Client: errDoer{}, Repo: "o/r", Current: "v0.1.0"}
	if _, err := c.Check(context.Background()); err == nil {
		t.Fatal("want error")
	}
}

type errDoer struct{}

func (errDoer) Do(*http.Request) (*http.Response, error) { return nil, errors.New("offline") }

func TestCheckHonoursContext(t *testing.T) {
	client, _ := serve(t, 200, release("v0.2.0"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c := update.Checker{Client: client, Repo: "o/r", Current: "v0.1.0"}
	if _, err := c.Check(ctx); err == nil {
		t.Fatal("want error for cancelled context")
	}
}
