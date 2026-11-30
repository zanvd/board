package tracker_test

import (
	"math"
	"testing"
	"time"

	"board/tracker"
)

const (
	todo       = tracker.StatusTodo
	inProgress = tracker.StatusInProgress
	inReview   = tracker.StatusInReview
	done       = tracker.StatusDone
)

func TestCreateTask(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	// A clock in another zone and with a monotonic reading: the service still stores plain UTC.
	e.clock.Set(time.Now().In(time.FixedZone("CET", 3600)))
	now := e.clock.Now().UTC().Round(0)

	got, err := e.svc.CreateTask("PROJ", tracker.NewTask{Summary: "  Write spec  ", Description: "  line 1\nline 2\n", Status: inProgress})
	if err != nil {
		t.Fatal(err)
	}
	want := tracker.Task{
		ID: "PROJ-1", ProjectKey: "PROJ", Number: 1,
		Summary: "Write spec", Description: "  line 1\nline 2\n",
		Status: inProgress, Rank: 0, CreatedAt: now, UpdatedAt: now,
	}
	equal(t, "created", got, want)
	equal(t, "stored", e.detail("PROJ-1").Task, want)
	equal(t, "next number", e.snapshot().projects[0].NextTaskNumber, 2)
}

func TestCreateTaskAppendsToItsColumn(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.tasks("PROJ", 2, todo)
	e.tasks("PROJ", 1, done)
	e.tasks("PROJ", 1, todo)

	equal(t, "columns", e.columns("PROJ"), map[tracker.Status][]string{
		todo: {"PROJ-1", "PROJ-2", "PROJ-4"},
		done: {"PROJ-3"},
	})
}

func TestCreateTaskRejectsInvalidInput(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	before := e.snapshot()

	_, err := e.svc.CreateTask("PROJ", tracker.NewTask{Summary: " \t", Status: todo})
	wantErr(t, err, tracker.ErrInvalid)
	_, err = e.svc.CreateTask("PROJ", tracker.NewTask{Summary: "ok", Status: "doing"})
	wantErr(t, err, tracker.ErrInvalid)
	_, err = e.svc.CreateTask("NOPE", tracker.NewTask{Summary: "ok", Status: todo})
	wantErr(t, err, tracker.ErrNotFound)
	// The counter wasn't used up either.
	equal(t, "store", e.snapshot(), before)
}

func TestNewIDsSkipDeletedOnes(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.tasks("PROJ", 3, todo)
	for _, id := range []string{"PROJ-3", "PROJ-2"} {
		if err := e.svc.DeleteTask(id); err != nil {
			t.Fatal(err)
		}
	}
	equal(t, "new ID", e.task("PROJ", "next", todo).ID, "PROJ-4")
}

