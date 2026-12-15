package sqlitestore

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"board/tracker"
)

func TestRoundTrip(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	t1 := t0.Add(90 * time.Minute)
	update(t, s, func(tx tracker.Tx) error {
		projects := []tracker.Project{{
			Key: "ZED", Name: "Last", NextTaskNumber: 1},
			{Key: "PROJ", Name: "Project", NextTaskNumber: 5},
		}
		for _, p := range projects {
			if err := tx.SaveProject(p); err != nil {
				return err
			}
		}
		for i := 1; i <= 4; i++ {
			if err := tx.SaveTask(task("PROJ", i)); err != nil {
				return err
			}
		}
		t1 := task("PROJ", 1)
		t1.Description = "line one\nline two\n\n  "
		t1.Status = tracker.StatusInReview
		t1.Rank = 7
		t1.UpdatedAt = t0.Add(time.Hour)
		t1.Links = tracker.Links{Parent: "PROJ-2", Blocks: []string{"PROJ-4", "PROJ-3"}, Related: []string{"PROJ-3"}}
		if err := tx.SaveTask(t1); err != nil {
			return err
		}
		if _, err := tx.AddComment("PROJ-1", comment("first")); err != nil {
			return err
		}
		c := comment("second\nline")
		c.Author = "bob"
		_, err := tx.AddComment("PROJ-1", c)
		return err
	})
	update(t, s, func(tx tracker.Tx) error {
		return tx.UpdateComment(tracker.Comment{ID: 2, Body: "second, edited", UpdatedAt: t1})
	})

	if got, want := loadProjects(t, s), []tracker.Project{
		{Key: "PROJ", Name: "Project", NextTaskNumber: 5},
		{Key: "ZED", Name: "Last", NextTaskNumber: 1},
	}; !reflect.DeepEqual(got, want) {
		t.Errorf("projects = %+v, want %+v", got, want)
	}

	want1 := task("PROJ", 1)
	want1.Description = "line one\nline two\n\n  "
	want1.Status = tracker.StatusInReview
	want1.Rank = 7
	want1.UpdatedAt = t0.Add(time.Hour)
	want1.Links = tracker.Links{Parent: "PROJ-2", Blocks: []string{"PROJ-4", "PROJ-3"}, Related: []string{"PROJ-3"}}
	want1.Comments = []tracker.Comment{
		{ID: 1, Author: "ann", CreatedAt: t0, UpdatedAt: t0, Body: "first"},
		{ID: 2, Author: "bob", CreatedAt: t0, UpdatedAt: t1, Body: "second, edited"},
	}
	want := []tracker.Task{want1, task("PROJ", 2), task("PROJ", 3), task("PROJ", 4)}
	if got := loadTasks(t, s, "PROJ"); !reflect.DeepEqual(got, want) {
		t.Errorf("tasks =\n%+v\nwant\n%+v", got, want)
	}
	if got := loadTasks(t, s, "ZED"); got != nil {
		t.Errorf("tasks of ZED = %+v, want none", got)
	}
}

