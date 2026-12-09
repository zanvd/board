package httpapi

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"board/tracker"
)

func TestInfo(t *testing.T) {
	f := newFixture(t)
	got := wantJSON[infoJSON](t, f.do("GET", "/api/v1/info", ""), http.StatusOK)
	want := infoJSON{
		Version: "v0.1.0", DBPath: "/data/board.db",
		Statuses: []labelJSON{
			{"todo", "To Do"}, {"in_progress", "In Progress"}, {"in_review", "In Review"}, {"done", "Done"},
		},
		LinkKinds: []labelJSON{
			{"parent", "Parent"}, {"child", "Children"}, {"blocks", "Blocks"}, {"blocked_by", "Blocked by"},
			{"related", "Related"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("info = %+v\nwant %+v", got, want)
	}
}

func counts(todo, inProgress, inReview, done int) map[string]int {
	return map[string]int{"todo": todo, "in_progress": inProgress, "in_review": inReview, "done": done}
}

func TestListProjects(t *testing.T) {
	f := newFixture(t)
	t.Run("empty is []", func(t *testing.T) {
		rec := f.do("GET", "/api/v1/projects", "")
		wantStatus(t, rec, http.StatusOK)
		if got := strings.TrimSpace(rec.Body.String()); got != "[]" {
			t.Errorf("body = %s, want []", got)
		}
	})
	f.project(t, "ZED", "Last")
	f.project(t, "ABC", "First")
	f.task(t, "ABC", "one", tracker.StatusTodo)
	f.task(t, "ABC", "two", tracker.StatusTodo)
	f.task(t, "ABC", "three", tracker.StatusDone)
	t.Run("sorted by key, with every count", func(t *testing.T) {
		got := wantJSON[[]projectSummaryJSON](t, f.do("GET", "/api/v1/projects", ""), http.StatusOK)
		want := []projectSummaryJSON{
			{Key: "ABC", Name: "First", Counts: counts(2, 0, 0, 1)},
			{Key: "ZED", Name: "Last", Counts: counts(0, 0, 0, 0)},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("projects = %+v\nwant %+v", got, want)
		}
	})
	t.Run("next_task_number is not shown", func(t *testing.T) {
		rec := f.do("GET", "/api/v1/projects", "")
		if strings.Contains(rec.Body.String(), "next_task_number") {
			t.Errorf("body = %s", rec.Body)
		}
	})
}

func TestCreateProject(t *testing.T) {
	f := newFixture(t)
	rec := f.do("POST", "/api/v1/projects", `{"key":"PROJ","name":"  Project  "}`)
	got := wantJSON[projectSummaryJSON](t, rec, http.StatusCreated)
	want := projectSummaryJSON{Key: "PROJ", Name: "Project", Counts: counts(0, 0, 0, 0)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("created = %+v, want %+v", got, want)
	}
	if loc := rec.Header().Get("Location"); loc != "/api/v1/projects/PROJ" {
		t.Errorf("Location = %q", loc)
	}
	if _, err := f.svc.Project("PROJ"); err != nil {
		t.Errorf("stored project: %v", err)
	}

	for _, c := range []struct {
		name, body string
		status     int
		code       string
	}{
		{"existing key", `{"key":"PROJ","name":"Again"}`, http.StatusConflict, "exists"},
		{"malformed key in the body is invalid, not 404", `{"key":"proj","name":"P"}`,
			http.StatusUnprocessableEntity, "invalid"},
		{"empty name", `{"key":"NEW","name":"  "}`, http.StatusUnprocessableEntity, "invalid"},
		{"missing name", `{"key":"NEW"}`, http.StatusBadRequest, "bad_request"},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := f.do("POST", "/api/v1/projects", c.body)
			wantError(t, rec, c.status, c.code)
			if loc := rec.Header().Get("Location"); loc != "" {
				t.Errorf("Location = %q on an error", loc)
			}
		})
	}
}

func TestGetProject(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	f.task(t, "PROJ", "one", tracker.StatusInProgress)
	f.task(t, "PROJ", "two", tracker.StatusInReview)
	got := wantJSON[projectSummaryJSON](t, f.do("GET", "/api/v1/projects/PROJ", ""), http.StatusOK)
	want := projectSummaryJSON{Key: "PROJ", Name: "Project", Counts: counts(0, 1, 1, 0)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("project = %+v, want %+v", got, want)
	}

	wantError(t, f.do("GET", "/api/v1/projects/NOPE", ""), http.StatusNotFound, "not_found")
	// Keys are case-sensitive, and a malformed one is a 404 like an unknown one.
	for _, path := range []string{"/api/v1/projects/proj", "/api/v1/projects/P", "/api/v1/projects/PROJ%2F1"} {
		wantError(t, f.do("GET", path, ""), http.StatusNotFound, "not_found")
	}
}

