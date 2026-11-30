package trackertest_test

import (
	"errors"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"board/tracker"
	"board/tracker/trackertest"
)

var t0 = time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)

func task(key string, n int) tracker.Task {
	return tracker.Task{
		ID: tracker.FormatID(key, n), ProjectKey: key, Number: n,
		Summary: "task " + strconv.Itoa(n), Status: tracker.StatusTodo, Rank: n - 1,
		CreatedAt: t0, UpdatedAt: t0,
	}
}

func comment(body string) tracker.Comment {
	return tracker.Comment{Author: "ann", CreatedAt: t0, UpdatedAt: t0, Body: body}
}

func update(t *testing.T, s *trackertest.Store, fn func(tracker.Tx) error) {
	t.Helper()
	if err := s.Update(fn); err != nil {
		t.Fatal(err)
	}
}

// seeded returns a store with project PROJ holding PROJ-1 and PROJ-2.
func seeded(t *testing.T) *trackertest.Store {
	t.Helper()
	s := trackertest.NewStore()
	update(t, s, func(tx tracker.Tx) error {
		if err := tx.SaveProject(tracker.Project{Key: "PROJ", Name: "Project", NextTaskNumber: 3}); err != nil {
			return err
		}
		if err := tx.SaveTask(task("PROJ", 1)); err != nil {
			return err
		}
		return tx.SaveTask(task("PROJ", 2))
	})
	return s
}