func TestTimestampsRoundTripExactly(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	zone := time.FixedZone("CET", 3600)
	created := time.Date(2026, 3, 29, 1, 59, 59, 123456789, zone)
	updated := time.Date(2026, 3, 29, 3, 0, 0, 100, zone) // trailing zeros in the fraction
	commented := time.Date(2026, 12, 31, 23, 59, 59, 999999999, time.UTC)
	seed(t, s, "PROJ", 0)
	update(t, s, func(tx tracker.Tx) error {
		tk := task("PROJ", 1)
		tk.CreatedAt, tk.UpdatedAt = created, updated
		if err := tx.SaveTask(tk); err != nil {
			return err
		}
		_, err := tx.AddComment("PROJ-1", tracker.Comment{Author: "ann", CreatedAt: commented, UpdatedAt: commented, Body: "x"})
		return err
	})
	got := loadTasks(t, s, "PROJ")[0]
	if got.CreatedAt != created.UTC() || got.UpdatedAt != updated.UTC() {
		t.Errorf("task times = %v, %v; want %v, %v", got.CreatedAt, got.UpdatedAt, created.UTC(), updated.UTC())
	}
	if c := got.Comments[0]; c.CreatedAt != commented || c.UpdatedAt != commented || c.Edited() {
		t.Errorf("comment times = %v, %v; want %v", c.CreatedAt, c.UpdatedAt, commented)
	}
	var raw string
	if err := s.db.QueryRow(`SELECT created_at FROM tasks`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if want := "2026-03-29T00:59:59.123456789Z"; raw != want {
		t.Errorf("stored created_at = %q, want %q", raw, want)
	}
}

func TestViewRefusesWrites(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	seed(t, s, "PROJ", 1)
	writes := map[string]func(tracker.Tx) error{
		"SaveProject": func(tx tracker.Tx) error {
			return tx.SaveProject(tracker.Project{Key: "NEW", Name: "n", NextTaskNumber: 1})
		},
		"DeleteProject": func(tx tracker.Tx) error { return tx.DeleteProject("PROJ") },
		"SaveTask":      func(tx tracker.Tx) error { return tx.SaveTask(task("PROJ", 2)) },
		"DeleteTask":    func(tx tracker.Tx) error { return tx.DeleteTask("PROJ-1") },
		"AddComment":    func(tx tracker.Tx) error { _, err := tx.AddComment("PROJ-1", comment("x")); return err },
		"UpdateComment": func(tx tracker.Tx) error { return tx.UpdateComment(comment("x")) },
		"DeleteComment": func(tx tracker.Tx) error { return tx.DeleteComment(1) },
	}
	for name, write := range writes {
		if err := s.View(write); !errors.Is(err, ErrReadOnly) {
			t.Errorf("%s in View = %v, want ErrReadOnly", name, err)
		}
	}
	if got := loadTasks(t, s, "PROJ"); !reflect.DeepEqual(got, []tracker.Task{task("PROJ", 1)}) {
		t.Errorf("tasks = %+v, want unchanged", got)
	}
}

func TestDeleteProjectCascades(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	seed(t, s, "PROJ", 3)
	seed(t, s, "KEEP", 2)
	update(t, s, func(tx tracker.Tx) error {
		tk := task("PROJ", 1)
		tk.Links = tracker.Links{Parent: "PROJ-2", Blocks: []string{"PROJ-3"}, Related: []string{"PROJ-2"}}
		if err := tx.SaveTask(tk); err != nil {
			return err
		}
		keep := task("KEEP", 1)
		keep.Links.Blocks = []string{"KEEP-2"}
		if err := tx.SaveTask(keep); err != nil {
			return err
		}
		for _, id := range []string{"PROJ-1", "PROJ-3", "KEEP-2"} {
			if _, err := tx.AddComment(id, comment("on "+id)); err != nil {
				return err
			}
		}
		return nil
	})
	update(t, s, func(tx tracker.Tx) error { return tx.DeleteProject("PROJ") })

	for table, want := range map[string]int{"projects": 1, "tasks": 2, "links": 1, "comments": 1} {
		if got := count(t, s, table); got != want {
			t.Errorf("%s rows = %d, want %d", table, got, want)
		}
	}
	if got := loadTasks(t, s, "KEEP"); len(got) != 2 || len(got[0].Links.Blocks) != 1 || len(got[1].Comments) != 1 {
		t.Errorf("KEEP changed: %+v", got)
	}
}

func TestDeleteTaskCascades(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	seed(t, s, "PROJ", 3)
	update(t, s, func(tx tracker.Tx) error {
		t1 := task("PROJ", 1)
		t1.Links = tracker.Links{Parent: "PROJ-2", Blocks: []string{"PROJ-2", "PROJ-3"}, Related: []string{"PROJ-2"}}
		if err := tx.SaveTask(t1); err != nil {
			return err
		}
		t2 := task("PROJ", 2)
		t2.Links.Blocks = []string{"PROJ-3"}
		if err := tx.SaveTask(t2); err != nil {
			return err
		}
		_, err := tx.AddComment("PROJ-2", comment("gone"))
		return err
	})
	update(t, s, func(tx tracker.Tx) error { return tx.DeleteTask("PROJ-2") })

	got := loadTasks(t, s, "PROJ")
	want1 := task("PROJ", 1)
	want1.Links.Blocks = []string{"PROJ-3"}
	if want := []tracker.Task{want1, task("PROJ", 3)}; !reflect.DeepEqual(got, want) {
		t.Errorf("tasks = %+v, want %+v", got, want)
	}
	if n := count(t, s, "comments"); n != 0 {
		t.Errorf("comments rows = %d, want 0", n)
	}
}

func TestDeleteMissingIsNotFound(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	seed(t, s, "PROJ", 1)
	ops := map[string]func(tracker.Tx) error{
		"DeleteProject": func(tx tracker.Tx) error { return tx.DeleteProject("NOPE") },
		"DeleteTask":    func(tx tracker.Tx) error { return tx.DeleteTask("PROJ-9") },
		"UpdateComment": func(tx tracker.Tx) error {
			c := comment("x")
			c.ID = 42
			return tx.UpdateComment(c)
		},
		"DeleteComment": func(tx tracker.Tx) error { return tx.DeleteComment(42) },
	}
	for name, op := range ops {
		if err := s.Update(op); !errors.Is(err, tracker.ErrNotFound) {
			t.Errorf("%s = %v, want ErrNotFound", name, err)
		}
	}
}

// Regression tests: an INSERT OR REPLACE would delete the old row first, and ON DELETE CASCADE would take dependent
// rows with it.
func TestSaveKeepsDependentRows(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	seed(t, s, "PROJ", 2)
	update(t, s, func(tx tracker.Tx) error {
		t2 := task("PROJ", 2)
		t2.Links = tracker.Links{Parent: "PROJ-1", Blocks: []string{"PROJ-1"}, Related: []string{"PROJ-1"}}
		if err := tx.SaveTask(t2); err != nil {
			return err
		}
		_, err := tx.AddComment("PROJ-1", comment("stays"))
		return err
	})
	before := loadTasks(t, s, "PROJ")

	update(t, s, func(tx tracker.Tx) error {
		if err := tx.SaveProject(tracker.Project{Key: "PROJ", Name: "Renamed", NextTaskNumber: 3}); err != nil {
			return err
		}
		t1 := task("PROJ", 1)
		t1.Summary = "changed"
		t1.Comments = []tracker.Comment{{ID: 99, Body: "ignored"}} // comments are not written by SaveTask
		return tx.SaveTask(t1)
	})

	if got := loadProjects(t, s); len(got) != 1 || got[0].Name != "Renamed" {
		t.Errorf("projects = %+v", got)
	}
	after := loadTasks(t, s, "PROJ")
	before[0].Summary = "changed"
	if !reflect.DeepEqual(after, before) {
		t.Errorf("after saving project and PROJ-1:\n%+v\nwant\n%+v", after, before)
	}
}

func TestSaveTaskReplacesLinks(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	seed(t, s, "PROJ", 3)
	save := func(links tracker.Links) {
		update(t, s, func(tx tracker.Tx) error {
			tk := task("PROJ", 1)
			tk.Links = links
			return tx.SaveTask(tk)
		})
	}
	save(tracker.Links{Parent: "PROJ-2", Blocks: []string{"PROJ-2", "PROJ-3"}, Related: []string{"PROJ-3"}})
	save(tracker.Links{Blocks: []string{"PROJ-3"}})
	if got := loadTasks(t, s, "PROJ")[0].Links; !reflect.DeepEqual(got, tracker.Links{Blocks: []string{"PROJ-3"}}) {
		t.Errorf("links = %+v, want only blocks PROJ-3", got)
	}
	save(tracker.Links{})
	if n := count(t, s, "links"); n != 0 {
		t.Errorf("links rows after saving none = %d, want 0", n)
	}
}

func TestCommentIDsNotReused(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	s := openAt(t, path)
	seed(t, s, "PROJ", 2)
	var ids []int64
	add := func(taskID string) {
		update(t, s, func(tx tracker.Tx) error {
			id, err := tx.AddComment(taskID, comment("c"))
			ids = append(ids, id)
			return err
		})
	}
	add("PROJ-1")
	add("PROJ-2")
	add("PROJ-1")
	update(t, s, func(tx tracker.Tx) error { return tx.DeleteComment(3) })
	add("PROJ-2")
	if want := []int64{1, 2, 3, 4}; !reflect.DeepEqual(ids, want) {
		t.Errorf("comment IDs = %v, want %v", ids, want)
	}
	s.Close()
	s = openAt(t, path)
	update(t, s, func(tx tracker.Tx) error { return tx.DeleteComment(4) })
	add("PROJ-1")
	if got := ids[len(ids)-1]; got != 5 {
		t.Errorf("comment ID after deleting the newest and reopening = %d, want 5", got)
	}
}

func TestWritesBreakingTheSchemaFailAndChangeNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		write func(tracker.Tx) error
		want  string
	}{
		{
			name:  "task of a missing project",
			write: func(tx tracker.Tx) error { return tx.SaveTask(task("NOPE", 1)) },
			want:  `save task "NOPE-1"`,
		},
		{
			name: "link to a missing task",
			write: func(tx tracker.Tx) error {
				tk := task("PROJ", 1)
				tk.Summary = "changed"
				tk.Links.Blocks = []string{"PROJ-2", "PROJ-9"}
				return tx.SaveTask(tk)
			},
			want: `save task "PROJ-1"`,
		},
		{
			name: "same link twice",
			write: func(tx tracker.Tx) error {
				tk := task("PROJ", 1)
				tk.Links.Related = []string{"PROJ-2", "PROJ-2"}
				return tx.SaveTask(tk)
			},
			want: `save task "PROJ-1"`,
		},
		{
			name: "number taken by another ID",
			write: func(tx tracker.Tx) error {
				tk := task("PROJ", 2)
				tk.ID = "PROJ-02"
				return tx.SaveTask(tk)
			},
			want: `save task "PROJ-02"`,
		},
		{
			name:  "comment on a missing task",
			write: func(tx tracker.Tx) error { _, err := tx.AddComment("PROJ-9", comment("x")); return err },
			want:  `add comment to task "PROJ-9"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStore(t)
			seed(t, s, "PROJ", 2)
			before := loadTasks(t, s, "PROJ")
			err := s.Update(tt.write)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Update = %v, want an error containing %q", err, tt.want)
			}
			if got := loadTasks(t, s, "PROJ"); !reflect.DeepEqual(got, before) {
				t.Errorf("tasks =\n%+v\nwant unchanged\n%+v", got, before)
			}
			for _, table := range []string{"projects", "links", "comments"} {
				want := map[string]int{"projects": 1}[table]
				if n := count(t, s, table); n != want {
					t.Errorf("%s rows = %d, want %d", table, n, want)
				}
			}
		})
	}
}

func TestUpdateCommentChangesOnlyBodyAndUpdatedAt(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	seed(t, s, "PROJ", 2)
	update(t, s, func(tx tracker.Tx) error {
		_, err := tx.AddComment("PROJ-1", comment("before"))
		return err
	})
	later := t0.Add(time.Hour)
	update(t, s, func(tx tracker.Tx) error {
		return tx.UpdateComment(tracker.Comment{ID: 1, Author: "mallory", CreatedAt: later, UpdatedAt: later, Body: "after"})
	})
	got := loadTasks(t, s, "PROJ")
	want := []tracker.Comment{{ID: 1, Author: "ann", CreatedAt: t0, UpdatedAt: later, Body: "after"}}
	if !reflect.DeepEqual(got[0].Comments, want) {
		t.Errorf("comments = %+v, want %+v", got[0].Comments, want)
	}
	if got[1].Comments != nil {
		t.Errorf("PROJ-2 comments = %+v, want none", got[1].Comments)
	}
}