func TestRenameProject(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	rec := f.do("PATCH", "/api/v1/projects/PROJ", `{"name":"Renamed"}`)
	wantStatus(t, rec, http.StatusNoContent)
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want none", rec.Body)
	}
	sum, err := f.svc.Project("PROJ")
	if err != nil || sum.Project.Name != "Renamed" {
		t.Errorf("stored = %+v, %v", sum.Project, err)
	}

	wantError(t, f.do("PATCH", "/api/v1/projects/PROJ", `{"name":" "}`), http.StatusUnprocessableEntity, "invalid")
	wantError(t, f.do("PATCH", "/api/v1/projects/PROJ", `{}`), http.StatusBadRequest, "bad_request")
	wantError(t, f.do("PATCH", "/api/v1/projects/PROJ", `{"name":"x","key":"NEW"}`), http.StatusBadRequest, "bad_request")
	wantError(t, f.do("PATCH", "/api/v1/projects/NOPE", `{"name":"x"}`), http.StatusNotFound, "not_found")
	// The path is checked before the body.
	wantError(t, f.do("PATCH", "/api/v1/projects/bad", `{`), http.StatusNotFound, "not_found")
}

func TestDeleteProject(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	f.task(t, "PROJ", "one", tracker.StatusTodo)
	wantStatus(t, f.do("DELETE", "/api/v1/projects/PROJ", ""), http.StatusNoContent)
	if _, err := f.svc.Project("PROJ"); err == nil {
		t.Error("the project is still there")
	}
	wantError(t, f.do("DELETE", "/api/v1/projects/PROJ", ""), http.StatusNotFound, "not_found")
	wantError(t, f.do("DELETE", "/api/v1/projects/bad", ""), http.StatusNotFound, "not_found")
}

func TestBoard(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	f.task(t, "PROJ", "one", tracker.StatusTodo)
	f.clock.Advance(time.Second)
	f.task(t, "PROJ", "two", tracker.StatusTodo)
	f.task(t, "PROJ", "three", tracker.StatusDone)
	// Put PROJ-2 above PROJ-1, so the order comes from rank and not number.
	if err := f.svc.MoveTask("PROJ-2", tracker.StatusTodo, 0); err != nil {
		t.Fatal(err)
	}
	t1 := t0.Add(time.Second)

	got := wantJSON[boardJSON](t, f.do("GET", "/api/v1/projects/PROJ/board", ""), http.StatusOK)
	want := boardJSON{
		Project: projectRefJSON{Key: "PROJ", Name: "Project"},
		Columns: []columnJSON{
			{Status: "todo", Tasks: []cardJSON{
				{ID: "PROJ-2", Number: 2, Summary: "two", Status: "todo", Rank: 0, CreatedAt: t1, UpdatedAt: t1},
				{ID: "PROJ-1", Number: 1, Summary: "one", Status: "todo", Rank: 1, CreatedAt: t0, UpdatedAt: t0},
			}},
			{Status: "in_progress", Tasks: []cardJSON{}},
			{Status: "in_review", Tasks: []cardJSON{}},
			{Status: "done", Tasks: []cardJSON{
				{ID: "PROJ-3", Number: 3, Summary: "three", Status: "done", Rank: 0, CreatedAt: t1, UpdatedAt: t1},
			}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("board = %+v\nwant %+v", got, want)
	}

	t.Run("raw JSON", func(t *testing.T) {
		body := f.do("GET", "/api/v1/projects/PROJ/board", "").Body.String()
		for _, s := range []string{
			`{"status":"in_progress","tasks":[]}`,
			`"created_at":"2026-12-03T09:00:00.123456789Z"`,
		} {
			if !strings.Contains(body, s) {
				t.Errorf("body doesn't contain %s:\n%s", s, body)
			}
		}
		for _, s := range []string{"description", "links", "comments", "null"} {
			if strings.Contains(body, s) {
				t.Errorf("body contains %q:\n%s", s, body)
			}
		}
	})

	wantError(t, f.do("GET", "/api/v1/projects/NOPE/board", ""), http.StatusNotFound, "not_found")
	wantError(t, f.do("GET", "/api/v1/projects/nope/board", ""), http.StatusNotFound, "not_found")
}