func loadTasks(t *testing.T, s *trackertest.Store, key string) []tracker.Task {
	t.Helper()
	var out []tracker.Task
	if err := s.View(func(tx tracker.Tx) (err error) {
		out, err = tx.LoadTasks(key)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func loadProjects(t *testing.T, s *trackertest.Store) []tracker.Project {
	t.Helper()
	var out []tracker.Project
	if err := s.View(func(tx tracker.Tx) (err error) {
		out, err = tx.LoadProjects()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestUpdateRollsBackOnError(t *testing.T) {
	s := seeded(t)
	boom := errors.New("boom")
	err := s.Update(func(tx tracker.Tx) error {
		if err := tx.SaveProject(tracker.Project{Key: "OTHER", Name: "Other", NextTaskNumber: 1}); err != nil {
			return err
		}
		changed := task("PROJ", 1)
		changed.Summary = "changed"
		if err := tx.SaveTask(changed); err != nil {
			return err
		}
		if err := tx.DeleteTask("PROJ-2"); err != nil {
			return err
		}
		if _, err := tx.AddComment("PROJ-1", comment("hi")); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Update error = %v, want boom", err)
	}
	if got := loadProjects(t, s); len(got) != 1 || got[0].Key != "PROJ" {
		t.Errorf("projects = %+v, want only PROJ", got)
	}
	tasks := loadTasks(t, s, "PROJ")
	if len(tasks) != 2 || tasks[0].Summary != "task 1" || len(tasks[0].Comments) != 0 {
		t.Errorf("tasks = %+v, want the original two", tasks)
	}
}

func TestUpdateRollsBackOnPanic(t *testing.T) {
	s := seeded(t)
	func() {
		defer func() { _ = recover() }()
		_ = s.Update(func(tx tracker.Tx) error {
			_ = tx.DeleteTask("PROJ-1")
			panic("boom")
		})
	}()
	if got := loadTasks(t, s, "PROJ"); len(got) != 2 {
		t.Errorf("got %d tasks after a panic, want 2", len(got))
	}
	// The store must still be usable: the panic didn't leave it locked.
	update(t, s, func(tx tracker.Tx) error { return tx.DeleteTask("PROJ-1") })
}

func TestUpdateCommits(t *testing.T) {
	s := seeded(t)
	update(t, s, func(tx tracker.Tx) error {
		changed := task("PROJ", 1)
		changed.Summary = "changed"
		return tx.SaveTask(changed)
	})
	if got := loadTasks(t, s, "PROJ")[0].Summary; got != "changed" {
		t.Errorf("summary = %q, want changed", got)
	}
}

func TestUpdateSeesItsOwnWrites(t *testing.T) {
	s := seeded(t)
	update(t, s, func(tx tracker.Tx) error {
		if err := tx.DeleteTask("PROJ-1"); err != nil {
			return err
		}
		tasks, err := tx.LoadTasks("PROJ")
		if err != nil {
			return err
		}
		if len(tasks) != 1 {
			t.Errorf("inside Update: %d tasks, want 1", len(tasks))
		}
		return nil
	})
}

func TestLoadedValuesAreCopies(t *testing.T) {
	s := seeded(t)
	update(t, s, func(tx tracker.Tx) error {
		a := task("PROJ", 1)
		a.Links.Blocks = []string{"PROJ-2"}
		a.Links.Related = []string{"PROJ-2"}
		if err := tx.SaveTask(a); err != nil {
			return err
		}
		_, err := tx.AddComment("PROJ-1", comment("original"))
		return err
	})

	loaded := loadTasks(t, s, "PROJ")
	loaded[0].Summary = "mutated"
	loaded[0].Links.Blocks[0] = "X-1"
	loaded[0].Links.Related[0] = "X-1"
	loaded[0].Comments[0].Body = "mutated"

	again := loadTasks(t, s, "PROJ")
	if again[0].Summary != "task 1" || again[0].Links.Blocks[0] != "PROJ-2" ||
		again[0].Links.Related[0] != "PROJ-2" || again[0].Comments[0].Body != "original" {
		t.Errorf("store changed through a loaded task: %+v", again)
	}
}

func TestSavedValuesAreCopies(t *testing.T) {
	s := seeded(t)
	blocks := []string{"PROJ-2"}
	a := task("PROJ", 1)
	a.Links.Blocks = blocks
	update(t, s, func(tx tracker.Tx) error { return tx.SaveTask(a) })
	blocks[0] = "X-1"
	if got := loadTasks(t, s, "PROJ")[0].Links.Blocks; !reflect.DeepEqual(got, []string{"PROJ-2"}) {
		t.Errorf("Blocks = %v, want [PROJ-2]", got)
	}
}

func TestEmptyCollectionsAreNil(t *testing.T) {
	s := seeded(t)
	a := task("PROJ", 1)
	a.Links.Blocks = []string{}
	update(t, s, func(tx tracker.Tx) error { return tx.SaveTask(a) })
	got := loadTasks(t, s, "PROJ")[0]
	if got.Links.Blocks != nil || got.Links.Related != nil {
		t.Errorf("empty collections should load as nil: %+v", got)
	}
}

func TestLinkOrderIsInsertionOrder(t *testing.T) {
	// Not sorted: the service must not rely on the store for link order.
	s := seeded(t)
	update(t, s, func(tx tracker.Tx) error {
		for _, n := range []int{3, 10} {
			if err := tx.SaveTask(task("PROJ", n)); err != nil {
				return err
			}
		}
		a := task("PROJ", 1)
		a.Links.Blocks = []string{"PROJ-10", "PROJ-2", "PROJ-3"}
		return tx.SaveTask(a)
	})
	want := []string{"PROJ-10", "PROJ-2", "PROJ-3"}
	if got := loadTasks(t, s, "PROJ")[0].Links.Blocks; !reflect.DeepEqual(got, want) {
		t.Errorf("Blocks = %v, want %v", got, want)
	}
}

func TestTimesComeBackInUTCWithoutMonotonicReading(t *testing.T) {
	s := seeded(t)
	zone := time.FixedZone("UTC+5", 5*3600)
	local := time.Date(2026, 11, 26, 14, 0, 0, 123, zone)
	withMono := time.Now() // carries a monotonic reading

	update(t, s, func(tx tracker.Tx) error {
		a := task("PROJ", 1)
		a.CreatedAt, a.UpdatedAt = local, withMono
		if err := tx.SaveTask(a); err != nil {
			return err
		}
		id, err := tx.AddComment("PROJ-1", tracker.Comment{Author: "ann", CreatedAt: local, UpdatedAt: local, Body: "x"})
		if err != nil {
			return err
		}
		return tx.UpdateComment(tracker.Comment{ID: id, Body: "y", UpdatedAt: withMono})
	})
	got := loadTasks(t, s, "PROJ")[0]
	c := got.Comments[0]
	times := map[string]time.Time{
		"created_at":         got.CreatedAt,
		"updated_at":         got.UpdatedAt,
		"comment created_at": c.CreatedAt,
		"comment updated_at": c.UpdatedAt,
	}
	for name, v := range times {
		if v.Location() != time.UTC {
			t.Errorf("%s is in %v, want UTC", name, v.Location())
		}
		if !v.Equal(v.Round(0)) || v != v.Round(0) {
			t.Errorf("%s still has a monotonic reading", name)
		}
	}
	if !got.CreatedAt.Equal(local) || got.CreatedAt != local.UTC() {
		t.Errorf("created_at = %v, want the same instant as %v", got.CreatedAt, local)
	}
}

func TestViewRefusesWrites(t *testing.T) {
	s := seeded(t)
	writes := map[string]func(tracker.Tx) error{
		"SaveProject": func(tx tracker.Tx) error {
			return tx.SaveProject(tracker.Project{Key: "NEW", Name: "n", NextTaskNumber: 1})
		},
		"DeleteProject": func(tx tracker.Tx) error { return tx.DeleteProject("PROJ") },
		"SaveTask":      func(tx tracker.Tx) error { return tx.SaveTask(task("PROJ", 3)) },
		"DeleteTask":    func(tx tracker.Tx) error { return tx.DeleteTask("PROJ-1") },
		"AddComment": func(tx tracker.Tx) error {
			_, err := tx.AddComment("PROJ-1", comment("x"))
			return err
		},
		"UpdateComment": func(tx tracker.Tx) error { return tx.UpdateComment(tracker.Comment{ID: 1}) },
		"DeleteComment": func(tx tracker.Tx) error { return tx.DeleteComment(1) },
	}
	for name, write := range writes {
		err := s.View(write)
		if !errors.Is(err, trackertest.ErrReadOnly) {
			t.Errorf("%s in View: error = %v, want ErrReadOnly", name, err)
		}
	}
	if got := loadTasks(t, s, "PROJ"); len(got) != 2 {
		t.Errorf("View changed the store: %d tasks", len(got))
	}
}

func TestLoadOrder(t *testing.T) {
	s := trackertest.NewStore()
	update(t, s, func(tx tracker.Tx) error {
		for _, k := range []string{"ZED", "ABC", "MID"} {
			if err := tx.SaveProject(tracker.Project{Key: k, Name: k, NextTaskNumber: 11}); err != nil {
				return err
			}
		}
		for _, n := range []int{10, 2, 1} {
			if err := tx.SaveTask(task("ABC", n)); err != nil {
				return err
			}
		}
		_ = tx.SaveTask(task("ABC", 3))
		_, _ = tx.AddComment("ABC-1", comment("first"))
		_, err := tx.AddComment("ABC-1", comment("second"))
		return err
	})
	var keys []string
	for _, p := range loadProjects(t, s) {
		keys = append(keys, p.Key)
	}
	if !reflect.DeepEqual(keys, []string{"ABC", "MID", "ZED"}) {
		t.Errorf("project order = %v", keys)
	}
	var numbers []int
	for _, tk := range loadTasks(t, s, "ABC") {
		numbers = append(numbers, tk.Number)
	}
	if !reflect.DeepEqual(numbers, []int{1, 2, 3, 10}) {
		t.Errorf("task order = %v", numbers)
	}
	c := loadTasks(t, s, "ABC")[0].Comments
	if len(c) != 2 || c[0].Body != "first" || c[1].Body != "second" || c[0].ID >= c[1].ID {
		t.Errorf("comments = %+v, want sorted by ID", c)
	}
}

func TestLoadTasksOnlyReturnsOneProject(t *testing.T) {
	s := seeded(t)
	update(t, s, func(tx tracker.Tx) error {
		if err := tx.SaveProject(tracker.Project{Key: "OTH", Name: "o", NextTaskNumber: 2}); err != nil {
			return err
		}
		return tx.SaveTask(task("OTH", 1))
	})
	if got := loadTasks(t, s, "OTH"); len(got) != 1 || got[0].ID != "OTH-1" {
		t.Errorf("tasks = %+v", got)
	}
	if got := loadTasks(t, s, "NONE"); len(got) != 0 {
		t.Errorf("unknown project gave %d tasks", len(got))
	}
}

func TestSaveProjectKeepsTasks(t *testing.T) {
	s := seeded(t)
	update(t, s, func(tx tracker.Tx) error {
		return tx.SaveProject(tracker.Project{Key: "PROJ", Name: "Renamed", NextTaskNumber: 3})
	})
	if got := loadTasks(t, s, "PROJ"); len(got) != 2 {
		t.Errorf("saving a project left %d tasks, want 2", len(got))
	}
	if got := loadProjects(t, s); got[0].Name != "Renamed" {
		t.Errorf("name = %q", got[0].Name)
	}
}

func TestSaveTaskKeepsCommentsAndReplacesLinks(t *testing.T) {
	s := seeded(t)
	update(t, s, func(tx tracker.Tx) error {
		a := task("PROJ", 1)
		a.Links = tracker.Links{Parent: "PROJ-2", Blocks: []string{"PROJ-2"}, Related: []string{"PROJ-2"}}
		if err := tx.SaveTask(a); err != nil {
			return err
		}
		_, err := tx.AddComment("PROJ-1", comment("keep me"))
		return err
	})
	update(t, s, func(tx tracker.Tx) error {
		a := task("PROJ", 1) // no links, and no comments in the value
		a.Comments = []tracker.Comment{{ID: 77, Body: "ignored"}}
		return tx.SaveTask(a)
	})
	got := loadTasks(t, s, "PROJ")[0]
	if len(got.Comments) != 1 || got.Comments[0].Body != "keep me" {
		t.Errorf("comments = %+v, want the original one", got.Comments)
	}
	if !reflect.DeepEqual(got.Links, tracker.Links{}) {
		t.Errorf("links = %+v, want none", got.Links)
	}
}

func TestSaveTaskKeepsLinksOthersDeclareToIt(t *testing.T) {
	s := seeded(t)
	update(t, s, func(tx tracker.Tx) error {
		a := task("PROJ", 1)
		a.Links.Blocks = []string{"PROJ-2"}
		return tx.SaveTask(a)
	})
	update(t, s, func(tx tracker.Tx) error {
		b := task("PROJ", 2)
		b.Summary = "edited"
		return tx.SaveTask(b)
	})
	if got := loadTasks(t, s, "PROJ")[0].Links.Blocks; !reflect.DeepEqual(got, []string{"PROJ-2"}) {
		t.Errorf("PROJ-1 blocks = %v, want [PROJ-2]", got)
	}
}

func TestConstraints(t *testing.T) {
	s := seeded(t)
	tests := []struct {
		name string
		fn   func(tracker.Tx) error
	}{
		{"task in unknown project", func(tx tracker.Tx) error { return tx.SaveTask(task("NONE", 1)) }},
		{"duplicate number", func(tx tracker.Tx) error {
			dup := task("PROJ", 2)
			dup.ID = "PROJ-9"
			return tx.SaveTask(dup)
		}},
		{"link to unknown task", func(tx tracker.Tx) error {
			a := task("PROJ", 1)
			a.Links.Related = []string{"PROJ-9"}
			return tx.SaveTask(a)
		}},
		{"parent unknown", func(tx tracker.Tx) error {
			a := task("PROJ", 1)
			a.Links.Parent = "PROJ-9"
			return tx.SaveTask(a)
		}},
		{"duplicate link", func(tx tracker.Tx) error {
			a := task("PROJ", 1)
			a.Links.Blocks = []string{"PROJ-2", "PROJ-2"}
			return tx.SaveTask(a)
		}},
		{"comment on unknown task", func(tx tracker.Tx) error {
			_, err := tx.AddComment("PROJ-9", comment("x"))
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := s.Update(tt.fn); !errors.Is(err, trackertest.ErrConstraint) {
				t.Errorf("error = %v, want ErrConstraint", err)
			}
		})
	}
}

func TestSameTaskCanBeSavedAgain(t *testing.T) {
	// The unique (project, number) check must not trip over the task itself.
	s := seeded(t)
	update(t, s, func(tx tracker.Tx) error { return tx.SaveTask(task("PROJ", 1)) })
}

func TestMissingRows(t *testing.T) {
	s := seeded(t)
	for name, fn := range map[string]func(tracker.Tx) error{
		"DeleteProject": func(tx tracker.Tx) error { return tx.DeleteProject("NONE") },
		"DeleteTask":    func(tx tracker.Tx) error { return tx.DeleteTask("PROJ-9") },
		"UpdateComment": func(tx tracker.Tx) error { return tx.UpdateComment(tracker.Comment{ID: 5, Body: "x"}) },
		"DeleteComment": func(tx tracker.Tx) error { return tx.DeleteComment(5) },
	} {
		if err := s.Update(fn); !errors.Is(err, tracker.ErrNotFound) {
			t.Errorf("%s: error = %v, want ErrNotFound", name, err)
		}
	}
}

func TestDeleteProjectCascades(t *testing.T) {
	s := seeded(t)
	update(t, s, func(tx tracker.Tx) error {
		a := task("PROJ", 1)
		a.Links.Blocks = []string{"PROJ-2"}
		if err := tx.SaveTask(a); err != nil {
			return err
		}
		if _, err := tx.AddComment("PROJ-1", comment("c")); err != nil {
			return err
		}
		if err := tx.SaveProject(tracker.Project{Key: "OTH", Name: "o", NextTaskNumber: 2}); err != nil {
			return err
		}
		return tx.SaveTask(task("OTH", 1))
	})
	update(t, s, func(tx tracker.Tx) error { return tx.DeleteProject("PROJ") })
	if got := loadTasks(t, s, "PROJ"); len(got) != 0 {
		t.Errorf("%d tasks left after deleting their project", len(got))
	}
	if got := loadTasks(t, s, "OTH"); len(got) != 1 {
		t.Errorf("other project has %d tasks, want 1", len(got))
	}
	// Recreating the project must not bring back old tasks or comments.
	update(t, s, func(tx tracker.Tx) error {
		if err := tx.SaveProject(tracker.Project{Key: "PROJ", Name: "again", NextTaskNumber: 2}); err != nil {
			return err
		}
		return tx.SaveTask(task("PROJ", 1))
	})
	if got := loadTasks(t, s, "PROJ"); len(got) != 1 || len(got[0].Comments) != 0 || len(got[0].Links.Blocks) != 0 {
		t.Errorf("recreated project = %+v", got)
	}
}

func TestDeleteTaskCascades(t *testing.T) {
	s := seeded(t)
	update(t, s, func(tx tracker.Tx) error {
		if err := tx.SaveTask(task("PROJ", 3)); err != nil {
			return err
		}
		a := task("PROJ", 1)
		a.Links = tracker.Links{Parent: "PROJ-2", Blocks: []string{"PROJ-2", "PROJ-3"}, Related: []string{"PROJ-2"}}
		if err := tx.SaveTask(a); err != nil {
			return err
		}
		_, err := tx.AddComment("PROJ-2", comment("c"))
		return err
	})
	update(t, s, func(tx tracker.Tx) error { return tx.DeleteTask("PROJ-2") })

	got := loadTasks(t, s, "PROJ")
	if len(got) != 2 {
		t.Fatalf("got %d tasks, want 2", len(got))
	}
	want := tracker.Links{Blocks: []string{"PROJ-3"}}
	if !reflect.DeepEqual(got[0].Links, want) {
		t.Errorf("PROJ-1 links = %+v, want %+v", got[0].Links, want)
	}
	// The comment went with its task: a new task with the same ID starts clean.
	update(t, s, func(tx tracker.Tx) error { return tx.SaveTask(task("PROJ", 2)) })
	if c := loadTasks(t, s, "PROJ")[1].Comments; len(c) != 0 {
		t.Errorf("re-created task has comments %+v", c)
	}
}

func TestCommentCRUD(t *testing.T) {
	s := seeded(t)
	var id int64
	update(t, s, func(tx tracker.Tx) (err error) {
		id, err = tx.AddComment("PROJ-1", comment("hello"))
		return err
	})
	if id < 1 {
		t.Fatalf("id = %d", id)
	}
	later := t0.Add(time.Hour)
	update(t, s, func(tx tracker.Tx) error {
		return tx.UpdateComment(tracker.Comment{ID: id, Body: "edited", UpdatedAt: later, Author: "ignored"})
	})
	got := loadTasks(t, s, "PROJ")[0].Comments[0]
	want := tracker.Comment{ID: id, Author: "ann", CreatedAt: t0, UpdatedAt: later, Body: "edited"}
	if got != want {
		t.Errorf("comment = %+v, want %+v", got, want)
	}
	update(t, s, func(tx tracker.Tx) error { return tx.DeleteComment(id) })
	if c := loadTasks(t, s, "PROJ")[0].Comments; len(c) != 0 {
		t.Errorf("comments = %+v after delete", c)
	}
}

func TestCommentIDsKeepGoingUp(t *testing.T) {
	s := seeded(t)
	add := func(taskID string) (id int64) {
		update(t, s, func(tx tracker.Tx) (err error) {
			id, err = tx.AddComment(taskID, comment("c"))
			return err
		})
		return id
	}
	first := add("PROJ-1")
	second := add("PROJ-2")
	if second <= first {
		t.Fatalf("IDs %d then %d: not increasing, or shared between tasks", first, second)
	}
	update(t, s, func(tx tracker.Tx) error { return tx.DeleteComment(second) })
	if third := add("PROJ-1"); third <= second {
		t.Errorf("ID %d reused or lowered after the newest comment (%d) was deleted", third, second)
	}
}

func TestCommentIDsKeepGoingUpAfterTaskAndProjectDelete(t *testing.T) {
	s := seeded(t)
	var id int64
	update(t, s, func(tx tracker.Tx) (err error) {
		id, err = tx.AddComment("PROJ-2", comment("newest"))
		return err
	})
	update(t, s, func(tx tracker.Tx) error { return tx.DeleteTask("PROJ-2") })
	update(t, s, func(tx tracker.Tx) error { return tx.SaveTask(task("PROJ", 2)) })
	var next int64
	update(t, s, func(tx tracker.Tx) (err error) {
		next, err = tx.AddComment("PROJ-2", comment("after task delete"))
		return err
	})
	if next <= id {
		t.Fatalf("ID %d reused or lowered after its task was deleted (was %d)", next, id)
	}
	update(t, s, func(tx tracker.Tx) error { return tx.DeleteProject("PROJ") })
	update(t, s, func(tx tracker.Tx) error {
		if err := tx.SaveProject(tracker.Project{Key: "PROJ", Name: "again", NextTaskNumber: 2}); err != nil {
			return err
		}
		return tx.SaveTask(task("PROJ", 1))
	})
	var last int64
	update(t, s, func(tx tracker.Tx) (err error) {
		last, err = tx.AddComment("PROJ-1", comment("after project delete"))
		return err
	})
	if last <= next {
		t.Errorf("ID %d reused or lowered after its project was deleted (was %d)", last, next)
	}
}

func TestRolledBackDeleteKeepsCommentsAndCounter(t *testing.T) {
	s := seeded(t)
	var id int64
	update(t, s, func(tx tracker.Tx) (err error) {
		id, err = tx.AddComment("PROJ-1", comment("stay"))
		return err
	})
	_ = s.Update(func(tx tracker.Tx) error {
		if err := tx.DeleteComment(id); err != nil {
			return err
		}
		if _, err := tx.AddComment("PROJ-1", comment("gone")); err != nil {
			return err
		}
		return errors.New("roll back")
	})
	c := loadTasks(t, s, "PROJ")[0].Comments
	if len(c) != 1 || c[0].ID != id {
		t.Fatalf("comments = %+v, want only the original", c)
	}
	var next int64
	update(t, s, func(tx tracker.Tx) (err error) {
		next, err = tx.AddComment("PROJ-1", comment("next"))
		return err
	})
	if next != id+1 {
		t.Errorf("next ID = %d, want %d", next, id+1)
	}
}

func TestRolledBackUpdateDoesNotUseUpACommentID(t *testing.T) {
	s := seeded(t)
	var rolledBack int64
	_ = s.Update(func(tx tracker.Tx) (err error) {
		rolledBack, err = tx.AddComment("PROJ-1", comment("gone"))
		if err != nil {
			return err
		}
		return errors.New("roll back")
	})
	var committed int64
	update(t, s, func(tx tracker.Tx) (err error) {
		committed, err = tx.AddComment("PROJ-1", comment("kept"))
		return err
	})
	if committed != rolledBack {
		t.Errorf("committed ID %d, want %d: the rolled-back Update used an ID up", committed, rolledBack)
	}
}

func TestMutatingInsideFailedUpdateLeavesStoreAlone(t *testing.T) {
	s := seeded(t)
	update(t, s, func(tx tracker.Tx) error {
		a := task("PROJ", 1)
		a.Links.Blocks = []string{"PROJ-2"}
		if err := tx.SaveTask(a); err != nil {
			return err
		}
		_, err := tx.AddComment("PROJ-1", comment("orig"))
		return err
	})
	_ = s.Update(func(tx tracker.Tx) error {
		tasks, _ := tx.LoadTasks("PROJ")
		tasks[0].Links.Blocks[0] = "X-1"
		tasks[0].Comments[0].Body = "mutated"
		_ = tx.DeleteTask("PROJ-2") // also edits PROJ-1's links in the copy
		_ = tx.UpdateComment(tracker.Comment{ID: tasks[0].Comments[0].ID, Body: "edited", UpdatedAt: t0})
		return errors.New("roll back")
	})
	got := loadTasks(t, s, "PROJ")
	if len(got) != 2 || !reflect.DeepEqual(got[0].Links.Blocks, []string{"PROJ-2"}) || got[0].Comments[0].Body != "orig" {
		t.Errorf("store changed by a failed Update: %+v", got)
	}
}

func TestConcurrentUse(t *testing.T) {
	s := seeded(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for range 20 {
				_ = s.Update(func(tx tracker.Tx) error {
					_, err := tx.AddComment("PROJ-1", comment("c"))
					return err
				})
			}
		}()
		go func() {
			defer wg.Done()
			for range 20 {
				_ = s.View(func(tx tracker.Tx) error {
					_, err := tx.LoadTasks("PROJ")
					return err
				})
			}
		}()
	}
	wg.Wait()
	c := loadTasks(t, s, "PROJ")[0].Comments
	if len(c) != 160 {
		t.Fatalf("got %d comments, want 160", len(c))
	}
	for i := 1; i < len(c); i++ {
		if c[i].ID <= c[i-1].ID {
			t.Fatalf("comment IDs not strictly increasing: %d then %d", c[i-1].ID, c[i].ID)
		}
	}
}

func TestFailOn(t *testing.T) {
	s := seeded(t)
	boom := errors.New("injected")
	var calls [][2]string
	s.FailOn(func(op, arg string) error {
		calls = append(calls, [2]string{op, arg})
		if op == "SaveTask" && arg == "PROJ-2" {
			return boom
		}
		return nil
	})

	// The second SaveTask fails, so the first must not be kept either.
	err := s.Update(func(tx tracker.Tx) error {
		for _, n := range []int{1, 2} {
			c := task("PROJ", n)
			c.Summary = "changed"
			if err := tx.SaveTask(c); err != nil {
				return err
			}
		}
		return nil
	})
	if !errors.Is(err, boom) {
		t.Fatalf("error = %v, want the injected one", err)
	}
	s.FailOn(nil)
	for _, tk := range loadTasks(t, s, "PROJ") {
		if tk.Summary == "changed" {
			t.Errorf("%s kept its change after a failed Update", tk.ID)
		}
	}
	want := [][2]string{{"SaveTask", "PROJ-1"}, {"SaveTask", "PROJ-2"}}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("hook calls = %v, want %v", calls, want)
	}
}

func TestFailOnOpAndArg(t *testing.T) {
	s := seeded(t)
	var got [][2]string
	s.FailOn(func(op, arg string) error {
		got = append(got, [2]string{op, arg})
		return nil
	})
	update(t, s, func(tx tracker.Tx) error {
		_, _ = tx.LoadProjects()
		_, _ = tx.LoadTasks("PROJ")
		_ = tx.SaveProject(tracker.Project{Key: "PROJ", Name: "p", NextTaskNumber: 3})
		id, _ := tx.AddComment("PROJ-1", comment("c"))
		_ = tx.UpdateComment(tracker.Comment{ID: id, Body: "d", UpdatedAt: t0})
		_ = tx.DeleteComment(id)
		_ = tx.DeleteTask("PROJ-2")
		return tx.DeleteProject("PROJ")
	})
	want := [][2]string{
		{"LoadProjects", ""}, {"LoadTasks", "PROJ"}, {"SaveProject", "PROJ"},
		{"AddComment", "PROJ-1"}, {"UpdateComment", "1"}, {"DeleteComment", "1"},
		{"DeleteTask", "PROJ-2"}, {"DeleteProject", "PROJ"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("hook calls = %v\nwant %v", got, want)
	}
}

func TestFailOnAppliesToView(t *testing.T) {
	s := seeded(t)
	boom := errors.New("injected")
	s.FailOn(func(op, arg string) error {
		if op == "LoadProjects" {
			return boom
		}
		return nil
	})
	err := s.View(func(tx tracker.Tx) error {
		_, err := tx.LoadProjects()
		return err
	})
	if !errors.Is(err, boom) {
		t.Errorf("error = %v, want the injected one", err)
	}
}

func TestFailedWriteChangesNothing(t *testing.T) {
	s := seeded(t)
	s.FailOn(func(op, arg string) error {
		if op == "DeleteTask" {
			return errors.New("injected")
		}
		return nil
	})
	// Ignore the error on purpose and let the Update commit: the failed method itself must not have changed anything.
	update(t, s, func(tx tracker.Tx) error {
		_ = tx.DeleteTask("PROJ-1")
		return nil
	})
	if got := loadTasks(t, s, "PROJ"); len(got) != 2 {
		t.Errorf("%d tasks, want 2", len(got))
	}
}

func TestClock(t *testing.T) {
	c := trackertest.NewClock(t0)
	if got := c.Now(); !got.Equal(t0) {
		t.Errorf("Now = %v, want %v", got, t0)
	}
	c.Advance(90 * time.Minute)
	if got, want := c.Now(), t0.Add(90*time.Minute); !got.Equal(want) {
		t.Errorf("after Advance: %v, want %v", got, want)
	}
	c.Set(t0)
	if got := c.Now(); !got.Equal(t0) {
		t.Errorf("after Set: %v, want %v", got, t0)
	}
}

func TestStoreSatisfiesTrackerStore(t *testing.T) {
	var _ tracker.Store = trackertest.NewStore()
}

func TestClockSatisfiesTrackerClock(t *testing.T) {
	var _ tracker.Clock = trackertest.NewClock(time.Time{})
}
