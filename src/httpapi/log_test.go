package httpapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestLogRequestsWritesOneLinePerRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var buf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{
			// Drop the time, so the line doesn't depend on the local time zone.
			ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
				if a.Key == slog.TimeKey {
					return slog.Attr{}
				}
				return a
			},
		}))
		h := logRequests(logger, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(1500 * time.Millisecond)
			if r.URL.Path == "/teapot" {
				w.WriteHeader(http.StatusTeapot)
			}
			_, _ = w.Write([]byte("x"))
		}))
		for _, path := range []string{"/teapot", "/plain"} {
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path+"?q=1", nil))
		}
		want := "level=INFO msg=request method=GET path=/teapot status=418 duration=1.5s\n" +
			"level=INFO msg=request method=GET path=/plain status=200 duration=1.5s\n"
		if got := buf.String(); got != want {
			t.Errorf("log =\n%s\nwant\n%s", got, want)
		}
	})
}

func TestServerLogsRefusedRequests(t *testing.T) {
	var buf bytes.Buffer
	srv := New(Deps{Logger: slog.New(slog.NewTextHandler(&buf, nil))})
	req := newRequest("GET", "/api/v1/info", "")
	req.Host = "evil.example"
	srv.ServeHTTP(httptest.NewRecorder(), req)
	if got := buf.String(); !strings.Contains(got, "path=/api/v1/info status=403") {
		t.Errorf("log = %q, want the refused request", got)
	}
}

func TestStatusWriterUnwraps(t *testing.T) {
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}
	if err := http.NewResponseController(sw).Flush(); err != nil {
		t.Errorf("Flush through statusWriter: %v", err)
	}
	if !rec.Flushed {
		t.Error("the underlying writer wasn't flushed")
	}
}
