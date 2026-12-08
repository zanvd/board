package tracker_test

import (
	"slices"
	"testing"

	"board/tracker"
)

func TestCreateProject(t *testing.T) {
	e := newEnv(t)
	p, err := e.svc.CreateProject("PROJ", "  My project \n")
	if err != nil {
		t.Fatal(err)
	}
	want := tracker.Project{Key: "PROJ", Name: "My project", NextTaskNumber: 1}
	equal(t, "created", p, want)
	equal(t, "stored", e.snapshot().projects, []tracker.Project{want})
}

func TestCreateProjectRejectsDuplicateKey(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.task("PROJ", "keep me", tracker.StatusTodo)
	before := e.snapshot()

	_, err := e.svc.CreateProject("PROJ", "Another")
	wantErr(t, err, tracker.ErrExists)
	equal(t, "store", e.snapshot(), before)
}

func TestCreateProjectRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct{ name, key, projectName string }{
		{"lowercase key", "proj", "Name"},
		{"short key", "P", "Name"},
		{"empty name", "PROJ", "   "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			_, err := e.svc.CreateProject(tc.key, tc.projectName)
			wantErr(t, err, tracker.ErrInvalid)
			equal(t, "projects", len(e.snapshot().projects), 0)
		})
	}
}

func TestListProjects(t *testing.T) {
	e := newEnv(t)
	if got, err := e.svc.ListProjects(); err != nil || len(got) != 0 {
		t.Fatalf("empty store: got %v, %v", got, err)
	}
	e.project("ZED")
	e.project("ALPHA")
	e.tasks("ALPHA", 2, tracker.StatusTodo)
	e.tasks("ALPHA", 1, tracker.StatusDone)

	got, err := e.svc.ListProjects()
	if err != nil {
		t.Fatal(err)
	}
	want := []tracker.ProjectSummary{
		{
			Project: tracker.Project{Key: "ALPHA", Name: "Project ALPHA", NextTaskNumber: 4},
			Counts:  map[tracker.Status]int{tracker.StatusTodo: 2, tracker.StatusInProgress: 0, tracker.StatusInReview: 0, tracker.StatusDone: 1},
		},
		{
			Project: tracker.Project{Key: "ZED", Name: "Project ZED", NextTaskNumber: 1},
			Counts:  map[tracker.Status]int{tracker.StatusTodo: 0, tracker.StatusInProgress: 0, tracker.StatusInReview: 0, tracker.StatusDone: 0},
		},
	}
	equal(t, "projects", got, want)
}

type reversedProjects struct{ tracker.Tx }

func (r reversedProjects) LoadProjects() ([]tracker.Project, error) {
	projects, err := r.Tx.LoadProjects()
	slices.Reverse(projects)
	return projects, err
}

func TestListProjectsSortsByKey(t *testing.T) {
	e := newEnv(t)
	for _, key := range []string{"BETA", "ALPHA", "GAMMA"} {
		e.project(key)
	}
	got, err := e.serviceOn(func(tx tracker.Tx) tracker.Tx { return reversedProjects{tx} }).ListProjects()
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, p := range got {
		keys = append(keys, p.Project.Key)
	}
	equal(t, "keys", keys, []string{"ALPHA", "BETA", "GAMMA"})
}

func TestRenameProject(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.tasks("PROJ", 2, tracker.StatusTodo)
	tasksBefore := e.snapshot().tasks

	if err := e.svc.RenameProject("PROJ", " New name "); err != nil {
		t.Fatal(err)
	}
	s := e.snapshot()
	equal(t, "project", s.projects, []tracker.Project{{Key: "PROJ", Name: "New name", NextTaskNumber: 3}})
	equal(t, "tasks", s.tasks, tasksBefore)

	wantErr(t, e.svc.RenameProject("PROJ", " "), tracker.ErrInvalid)
	wantErr(t, e.svc.RenameProject("NOPE", "Name"), tracker.ErrNotFound)
	equal(t, "store", e.snapshot(), s)
}

func TestDeleteProject(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.project("KEEP")
	e.tasks("PROJ", 2, tracker.StatusTodo)
	e.tasks("KEEP", 1, tracker.StatusTodo)

	if err := e.svc.DeleteProject("PROJ"); err != nil {
		t.Fatal(err)
	}
	s := e.snapshot()
	equal(t, "projects", len(s.projects), 1)
	equal(t, "KEEP tasks", len(s.tasks["KEEP"]), 1)
	if _, err := e.svc.Task("PROJ-1"); err == nil {
		t.Error("PROJ-1 still exists")
	}
	wantErr(t, e.svc.DeleteProject("PROJ"), tracker.ErrNotFound)
}

func TestProject(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.project("OTHER")
	e.tasks("PROJ", 2, tracker.StatusTodo)
	e.tasks("PROJ", 1, tracker.StatusInReview)
	e.tasks("OTHER", 1, tracker.StatusTodo)

	got, err := e.svc.Project("PROJ")
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "project", got, tracker.ProjectSummary{
		Project: tracker.Project{Key: "PROJ", Name: "Project PROJ", NextTaskNumber: 4},
		Counts:  map[tracker.Status]int{tracker.StatusTodo: 2, tracker.StatusInProgress: 0, tracker.StatusInReview: 1, tracker.StatusDone: 0},
	})

	_, err = e.svc.Project("NOPE")
	wantErr(t, err, tracker.ErrNotFound)
}
