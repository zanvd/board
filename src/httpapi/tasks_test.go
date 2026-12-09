package httpapi

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"board/tracker"
)

func TestCreateTask(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	f.task(t, "PROJ", "first", tracker.StatusTodo)

	t.Run("defaults", func(t *testing.T) {
		rec := f.do("POST", "/api/v1/projects/PROJ/tasks", `{"summary":"  Write  "}`)
		raw := rec.Body.String()
		got := wantJSON[taskJSON](t, rec, http.StatusCreated)
		want := taskJSON{
			ID: "PROJ-2", ProjectKey: "PROJ", Number: 2, Summary: "Write", Description: "", Status: "todo", Rank: 1,
			CreatedAt: t0, UpdatedAt: t0, Links: []linkedTaskJSON{}, Comments: []commentJSON{},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("task = %+v\nwant %+v", got, want)
		}
		if loc := rec.Header().Get("Location"); loc != "/api/v1/tasks/PROJ-2" {
			t.Errorf("Location = %q", loc)
		}
		if !strings.Contains(raw, `"links":[]`) || !strings.Contains(raw, `"comments":[]`) {
			t.Errorf("lists aren't []: %s", raw)
		}
	})
	t.Run("description and status", func(t *testing.T) {
		got := wantJSON[taskJSON](t, f.do("POST", "/api/v1/projects/PROJ/tasks",
			`{"summary":"S","description":"a\nb","status":"done"}`), http.StatusCreated)
		if got.Description != "a\nb" || got.Status != "done" || got.Rank != 0 {
			t.Errorf("task = %+v", got)
		}
	})
	t.Run("errors", func(t *testing.T) {
		for _, c := range []struct {
			name, path, body string
			status           int
			code             string
		}{
			{"unknown project", "/api/v1/projects/NOPE/tasks", `{"summary":"S"}`, 404, "not_found"},
			{"malformed key", "/api/v1/projects/no/tasks", `{"summary":"S"}`, 404, "not_found"},
			{"empty summary", "/api/v1/projects/PROJ/tasks", `{"summary":"  "}`, 422, "invalid"},
			{"bad status", "/api/v1/projects/PROJ/tasks", `{"summary":"S","status":"doing"}`, 422, "invalid"},
			{"missing summary", "/api/v1/projects/PROJ/tasks", `{}`, 400, "bad_request"},
		} {
			t.Run(c.name, func(t *testing.T) {
				wantError(t, f.do("POST", c.path, c.body), c.status, c.code)
			})
		}
	})
}

func TestCreateTaskWithLinks(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	f.project(t, "OTHER", "Other")
	f.task(t, "PROJ", "epic", tracker.StatusInProgress) // PROJ-1
	f.task(t, "PROJ", "blocker", tracker.StatusTodo)    // PROJ-2
	f.task(t, "OTHER", "elsewhere", tracker.StatusTodo) // OTHER-1

	rec := f.do("POST", "/api/v1/projects/PROJ/tasks",
		`{"summary":"sub","links":[{"kind":"parent","task_id":"PROJ-1"},{"kind":"blocked_by","task_id":"PROJ-2"},{"kind":"blocked_by","task_id":"PROJ-2"}]}`)
	got := wantJSON[taskJSON](t, rec, http.StatusCreated)
	want := []linkedTaskJSON{
		{Kind: "parent", ID: "PROJ-1", Summary: "epic", Status: "in_progress"},
		{Kind: "blocked_by", ID: "PROJ-2", Summary: "blocker", Status: "todo"},
	}
	if !reflect.DeepEqual(got.Links, want) {
		t.Errorf("links = %+v\nwant %+v", got.Links, want)
	}

	for _, c := range []struct {
		name, links, code, inMessage string
	}{
		{"unknown task", `[{"kind":"related","task_id":"PROJ-9"}]`, "invalid", "links[0]"},
		{"another project's task", `[{"kind":"related","task_id":"OTHER-1"}]`, "invalid", "links[0]"},
		{"self", `[{"kind":"related","task_id":"PROJ-4"}]`, "invalid", "links[0]"},
		{"bad kind", `[{"kind":"sibling","task_id":"PROJ-1"}]`, "invalid", "links[0]"},
		{"two parents", `[{"kind":"parent","task_id":"PROJ-1"},{"kind":"parent","task_id":"PROJ-2"}]`, "invalid", "links[1]"},
		{"cycle", `[{"kind":"child","task_id":"PROJ-1"},{"kind":"parent","task_id":"PROJ-3"}]`, "cycle", "links[1]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := f.do("POST", "/api/v1/projects/PROJ/tasks", `{"summary":"x","links":`+c.links+`}`)
			e := wantError(t, rec, http.StatusUnprocessableEntity, c.code)
			if !strings.Contains(e.Message, c.inMessage) {
				t.Errorf("message %q doesn't name %s", e.Message, c.inMessage)
			}
			// Nothing created, and the number isn't used up: the next task is still PROJ-4.
			if _, err := f.svc.Task("PROJ-4"); err == nil {
				t.Error("PROJ-4 was created")
			}
		})
	}
	t.Run("missing field in an entry", func(t *testing.T) {
		e := wantError(t, f.do("POST", "/api/v1/projects/PROJ/tasks", `{"summary":"x","links":[{"kind":"parent"}]}`),
			http.StatusBadRequest, "bad_request")
		if !strings.Contains(e.Message, `"/links/0/task_id" is required`) {
			t.Errorf("message = %q", e.Message)
		}
	})
	got = wantJSON[taskJSON](t, f.do("POST", "/api/v1/projects/PROJ/tasks", `{"summary":"next"}`), http.StatusCreated)
	if got.ID != "PROJ-4" {
		t.Errorf("next ID = %s, want PROJ-4", got.ID)
	}
}

