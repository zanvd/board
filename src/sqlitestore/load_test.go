package sqlitestore

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"board/tracker"
)

func TestInvalidRowsNameTheRow(t *testing.T) {
	t.Parallel()
	const ts = "2026-11-26T09:00:00Z"
	tests := []struct {
		name    string
		sql     []string
		project bool // the error comes from LoadProjects instead of LoadTasks
		want    string
	}{
		{
			name: "bad status",
			sql:  []string{`UPDATE tasks SET status = 'doing' WHERE id = 'PROJ-3'`},
			want: `tasks row "PROJ-3": invalid status "doing"`,
		},
		{
			name: "malformed ID",
			sql:  []string{`UPDATE tasks SET id = 'PROJ-03' WHERE id = 'PROJ-3'`},
			want: `tasks row "PROJ-03": task ID "PROJ-03" does not match`,
		},
		{
			name: "ID of another number",
			sql:  []string{`UPDATE tasks SET number = 7 WHERE id = 'PROJ-3'`},
			want: `tasks row "PROJ-3": task ID "PROJ-3" does not match`,
		},
		{
			name: "negative rank",
			sql:  []string{`UPDATE tasks SET rank = -1 WHERE id = 'PROJ-2'`},
			want: `tasks row "PROJ-2": rank -1 must not be negative`,
		},
		{
			name: "empty summary",
			sql:  []string{`UPDATE tasks SET summary = '  ' WHERE id = 'PROJ-2'`},
			want: `tasks row "PROJ-2": summary must not be empty`,
		},
		{
			name: "text in an integer column",
			sql:  []string{`UPDATE tasks SET rank = 'first' WHERE id = 'PROJ-2'`},
			want: `tasks row "PROJ-2": rank "first" is not an integer`,
		},
		{
			name: "bad timestamp",
			sql:  []string{`UPDATE tasks SET updated_at = '2026-11-26 09:00' WHERE id = 'PROJ-1'`},
			want: `tasks row "PROJ-1": updated_at "2026-11-26 09:00" is not an RFC 3339 timestamp`,
		},
		{
			name: "bad link kind",
			sql:  []string{`INSERT INTO links VALUES ('PROJ-1', 'child', 'PROJ-2')`},
			want: `links row "PROJ-1 child PROJ-2": invalid link kind "child"`,
		},
		{
			name: "link to itself",
			sql:  []string{`INSERT INTO links VALUES ('PROJ-1', 'blocks', 'PROJ-1')`},
			want: `links row "PROJ-1 blocks PROJ-1": link to the task itself`,
		},
		{
			name: "link to another project",
			sql:  []string{`INSERT INTO links VALUES ('PROJ-1', 'related', 'OTHER-1')`},
			want: `links row "PROJ-1 related OTHER-1": target "OTHER-1" is not a task of project "PROJ"`,
		},
		{
			name: "second parent",
			sql: []string{
				`INSERT INTO links VALUES ('PROJ-1', 'parent', 'PROJ-2')`,
				`INSERT INTO links VALUES ('PROJ-1', 'parent', 'PROJ-3')`,
			},
			want: `links row "PROJ-1 parent PROJ-3": second parent (already "PROJ-2")`,
		},
		{
			name: "empty comment body",
			sql:  []string{`INSERT INTO comments (task_id, author, created_at, updated_at, body) VALUES ('PROJ-2', 'ann', '` + ts + `', '` + ts + `', ' ')`},
			want: `comments row 1: comment body must not be empty`,
		},
		{
			name: "bad comment timestamp",
			sql:  []string{`INSERT INTO comments (task_id, author, created_at, updated_at, body) VALUES ('PROJ-2', 'ann', 'yesterday', '` + ts + `', 'hi')`},
			want: `comments row 1: created_at "yesterday" is not an RFC 3339 timestamp`,
		},
		{
			name:    "bad project key",
			sql:     []string{`INSERT INTO projects VALUES ('lower', 'Lower', 1)`},
			project: true,
			want:    `projects row "lower": project key "lower" must be`,
		},
		{
			name:    "bad next task number",
			sql:     []string{`UPDATE projects SET next_task_number = 0 WHERE key = 'OTHER'`},
			project: true,
			want:    `projects row "OTHER": next task number 0 must be at least 1`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStore(t)
			seed(t, s, "PROJ", 3)
			seed(t, s, "OTHER", 1)
			for _, q := range tt.sql {
				exec(t, s, q)
			}
			err := s.View(func(tx tracker.Tx) error {
				if tt.project {
					_, err := tx.LoadProjects()
					return err
				}
				_, err := tx.LoadTasks("PROJ")
				return err
			})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("load = %v, want an error containing %q", err, tt.want)
			}
			if !errors.Is(err, tracker.ErrInvalid) {
				t.Errorf("load = %v, want it to wrap ErrInvalid", err)
			}
			if !errors.Is(err, tracker.ErrCorrupt) {
				t.Errorf("load = %v, want it to wrap ErrCorrupt", err)
			}
		})
	}
}

func TestParentCycleByHandIsReported(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	seed(t, s, "PROJ", 3)
	exec(t, s, `INSERT INTO links VALUES ('PROJ-1', 'parent', 'PROJ-2'), ('PROJ-2', 'parent', 'PROJ-1')`)
	svc := tracker.NewService(s, tracker.SystemClock{})
	if _, err := svc.Task("PROJ-1"); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddLink("PROJ-3", tracker.LinkParent, "PROJ-1"); !errors.Is(err, tracker.ErrCycle) {
		t.Fatalf("AddLink = %v, want ErrCycle", err)
	}
}

