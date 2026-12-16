package mcpserver

import (
	"errors"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"board/tracker"
	"board/tracker/trackertest"
)

func TestListProjects(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "ZZ")
	ts.seedProject(t, "AB",
		tracker.NewTask{Summary: "One"},
		tracker.NewTask{Summary: "Two", Status: tracker.StatusDone},
		tracker.NewTask{Summary: "Three", Status: tracker.StatusDone},
	)
	cs := session(t, ts.Server)

	got := resultOf[projectListJSON](t, call(t, cs, "list_projects", nil))
	want := `{"projects":[` +
		`{"key":"AB","name":"Project AB","counts":{"done":2,"in_progress":0,"in_review":0,"todo":1}},` +
		`{"key":"ZZ","name":"Project ZZ","counts":{"done":0,"in_progress":0,"in_review":0,"todo":0}}]}`
	if mustJSON(t, got) != want {
		t.Errorf("list_projects = %s, want %s", mustJSON(t, got), want)
	}
}

func TestListProjectsWithNoProjects(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)
	if got := textOf(t, call(t, cs, "list_projects", nil)); got != `{"projects":[]}` {
		t.Errorf("list_projects = %s, want an empty list", got)
	}
}

func TestGetProject(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD", tracker.NewTask{Summary: "One", Status: tracker.StatusInReview})
	cs := session(t, ts.Server)

	got := resultOf[projectSummaryJSON](t, call(t, cs, "get_project", map[string]any{"key": "BRD"}))
	want := `{"key":"BRD","name":"Project BRD","counts":{"done":0,"in_progress":0,"in_review":1,"todo":0}}`
	if mustJSON(t, got) != want {
		t.Errorf("get_project = %s, want %s", mustJSON(t, got), want)
	}
}

func TestCreateProject(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	cs := session(t, ts.Server)

	got := resultOf[projectJSON](t, call(t, cs, "create_project", map[string]any{"key": "BRD", "name": "  Board  "}))
	if want := (projectJSON{Key: "BRD", Name: "Board"}); got != want {
		t.Errorf("create_project = %+v, want %+v", got, want)
	}
	stored, err := ts.deps.Service.Project("BRD")
	if err != nil || stored.Project.Name != "Board" {
		t.Errorf("stored project = %+v, %v; want Board", stored.Project, err)
	}
}

func TestRenameProject(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD")
	cs := session(t, ts.Server)

	got := confirmationOf(t, call(t, cs, "rename_project", map[string]any{"key": "BRD", "name": "Renamed"}))
	if got != "Renamed project BRD." {
		t.Errorf("confirmation = %q", got)
	}
	stored, err := ts.deps.Service.Project("BRD")
	if err != nil || stored.Project.Name != "Renamed" {
		t.Errorf("stored project = %+v, %v; want Renamed", stored.Project, err)
	}
}

func TestDeleteProject(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD", tracker.NewTask{Summary: "One"})
	ts.seedProject(t, "AB")
	cs := session(t, ts.Server)

	got := confirmationOf(t, call(t, cs, "delete_project", map[string]any{"key": "BRD"}))
	if got != "Deleted project BRD with all its tasks, comments and links." {
		t.Errorf("confirmation = %q", got)
	}
	if _, err := ts.deps.Service.Project("BRD"); !errors.Is(err, tracker.ErrNotFound) {
		t.Errorf("deleted project: %v, want ErrNotFound", err)
	}
	if _, err := ts.deps.Service.Task("BRD-1"); !errors.Is(err, tracker.ErrNotFound) {
		t.Errorf("deleted project's task: %v, want ErrNotFound", err)
	}
	if _, err := ts.deps.Service.Project("AB"); err != nil {
		t.Errorf("other project: %v", err)
	}
}

func TestGetBoard(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	tasks := ts.seedProject(t, "BRD",
		tracker.NewTask{Summary: "Top"},
		tracker.NewTask{Summary: "Done", Status: tracker.StatusDone},
		tracker.NewTask{Summary: "Bottom"},
	)
	cs := session(t, ts.Server)

	got := resultOf[boardJSON](t, call(t, cs, "get_board", map[string]any{"key": "BRD"}))
	if got.Project != (projectJSON{Key: "BRD", Name: "Project BRD"}) {
		t.Errorf("project = %+v", got.Project)
	}
	if len(got.Columns) != len(tracker.Statuses) {
		t.Fatalf("got %d columns, want %d", len(got.Columns), len(tracker.Statuses))
	}
	want := map[tracker.Status][]cardJSON{
		tracker.StatusTodo: {toCard(tasks[0].Task), toCard(tasks[2].Task)},
		tracker.StatusDone: {toCard(tasks[1].Task)},
	}
	for i, st := range tracker.Statuses {
		col := got.Columns[i]
		cards := want[st]
		if cards == nil {
			cards = []cardJSON{}
		}
		if col.Status != string(st) || mustJSON(t, col.Tasks) != mustJSON(t, cards) {
			t.Errorf("columns[%d] = %s %s, want %s %s", i, col.Status, mustJSON(t, col.Tasks), st, mustJSON(t, cards))
		}
	}
	if todo := got.Columns[0].Tasks; len(todo) != 2 || todo[0].Rank != 0 || todo[1].Rank != 1 {
		t.Errorf("todo = %+v, want positions 0 and 1", todo)
	}
}

