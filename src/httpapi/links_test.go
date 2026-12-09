package httpapi

import (
	"net/http"
	"reflect"
	"testing"

	"board/tracker"
)

func TestLinkKindsRoundTrip(t *testing.T) {
	for _, c := range []struct {
		kind string
		// The link as PROJ-2 then lists it.
		onOther string
		// Who is PROJ-1's parent afterwards, "" for none.
		parentOf1 string
	}{
		{"parent", "child", "PROJ-2"},
		{"child", "parent", ""},
		{"blocks", "blocked_by", ""},
		{"blocked_by", "blocks", ""},
		{"related", "related", ""},
	} {
		t.Run(c.kind, func(t *testing.T) {
			f := newFixture(t)
			f.project(t, "PROJ", "Project")
			f.task(t, "PROJ", "one", tracker.StatusTodo)
			f.task(t, "PROJ", "two", tracker.StatusTodo)
			wantStatus(t, f.do("POST", "/api/v1/tasks/PROJ-1/links", `{"kind":"`+c.kind+`","task_id":"PROJ-2"}`), http.StatusNoContent)
			// A repeated link is not an error.
			wantStatus(t, f.do("POST", "/api/v1/tasks/PROJ-1/links", `{"kind":"`+c.kind+`","task_id":"PROJ-2"}`), http.StatusNoContent)

			one := wantJSON[taskJSON](t, f.do("GET", "/api/v1/tasks/PROJ-1", ""), http.StatusOK)
			if want := []linkedTaskJSON{{c.kind, "PROJ-2", "two", "todo"}}; !reflect.DeepEqual(one.Links, want) {
				t.Errorf("PROJ-1 links = %+v, want %+v", one.Links, want)
			}
			two := wantJSON[taskJSON](t, f.do("GET", "/api/v1/tasks/PROJ-2", ""), http.StatusOK)
			if want := []linkedTaskJSON{{c.onOther, "PROJ-1", "one", "todo"}}; !reflect.DeepEqual(two.Links, want) {
				t.Errorf("PROJ-2 links = %+v, want %+v", two.Links, want)
			}
			d, err := f.svc.Task("PROJ-1")
			if err != nil {
				t.Fatal(err)
			}
			if d.Task.Links.Parent != c.parentOf1 {
				t.Errorf("PROJ-1 parent = %q, want %q", d.Task.Links.Parent, c.parentOf1)
			}

			l := one.Links[0]
			wantStatus(t, f.do("DELETE", "/api/v1/tasks/PROJ-1/links/"+l.Kind+"/"+l.ID, ""), http.StatusNoContent)
			one = wantJSON[taskJSON](t, f.do("GET", "/api/v1/tasks/PROJ-1", ""), http.StatusOK)
			if len(one.Links) != 0 {
				t.Errorf("links after removing = %+v", one.Links)
			}
			wantError(t, f.do("DELETE", "/api/v1/tasks/PROJ-1/links/"+l.Kind+"/"+l.ID, ""), 404, "not_found")
		})
	}
}

func TestLinkErrors(t *testing.T) {
	f := newFixture(t)
	f.project(t, "PROJ", "Project")
	f.task(t, "PROJ", "one", tracker.StatusTodo)
	f.task(t, "PROJ", "two", tracker.StatusTodo)
	if err := f.svc.AddLink("PROJ-1", tracker.LinkParent, "PROJ-2"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, method, path, body string
		status                   int
		code                     string
	}{
		{"cycle", "POST", "/api/v1/tasks/PROJ-2/links", `{"kind":"parent","task_id":"PROJ-1"}`, 422, "cycle"},
		{"self", "POST", "/api/v1/tasks/PROJ-1/links", `{"kind":"related","task_id":"PROJ-1"}`, 422, "invalid"},
		{"bad kind in body", "POST", "/api/v1/tasks/PROJ-1/links", `{"kind":"x","task_id":"PROJ-2"}`, 422, "invalid"},
		{"unknown other task", "POST", "/api/v1/tasks/PROJ-1/links", `{"kind":"related","task_id":"PROJ-9"}`, 404, "not_found"},
		{"missing task_id", "POST", "/api/v1/tasks/PROJ-1/links", `{"kind":"related"}`, 400, "bad_request"},
		{"bad kind in path", "DELETE", "/api/v1/tasks/PROJ-1/links/x/PROJ-2", "", 404, "not_found"},
		{"malformed other ID in path", "DELETE", "/api/v1/tasks/PROJ-1/links/parent/two", "", 404, "not_found"},
	} {
		t.Run(c.name, func(t *testing.T) {
			wantError(t, f.do(c.method, c.path, c.body), c.status, c.code)
		})
	}
}