// seedRanks stores tasks PROJ-1…PROJ-n in column todo with the given ranks,
// bypassing the service, as a hand edit might leave them.
func (e *env) seedRanks(ranks ...int) {
	e.t.Helper()
	err := e.store.Update(func(tx tracker.Tx) error {
		if err := tx.SaveProject(tracker.Project{Key: "PROJ", Name: "Project", NextTaskNumber: len(ranks) + 1}); err != nil {
			return err
		}
		for i, r := range ranks {
			n := i + 1
			err := tx.SaveTask(tracker.Task{
				ID: tracker.FormatID("PROJ", n), ProjectKey: "PROJ", Number: n,
				Summary: "seeded", Status: todo, Rank: r, CreatedAt: start, UpdatedAt: start,
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
}

func TestBoardOrdersByRankThenNumber(t *testing.T) {
	e := newEnv(t)
	e.seedRanks(5, 2, 2, 0)

	b := e.board("PROJ")
	equal(t, "project", b.Project.Key, "PROJ")
	var statuses []tracker.Status
	for _, c := range b.Columns {
		statuses = append(statuses, c.Status)
	}
	equal(t, "columns", statuses, tracker.Statuses)
	var ids []string
	for _, task := range b.Columns[0].Tasks {
		ids = append(ids, task.ID)
	}
	equal(t, "todo", ids, []string{"PROJ-4", "PROJ-2", "PROJ-3", "PROJ-1"})

	_, err := e.svc.Board("NOPE")
	wantErr(t, err, tracker.ErrNotFound)
}

func TestCreateTaskRenumbersAColumnWithGaps(t *testing.T) {
	e := newEnv(t)
	e.seedRanks(0, 5)
	e.task("PROJ", "new", todo)
	equal(t, "todo", e.columns("PROJ")[todo], []string{"PROJ-1", "PROJ-2", "PROJ-3"})
}

func TestMoveTask(t *testing.T) {
	for _, tc := range []struct {
		name     string
		id       string
		status   tracker.Status
		position int
		want     map[tracker.Status][]string
		saved    []string
	}{
		{
			name: "reorder up", id: "PROJ-3", status: todo, position: 0,
			want:  map[tracker.Status][]string{todo: {"PROJ-3", "PROJ-1", "PROJ-2"}, done: {"PROJ-4", "PROJ-5"}},
			saved: []string{"PROJ-3", "PROJ-1", "PROJ-2"},
		},
		{
			name: "reorder down by one", id: "PROJ-1", status: todo, position: 1,
			want:  map[tracker.Status][]string{todo: {"PROJ-2", "PROJ-1", "PROJ-3"}, done: {"PROJ-4", "PROJ-5"}},
			saved: []string{"PROJ-2", "PROJ-1"},
		},
		{
			name: "same place", id: "PROJ-2", status: todo, position: 1,
			want: map[tracker.Status][]string{todo: {"PROJ-1", "PROJ-2", "PROJ-3"}, done: {"PROJ-4", "PROJ-5"}},
		},
		{
			name: "past the end is clamped", id: "PROJ-1", status: todo, position: 99,
			want:  map[tracker.Status][]string{todo: {"PROJ-2", "PROJ-3", "PROJ-1"}, done: {"PROJ-4", "PROJ-5"}},
			saved: []string{"PROJ-2", "PROJ-3", "PROJ-1"},
		},
		{
			name: "before the start is clamped", id: "PROJ-5", status: done, position: -3,
			want:  map[tracker.Status][]string{todo: {"PROJ-1", "PROJ-2", "PROJ-3"}, done: {"PROJ-5", "PROJ-4"}},
			saved: []string{"PROJ-5", "PROJ-4"},
		},
		{
			name: "into the middle of another column", id: "PROJ-1", status: done, position: 1,
			want:  map[tracker.Status][]string{todo: {"PROJ-2", "PROJ-3"}, done: {"PROJ-4", "PROJ-1", "PROJ-5"}},
			saved: []string{"PROJ-1", "PROJ-2", "PROJ-3", "PROJ-5"},
		},
		{
			name: "to the end of another column", id: "PROJ-3", status: done, position: math.MaxInt,
			want:  map[tracker.Status][]string{todo: {"PROJ-1", "PROJ-2"}, done: {"PROJ-4", "PROJ-5", "PROJ-3"}},
			saved: []string{"PROJ-3"},
		},
		{
			name: "into an empty column", id: "PROJ-4", status: inReview, position: 0,
			want:  map[tracker.Status][]string{todo: {"PROJ-1", "PROJ-2", "PROJ-3"}, inReview: {"PROJ-4"}, done: {"PROJ-5"}},
			saved: []string{"PROJ-4", "PROJ-5"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			e.project("PROJ")
			e.tasks("PROJ", 3, todo)
			e.tasks("PROJ", 2, done)
			writes := e.recordWrites()

			if err := e.svc.MoveTask(tc.id, tc.status, tc.position); err != nil {
				t.Fatal(err)
			}
			var want []string
			for _, id := range tc.saved {
				want = append(want, "SaveTask "+id)
			}
			equal(t, "writes", writes(), want)
			equal(t, "columns", e.columns("PROJ"), tc.want)
		})
	}
}

func TestMoveTaskSetsUpdatedAtOnlyOnStatusChange(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.tasks("PROJ", 2, todo)

	e.clock.Advance(time.Minute)
	if err := e.svc.MoveTask("PROJ-2", todo, 0); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"PROJ-1", "PROJ-2"} {
		equal(t, id+" updated_at after a reorder", e.detail(id).Task.UpdatedAt, start)
	}

	e.clock.Advance(time.Minute)
	if err := e.svc.MoveTask("PROJ-2", done, 0); err != nil {
		t.Fatal(err)
	}
	equal(t, "moved updated_at", e.detail("PROJ-2").Task.UpdatedAt, start.Add(2*time.Minute))
	equal(t, "status", e.detail("PROJ-2").Task.Status, done)
	equal(t, "renumbered neighbour's updated_at", e.detail("PROJ-1").Task.UpdatedAt, start)
}

func TestMoveTaskErrors(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.tasks("PROJ", 1, todo)
	before := e.snapshot()

	wantErr(t, e.svc.MoveTask("PROJ-1", "doing", 0), tracker.ErrInvalid)
	wantErr(t, e.svc.MoveTask("PROJ-9", done, 0), tracker.ErrNotFound)
	wantErr(t, e.svc.MoveTask("proj-1", done, 0), tracker.ErrInvalid)
	equal(t, "store", e.snapshot(), before)
}

func TestUpdateTask(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.tasks("PROJ", 3, todo)
	e.tasks("PROJ", 1, done)
	base := e.detail("PROJ-1").Task

	e.clock.Advance(time.Hour)
	got, err := e.svc.UpdateTask("PROJ-1", tracker.TaskUpdate{
		Summary: " New summary ", Description: "new\n", Status: done, BaseUpdatedAt: base.UpdatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := base
	want.Summary, want.Description, want.Status = "New summary", "new\n", done
	want.Rank, want.UpdatedAt = 1, start.Add(time.Hour)
	equal(t, "updated", got, want)
	equal(t, "stored", e.detail("PROJ-1").Task, want)
	// The status change moved it to the end of Done and renumbered To Do.
	equal(t, "columns", e.columns("PROJ"), map[tracker.Status][]string{
		todo: {"PROJ-2", "PROJ-3"},
		done: {"PROJ-4", "PROJ-1"},
	})
}

func TestUpdateTaskWithoutStatusChangeSavesOnlyTheTask(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.tasks("PROJ", 2, todo)
	base := e.detail("PROJ-1").Task
	writes := e.recordWrites()

	_, err := e.svc.UpdateTask("PROJ-1", tracker.TaskUpdate{Summary: "changed", Status: todo, BaseUpdatedAt: base.UpdatedAt})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "writes", writes(), []string{"SaveTask PROJ-1"})
}

func TestUpdateTaskWithNoChangeWritesNothing(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	base := e.task("PROJ", "same", todo)
	writes := e.recordWrites()
	e.clock.Advance(time.Hour)

	got, err := e.svc.UpdateTask("PROJ-1", tracker.TaskUpdate{Summary: " same ", Status: todo, BaseUpdatedAt: base.UpdatedAt})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "returned", got, base)
	equal(t, "writes", len(writes()), 0)
}

func TestUpdateTaskWithAStaleBaseButNoChangeIsNoConflict(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	base := e.task("PROJ", "original", todo)

	// Another window makes the same edit first.
	e.clock.Advance(time.Second)
	edit := tracker.TaskUpdate{Summary: "same edit", Description: "d", Status: done, BaseUpdatedAt: base.UpdatedAt}
	theirs, err := e.svc.UpdateTask("PROJ-1", edit)
	if err != nil {
		t.Fatal(err)
	}
	writes := e.recordWrites()

	e.clock.Advance(time.Second)
	got, err := e.svc.UpdateTask("PROJ-1", edit)
	if err != nil {
		t.Fatalf("identical edit on a stale base: %v", err)
	}
	// The caller gets the stored version, with its newer UpdatedAt as the next base.
	equal(t, "returned", got, theirs)
	equal(t, "writes", len(writes()), 0)
}

func TestUpdateTaskConflict(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.task("PROJ", "original", todo)
	mine := e.detail("PROJ-1").Task

	// Another window saves first.
	e.clock.Advance(time.Second)
	theirs, err := e.svc.UpdateTask("PROJ-1", tracker.TaskUpdate{Summary: "theirs", Status: todo, BaseUpdatedAt: mine.UpdatedAt})
	if err != nil {
		t.Fatal(err)
	}
	before := e.snapshot()

	e.clock.Advance(time.Second)
	_, err = e.svc.UpdateTask("PROJ-1", tracker.TaskUpdate{Summary: "mine", Status: done, BaseUpdatedAt: mine.UpdatedAt})
	wantErr(t, err, tracker.ErrConflict)
	equal(t, "store", e.snapshot(), before)

	// Overwrite: save again on top of the newer version.
	got, err := e.svc.UpdateTask("PROJ-1", tracker.TaskUpdate{Summary: "mine", Status: done, BaseUpdatedAt: theirs.UpdatedAt})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "summary", got.Summary, "mine")
}

func TestUpdateTaskErrors(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	base := e.task("PROJ", "task", todo)
	before := e.snapshot()

	_, err := e.svc.UpdateTask("PROJ-1", tracker.TaskUpdate{Summary: "  ", Status: todo, BaseUpdatedAt: base.UpdatedAt})
	wantErr(t, err, tracker.ErrInvalid)
	_, err = e.svc.UpdateTask("PROJ-1", tracker.TaskUpdate{Summary: "ok", Status: "", BaseUpdatedAt: base.UpdatedAt})
	wantErr(t, err, tracker.ErrInvalid)
	_, err = e.svc.UpdateTask("PROJ-2", tracker.TaskUpdate{Summary: "ok", Status: todo, BaseUpdatedAt: base.UpdatedAt})
	wantErr(t, err, tracker.ErrNotFound)
	equal(t, "store", e.snapshot(), before)
}

func TestDeleteTaskRenumbersItsColumn(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.tasks("PROJ", 3, todo)
	e.tasks("PROJ", 1, done)
	writes := e.recordWrites()

	if err := e.svc.DeleteTask("PROJ-2"); err != nil {
		t.Fatal(err)
	}
	equal(t, "writes", writes(), []string{"SaveTask PROJ-3", "DeleteTask PROJ-2"})
	equal(t, "columns", e.columns("PROJ"), map[tracker.Status][]string{
		todo: {"PROJ-1", "PROJ-3"},
		done: {"PROJ-4"},
	})
	_, err := e.svc.Task("PROJ-2")
	wantErr(t, err, tracker.ErrNotFound)
	wantErr(t, e.svc.DeleteTask("PROJ-2"), tracker.ErrNotFound)
}

func TestDeleteTaskRemovesReferencesToIt(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.tasks("PROJ", 5, todo)
	for _, l := range []struct {
		id    string
		kind  tracker.LinkKind
		other string
	}{
		{"PROJ-2", tracker.LinkParent, "PROJ-1"}, // PROJ-2 is a child of PROJ-1
		{"PROJ-3", tracker.LinkBlocks, "PROJ-1"},
		{"PROJ-4", tracker.LinkRelated, "PROJ-1"},
		{"PROJ-1", tracker.LinkBlocks, "PROJ-5"},
		{"PROJ-4", tracker.LinkBlocks, "PROJ-5"}, // not about PROJ-1, kept
	} {
		if err := e.svc.AddLink(l.id, l.kind, l.other); err != nil {
			t.Fatal(err)
		}
	}
	e.clock.Advance(time.Hour)

	// The memory store drops links to a deleted task by itself, like ON
	// DELETE CASCADE, so check what the service saves before it deletes.
	saved := map[string]tracker.Links{}
	svc := e.serviceOn(func(tx tracker.Tx) tracker.Tx { return savingTx{tx, saved} })
	if err := svc.DeleteTask("PROJ-1"); err != nil {
		t.Fatal(err)
	}
	equal(t, "saved links", saved, map[string]tracker.Links{
		"PROJ-2": {},
		"PROJ-3": {},
		"PROJ-4": {Blocks: []string{"PROJ-5"}},
		"PROJ-5": {}, // only renumbered
	})

	for _, id := range []string{"PROJ-2", "PROJ-3"} {
		equal(t, id+" links", e.detail(id).Links, []tracker.LinkedTask(nil))
	}
	equal(t, "PROJ-4 links", e.detail("PROJ-4").Links, []tracker.LinkedTask{
		{Kind: tracker.LinkBlocks, ID: "PROJ-5", Summary: "a task", Status: todo},
	})
	equal(t, "PROJ-5 links", e.detail("PROJ-5").Links, []tracker.LinkedTask{
		{Kind: tracker.LinkBlockedBy, ID: "PROJ-4", Summary: "a task", Status: todo},
	})
	for _, id := range []string{"PROJ-2", "PROJ-3", "PROJ-4", "PROJ-5"} {
		equal(t, id+" updated_at", e.detail(id).Task.UpdatedAt, start)
	}
}

// savingTx records the links of every task saved through it, with empty
// lists as nil.
type savingTx struct {
	tracker.Tx
	saved map[string]tracker.Links
}

func (s savingTx) SaveTask(t tracker.Task) error {
	l := t.Links
	if len(l.Blocks) == 0 {
		l.Blocks = nil
	}
	if len(l.Related) == 0 {
		l.Related = nil
	}
	s.saved[t.ID] = l
	return s.Tx.SaveTask(t)
}
