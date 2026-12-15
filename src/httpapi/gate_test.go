package httpapi

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestDrainAnswersNewRequestsWith503(t *testing.T) {
	f := newFixture(t)
	f.srv.Drain()
	for _, req := range []*http.Request{
		newRequest("GET", "/api/v1/info", ""),
		newRequest("POST", "/api/v1/projects", `{"key":"PROJ","name":"Project"}`),
		newRequest("GET", "/api/v1/events", ""),
	} {
		rec := f.serve(req)
		wantError(t, rec, http.StatusServiceUnavailable, "unavailable")
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s %s: X-Content-Type-Options = %q, want nosniff", req.Method, req.URL.Path, got)
		}
	}
	if _, err := f.svc.Project("PROJ"); err == nil {
		t.Error("a request after Drain created a project")
	}
}

// A page in the browser must be able to read the 503, or fetch reports a CORS error instead of an answer it can retry.
func TestDrain503CarriesTheCORSHeaders(t *testing.T) {
	f := newFixture(t)
	f.srv.Drain()
	req := newRequest("GET", "/api/v1/info", "")
	req.Header.Set("Origin", "http://localhost:5173")
	rec := f.serve(req)
	wantError(t, rec, http.StatusServiceUnavailable, "unavailable")
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Errorf("Access-Control-Allow-Origin = %q, want the request's origin", got)
	}
	if got := rec.Header().Get("Access-Control-Expose-Headers"); got != "Location" {
		t.Errorf("Access-Control-Expose-Headers = %q, want Location", got)
	}
}

// blockSaveProject makes the store's SaveProject wait for release, and reports on entered when it starts.
func blockSaveProject(f *fixture) (entered, release chan struct{}) {
	entered, release = make(chan struct{}), make(chan struct{})
	f.store.FailOn(func(op, _ string) error {
		if op == "SaveProject" {
			close(entered)
			<-release
		}
		return nil
	})
	return entered, release
}

func TestWaitReturnsAtOnceWhenNothingRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t)
		f.srv.Drain()
		ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
		defer cancel()
		start := time.Now()
		if err := f.srv.Wait(ctx); err != nil {
			t.Fatalf("Wait = %v, want nil", err)
		}
		if d := time.Since(start); d != 0 {
			t.Errorf("Wait took %v, want no time", d)
		}
	})
}

func TestWaitReturnsOnceTheBlockedHandlerHasFinished(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t)
		entered, release := blockSaveProject(f)

		var rec *httptest.ResponseRecorder
		handlerDone := make(chan struct{})
		go func() {
			defer close(handlerDone)
			rec = f.do("POST", "/api/v1/projects", `{"key":"PROJ","name":"Project"}`)
		}()
		<-entered

		f.srv.Drain()
		waitErr := make(chan error, 1)
		go func() { waitErr <- f.srv.Wait(context.Background()) }()
		synctest.Wait()
		select {
		case err := <-waitErr:
			t.Fatalf("Wait returned %v while a handler was still running", err)
		default:
		}

		close(release)
		synctest.Wait()
		select {
		case err := <-waitErr:
			if err != nil {
				t.Fatalf("Wait = %v, want nil", err)
			}
		default:
			t.Fatal("Wait didn't return once the handler had finished")
		}
		<-handlerDone
		wantStatus(t, rec, http.StatusCreated)
	})
}

func TestWaitReturnsTheContextErrorWhileAHandlerIsBlocked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newFixture(t)
		var log bytes.Buffer
		f.srv.deps.Logger = slog.New(slog.NewTextHandler(&log, nil))
		entered, release := blockSaveProject(f)
		handlerDone := make(chan struct{})
		go func() {
			defer close(handlerDone)
			f.do("POST", "/api/v1/projects", `{"key":"PROJ","name":"Project"}`)
		}()
		<-entered

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		// Exactly ctx.Err(): the count is for the server's log only.
		if err := f.srv.Wait(ctx); err != context.DeadlineExceeded {
			t.Fatalf("Wait = %v, want context.DeadlineExceeded", err)
		}
		if got := log.String(); !strings.Contains(got, `msg="handlers still running at shutdown" count=1`) {
			t.Errorf("log = %q, want the number of handlers still running", got)
		}
		close(release)
		<-handlerDone
	})
}

func TestWaitWithoutDrainClosesTheGate(t *testing.T) {
	f := newFixture(t)
	if err := f.srv.Wait(context.Background()); err != nil {
		t.Fatalf("Wait = %v, want nil", err)
	}
	wantError(t, f.do("GET", "/api/v1/info", ""), http.StatusServiceUnavailable, "unavailable")
}

func TestDrainAndWaitCanBeCalledAgain(t *testing.T) {
	f := newFixture(t)
	f.srv.Drain()
	f.srv.Drain()
	for range 2 {
		if err := f.srv.Wait(context.Background()); err != nil {
			t.Fatalf("Wait = %v, want nil", err)
		}
	}
}