func TestProjectToolErrors(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD")
	cs := session(t, ts.Server)

	tests := []struct {
		tool string
		args map[string]any
		code string
	}{
		{"get_project", map[string]any{"key": "NOPE"}, "not_found"},
		{"rename_project", map[string]any{"key": "NOPE", "name": "x"}, "not_found"},
		{"delete_project", map[string]any{"key": "NOPE"}, "not_found"},
		{"get_board", map[string]any{"key": "NOPE"}, "not_found"},
		{"create_project", map[string]any{"key": "BRD", "name": "Again"}, "exists"},
		{"create_project", map[string]any{"key": "b", "name": "Bad key"}, "invalid"},
		{"create_project", map[string]any{"key": "NEW", "name": "  "}, "invalid"},
		{"rename_project", map[string]any{"key": "BRD", "name": ""}, "invalid"},
	}
	for _, tt := range tests {
		if got := errorOf(t, call(t, cs, tt.tool, tt.args)); got.Code != tt.code || got.Message == "" {
			t.Errorf("%s %v = %+v, want code %s", tt.tool, tt.args, got, tt.code)
		}
	}

	// No failed call changed anything.
	got := resultOf[projectListJSON](t, call(t, cs, "list_projects", nil))
	if len(got.Projects) != 1 || got.Projects[0].Name != "Project BRD" {
		t.Errorf("projects = %+v, want only BRD, unchanged", got.Projects)
	}
}

func TestProjectReadToolsReportStoreFailures(t *testing.T) {
	t.Parallel()
	ts := newTestServer()
	ts.seedProject(t, "BRD")
	ts.store.FailOn(func(string, string) error { return errors.New("disk on fire") })
	cs := session(t, ts.Server)

	for tool, args := range map[string]any{
		"list_projects": nil,
		"get_project":   map[string]any{"key": "BRD"},
		"get_board":     map[string]any{"key": "BRD"},
	} {
		if got := errorOf(t, call(t, cs, tool, args)); got.Code != "internal" {
			t.Errorf("%s = %+v, want internal", tool, got)
		}
	}
}

// projectsNoViewStore fails every read transaction, so that a write tool which read back its result would fail.
type projectsNoViewStore struct{ *trackertest.Store }

func (projectsNoViewStore) View(func(tracker.Tx) error) error {
	return errors.New("read after a write")
}

func TestProjectWriteToolsDoNotReadBack(t *testing.T) {
	t.Parallel()
	cs := session(t, newServer(projectsNoViewStore{trackertest.NewStore()}))

	resultOf[projectJSON](t, call(t, cs, "create_project", map[string]any{"key": "BRD", "name": "Board"}))
	confirmationOf(t, call(t, cs, "rename_project", map[string]any{"key": "BRD", "name": "Renamed"}))
	confirmationOf(t, call(t, cs, "delete_project", map[string]any{"key": "BRD"}))
}

func TestProjectToolAnnotations(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)
	for name, want := range map[string]*mcp.ToolAnnotations{
		"list_projects":  readOnly(),
		"get_project":    readOnly(),
		"create_project": writes(),
		"rename_project": writes(),
		"delete_project": destructive(),
		"get_board":      readOnly(),
	} {
		checkAnnotations(t, cs, name, want)
	}
}

func TestProjectToolDescriptions(t *testing.T) {
	t.Parallel()
	cs := session(t, newTestServer().Server)
	for name, parts := range map[string][]string{
		"create_project": {"2-10 characters: A-Z first, then A-Z or 0-9", "can't be changed later"},
		"delete_project": {"Permanently deletes", "tasks, comments and links", "confirm with the user first"},
	} {
		desc := listedTool(t, cs, name).Description
		for _, p := range parts {
			if !strings.Contains(desc, p) {
				t.Errorf("%s description %q doesn't say %q", name, desc, p)
			}
		}
	}
}
