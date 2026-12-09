package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"board/tracker"
	"board/tracker/trackertest"
	"board/update"
)

var t0 = time.Date(2026, 12, 3, 9, 0, 0, 123456789, time.UTC)

// fixture is a Server on a real tracker.Service, over the in-memory store and a settable clock.
type fixture struct {
	srv      *Server
	svc      *tracker.Service
	store    *trackertest.Store
	clock    *trackertest.Clock
	settings *fakeSettings
	checker  *fakeChecker
}

type fakeSettings struct {
	values map[string]string
	err    error // returned by every call when set
}

func (s *fakeSettings) GetSetting(key string) (string, bool, error) {
	if s.err != nil {
		return "", false, s.err
	}
	v, ok := s.values[key]
	return v, ok, nil
}

func (s *fakeSettings) SetSetting(key, value string) error {
	if s.err != nil {
		return s.err
	}
	s.values[key] = value
	return nil
}

type fakeChecker struct {
	res   update.Result
	err   error
	calls int
}

func (c *fakeChecker) Check(context.Context) (update.Result, error) {
	c.calls++
	return c.res, c.err
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	store := trackertest.NewStore()
	clock := trackertest.NewClock(t0)
	svc := tracker.NewService(store, clock)
	settings := &fakeSettings{values: map[string]string{}}
	checker := &fakeChecker{}
	srv := New(Deps{
		Service: svc, Settings: settings, Checker: checker,
		Author: "ann", DBPath: "/data/board.db", Version: "v0.1.0",
	})
	return &fixture{srv: srv, svc: svc, store: store, clock: clock, settings: settings, checker: checker}
}

// newRequest builds a request as a local client sends it: Host is 127.0.0.1:7878, there is no Origin, and a
// body is application/json.
func newRequest(method, path, body string) *http.Request {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	req.Host = "127.0.0.1:7878"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func (f *fixture) serve(req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	f.srv.ServeHTTP(rec, req)
	return rec
}

func (f *fixture) do(method, path, body string) *httptest.ResponseRecorder {
	return f.serve(newRequest(method, path, body))
}

func (f *fixture) project(t *testing.T, key, name string) {
	t.Helper()
	if _, err := f.svc.CreateProject(key, name); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) task(t *testing.T, key, summary string, status tracker.Status) tracker.Task {
	t.Helper()
	d, err := f.svc.CreateTask(key, tracker.NewTask{Summary: summary, Status: status})
	if err != nil {
		t.Fatal(err)
	}
	return d.Task
}

// wantStatus checks the status and that the response has nosniff, which every response must carry.
func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d; body: %s", rec.Code, status, rec.Body)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
}

// wantJSON checks the status and decodes the JSON body into a T.
func wantJSON[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) T {
	t.Helper()
	wantStatus(t, rec, status)
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	var v T
	dec := json.NewDecoder(rec.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	return v
}

// wantError checks that the response is the JSON error with status and code, and returns it.
func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) errorDetail {
	t.Helper()
	body := wantJSON[errorBody](t, rec, status)
	if body.Error.Code != code {
		t.Errorf("error code = %q, want %q (message %q)", body.Error.Code, code, body.Error.Message)
	}
	if body.Error.Message == "" {
		t.Error("error message is empty")
	}
	return body.Error
}