func TestGetTask(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	a := f.task(t, "PROJ", "a", tracker.StatusTodo)
	f.task(t, "PROJ", "b", tracker.StatusDone)
	if err := f.svc.AddLink(a.ID, tracker.LinkBlocks, "PROJ-2"); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(time.Minute)
	if _, err := f.svc.AddComment(a.ID, "bob", "hi"); err != nil {
		t.Fatal(err)
	}
	got := wantJSON[taskJSON](t, f.do("GET", "/api/v1/tasks/PROJ-1", ""), http.StatusOK)
	if want := []linkedTaskJSON{{"blocks", "PROJ-2", "b", "done"}}; !reflect.DeepEqual(got.Links, want) {
		t.Errorf("links = %+v", got.Links)
	}
	at := t0.Add(time.Minute)
	want := []commentJSON{{ID: 1, Author: "bob", Body: "hi", CreatedAt: at, UpdatedAt: at}}
	if !reflect.DeepEqual(got.Comments, want) {
		t.Errorf("comments = %+v", got.Comments)
	}
	wantError(t, f.do("GET", "/api/v1/tasks/PROJ-9", ""), 404, "not_found")
	wantError(t, f.do("GET", "/api/v1/tasks/proj-1", ""), 404, "not_found")
}

func TestPatchTask(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	f.task(t, "PROJ", "a", tracker.StatusTodo)
	f.task(t, "PROJ", "done one", tracker.StatusDone)
	base := t0.Format(time.RFC3339Nano)

	f.clock.Advance(time.Second)
	got := wantJSON[taskJSON](t, f.do("PATCH", "/api/v1/tasks/PROJ-1",
		`{"description":"more","base_updated_at":"`+base+`"}`), http.StatusOK)
	if got.Summary != "a" || got.Description != "more" || got.Status != "todo" ||
		!got.UpdatedAt.Equal(t0.Add(time.Second)) {
		t.Errorf("after description = %+v", got)
	}

	t.Run("status change goes to the end of the new column", func(t *testing.T) {
		f.clock.Advance(time.Second)
		got := wantJSON[taskJSON](
			t,
			f.do(
				"PATCH",
				"/api/v1/tasks/PROJ-1",
				fmt.Sprintf(
					`{"summary":"A","status":"done","base_updated_at":%q}`,
					got.UpdatedAt.Format(time.RFC3339Nano),
				),
			),
			http.StatusOK,
		)
		if got.Summary != "A" || got.Status != "done" || got.Rank != 1 {
			t.Errorf("task = %+v", got)
		}
	})

	t.Run("conflict carries current, and resending with it overwrites", func(t *testing.T) {
		rec := f.do("PATCH", "/api/v1/tasks/PROJ-1", `{"summary":"mine","base_updated_at":"`+base+`"}`)
		e := wantError(t, rec, http.StatusConflict, "conflict")
		if e.Current == nil {
			t.Fatalf("no current: %s", rec.Body)
		}
		stored, err := f.svc.Task("PROJ-1")
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(*e.Current, toTask(stored)) {
			t.Errorf("current = %+v\nwant %+v", *e.Current, toTask(stored))
		}
		// The timestamp is sent back exactly as received, nanoseconds included.
		body := fmt.Sprintf(`{"summary":"mine","base_updated_at":%q}`, e.Current.UpdatedAt.Format(time.RFC3339Nano))
		got := wantJSON[taskJSON](t, f.do("PATCH", "/api/v1/tasks/PROJ-1", body), http.StatusOK)
		if got.Summary != "mine" {
			t.Errorf("summary = %q", got.Summary)
		}
	})

	t.Run("no difference with a stale base is no conflict", func(t *testing.T) {
		wantJSON[taskJSON](
			t,
			f.do("PATCH", "/api/v1/tasks/PROJ-1", `{"summary":"mine","base_updated_at":"`+base+`"}`),
			http.StatusOK,
		)
	})

	t.Run("other errors have no current", func(t *testing.T) {
		rec := f.do("PATCH", "/api/v1/tasks/PROJ-9", `{"base_updated_at":"`+base+`"}`)
		wantError(t, rec, 404, "not_found")
		if strings.Contains(rec.Body.String(), "current") {
			t.Errorf("body = %s", rec.Body)
		}
		wantError(
			t, f.do("PATCH", "/api/v1/tasks/PROJ-1", `{"status":"doing","base_updated_at":"`+base+`"}`), 422, "invalid",
		)
		wantError(t, f.do("PATCH", "/api/v1/tasks/PROJ-1", `{"summary":"x"}`), 400, "bad_request")
	})
}

