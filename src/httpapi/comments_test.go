package httpapi

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	"board/tracker"
)

func TestAddComment(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	f.task(t, "PROJ", "a", tracker.StatusTodo)

	rec := f.do("POST", "/api/v1/tasks/PROJ-1/comments", `{"body":"hello"}`)
	got := wantJSON[commentJSON](t, rec, http.StatusCreated)
	want := commentJSON{ID: 1, Author: "ann", Body: "hello", CreatedAt: t0, UpdatedAt: t0}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("comment = %+v, want %+v", got, want)
	}
	if loc := rec.Header().Get("Location"); loc != "" {
		t.Errorf("Location = %q, want none", loc)
	}
	got = wantJSON[commentJSON](t, f.do("POST", "/api/v1/tasks/PROJ-1/comments", `{"body":"x","author":" claude "}`), http.StatusCreated)
	if got.Author != "claude" {
		t.Errorf("author = %q, want claude", got.Author)
	}
	wantError(t, f.do("POST", "/api/v1/tasks/PROJ-1/comments", `{"body":"x","author":"  "}`), 422, "invalid")
	wantError(t, f.do("POST", "/api/v1/tasks/PROJ-1/comments", `{"body":"x","author":"a\nb"}`), 422, "invalid")
	wantError(t, f.do("POST", "/api/v1/tasks/PROJ-1/comments", `{"body":"  "}`), 422, "invalid")
	wantError(t, f.do("POST", "/api/v1/tasks/PROJ-9/comments", `{"body":"x"}`), 404, "not_found")
	wantError(t, f.do("POST", "/api/v1/tasks/PROJ-1/comments", `{}`), 400, "bad_request")
}

func TestEditAndDeleteComment(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	f.task(t, "PROJ", "a", tracker.StatusTodo)
	f.task(t, "PROJ", "b", tracker.StatusTodo)
	if _, err := f.svc.AddComment("PROJ-1", "ann", "first"); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(time.Minute)
	wantStatus(t, f.do("PATCH", "/api/v1/tasks/PROJ-1/comments/1", `{"body":"changed"}`), http.StatusNoContent)
	got := wantJSON[taskJSON](t, f.do("GET", "/api/v1/tasks/PROJ-1", ""), http.StatusOK)
	if c := got.Comments[0]; c.Body != "changed" || !c.Edited {
		t.Errorf("comment = %+v", c)
	}
	t.Run("a comment on another task is 404", func(t *testing.T) {
		wantError(t, f.do("PATCH", "/api/v1/tasks/PROJ-2/comments/1", `{"body":"x"}`), 404, "not_found")
		wantError(t, f.do("DELETE", "/api/v1/tasks/PROJ-2/comments/1", ""), 404, "not_found")
	})
	wantError(t, f.do("PATCH", "/api/v1/tasks/PROJ-1/comments/1", `{"body":" "}`), 422, "invalid")
	wantStatus(t, f.do("DELETE", "/api/v1/tasks/PROJ-1/comments/1", ""), http.StatusNoContent)
	wantError(t, f.do("DELETE", "/api/v1/tasks/PROJ-1/comments/1", ""), 404, "not_found")
}