func TestCreateTaskWithLinksSatisfiesForeignKeys(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	seed(t, s, "PROJ", 2)
	exec(t, s, `UPDATE tasks SET rank = rank + 3`) // gaps, so the neighbours are saved too
	svc := tracker.NewService(s, tracker.SystemClock{})

	created, err := svc.CreateTask(
		"PROJ",
		tracker.NewTask{
			Summary: "new",
			Status:  tracker.StatusTodo,
			Links: []tracker.NewLink{
				{Kind: tracker.LinkChild, TaskID: "PROJ-1"},
				{Kind: tracker.LinkBlockedBy, TaskID: "PROJ-2"},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := svc.Task("PROJ-3")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(created, stored) {
		t.Errorf("CreateTask returned\n%+v\nstored\n%+v", created, stored)
	}
	if len(stored.Links) != 2 {
		t.Errorf("links = %+v, want 2", stored.Links)
	}
}

func TestLoadProjectsEmpty(t *testing.T) {
	t.Parallel()
	if got := loadProjects(t, newStore(t)); got == nil || len(got) != 0 {
		t.Errorf("LoadProjects = %#v, want an empty slice", got)
	}
}

func TestLoadReadsRows(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	exec(t, s, `INSERT INTO projects VALUES ('ZED', 'Last', 1), ('PROJ', 'Project', 4), ('OTHER', 'Other', 3)`)
	exec(t, s, `INSERT INTO tasks VALUES
		('PROJ-3', 'PROJ', 3, 'third', '', 'done', 0, '2026-11-26T09:00:00Z', '2026-11-26T09:00:00Z'),
		('OTHER-1', 'OTHER', 1, 'other one', '', 'todo', 0, '2026-11-26T09:00:00Z', '2026-11-26T09:00:00Z'),
		('PROJ-1', 'PROJ', 1, CAST('first' AS BLOB), 'line one' || char(10) || 'line two', 'in_progress', 2,
			'2026-11-26T10:00:00+01:00', '2026-11-26T09:30:00.5Z'),
		('OTHER-2', 'OTHER', 2, 'other two', '', 'todo', 1, '2026-11-26T09:00:00Z', '2026-11-26T09:00:00Z'),
		('PROJ-2', 'PROJ', 2, 'second', '', 'in_review', 1, '2026-11-26T09:00:00Z', '2026-11-26T09:00:00Z')`)
	exec(t, s, `INSERT INTO links VALUES
		('PROJ-1', 'related', 'PROJ-3'),
		('PROJ-1', 'blocks', 'PROJ-3'),
		('OTHER-2', 'parent', 'OTHER-1'),
		('PROJ-1', 'blocks', 'PROJ-2'),
		('PROJ-3', 'parent', 'PROJ-1'),
		('PROJ-1', 'parent', 'PROJ-2')`)
	exec(t, s, `INSERT INTO comments (task_id, author, created_at, updated_at, body) VALUES
		('PROJ-2', 'ann', '2026-11-26T09:00:00Z', '2026-11-26T09:00:00Z', 'one'),
		('OTHER-1', 'ann', '2026-11-26T09:00:00Z', '2026-11-26T09:00:00Z', 'two'),
		('PROJ-1', 'bob', '2026-11-26T09:00:00Z', '2026-11-26T11:00:00+01:00', 'three'),
		('PROJ-2', 'bob', '2026-11-26T09:00:00Z', '2026-11-26T09:00:00Z', 'four')`)

	if got, want := loadProjects(t, s), []tracker.Project{
		{Key: "OTHER", Name: "Other", NextTaskNumber: 3},
		{Key: "PROJ", Name: "Project", NextTaskNumber: 4},
		{Key: "ZED", Name: "Last", NextTaskNumber: 1},
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("projects = %+v, want %+v", got, want)
	}

	t1 := tracker.Task{
		ID: "PROJ-1", ProjectKey: "PROJ", Number: 1, Summary: "first", Description: "line one\nline two",
		Status: tracker.StatusInProgress, Rank: 2, CreatedAt: t0, UpdatedAt: t0.Add(30*time.Minute + 500*time.Millisecond),
		Links:    tracker.Links{Parent: "PROJ-2", Blocks: []string{"PROJ-3", "PROJ-2"}, Related: []string{"PROJ-3"}},
		Comments: []tracker.Comment{{ID: 3, Author: "bob", CreatedAt: t0, UpdatedAt: t0.Add(time.Hour), Body: "three"}},
	}
	t2 := tracker.Task{
		ID: "PROJ-2", ProjectKey: "PROJ", Number: 2, Summary: "second",
		Status: tracker.StatusInReview, Rank: 1, CreatedAt: t0, UpdatedAt: t0,
		Comments: []tracker.Comment{
			{ID: 1, Author: "ann", CreatedAt: t0, UpdatedAt: t0, Body: "one"},
			{ID: 4, Author: "bob", CreatedAt: t0, UpdatedAt: t0, Body: "four"},
		},
	}
	t3 := tracker.Task{
		ID: "PROJ-3", ProjectKey: "PROJ", Number: 3, Summary: "third",
		Status: tracker.StatusDone, CreatedAt: t0, UpdatedAt: t0,
		Links: tracker.Links{Parent: "PROJ-1"},
	}
	if got, want := loadTasks(t, s, "PROJ"), []tracker.Task{t1, t2, t3}; !reflect.DeepEqual(got, want) {
		t.Errorf("tasks =\n%+v\nwant\n%+v", got, want)
	}
	if got := loadTasks(t, s, "ZED"); got != nil {
		t.Errorf("tasks of ZED = %+v, want none", got)
	}
}