func TestMoveTask(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	for _, s := range []string{"a", "b", "c"} {
		f.task(t, "PROJ", s, tracker.StatusTodo)
	}
	f.task(t, "PROJ", "d", tracker.StatusDone)
	ids := func(status tracker.Status) []string {
		b, err := f.svc.Board("PROJ")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range b.Columns {
			if c.Status == status {
				for _, task := range c.Tasks {
					out = append(out, task.ID)
				}
			}
		}
		return out
	}
	wantStatus(t, f.do("POST", "/api/v1/tasks/PROJ-3/move", `{"status":"todo","position":0}`), http.StatusNoContent)
	if got := ids(tracker.StatusTodo); !reflect.DeepEqual(got, []string{"PROJ-3", "PROJ-1", "PROJ-2"}) {
		t.Errorf("todo = %v", got)
	}
	wantStatus(t, f.do("POST", "/api/v1/tasks/PROJ-3/move", `{"status":"done"}`), http.StatusNoContent)
	if got := ids(tracker.StatusDone); !reflect.DeepEqual(got, []string{"PROJ-4", "PROJ-3"}) {
		t.Errorf("done = %v, want the moved task at the end", got)
	}
	// Ranks are renumbered on every move, so another move to the end lands after it, not beside it.
	wantStatus(t, f.do("POST", "/api/v1/tasks/PROJ-1/move", `{"status":"done"}`), http.StatusNoContent)
	if got := ids(tracker.StatusDone); !reflect.DeepEqual(got, []string{"PROJ-4", "PROJ-3", "PROJ-1"}) {
		t.Errorf("done = %v, want each moved task after the last", got)
	}
	wantError(t, f.do("POST", "/api/v1/tasks/PROJ-3/move", `{"status":"doing"}`), 422, "invalid")
	wantError(t, f.do("POST", "/api/v1/tasks/PROJ-9/move", `{"status":"done"}`), 404, "not_found")
	wantError(t, f.do("POST", "/api/v1/tasks/PROJ-3/move", `{"position":1}`), 400, "bad_request")
}

func TestDeleteTask(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	f.task(t, "PROJ", "a", tracker.StatusTodo)
	wantStatus(t, f.do("DELETE", "/api/v1/tasks/PROJ-1", ""), http.StatusNoContent)
	wantError(t, f.do("DELETE", "/api/v1/tasks/PROJ-1", ""), 404, "not_found")
}
