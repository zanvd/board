package tracker_test

import (
	"errors"
	"math"
	"strings"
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
	equal(t, "created", got, tracker.TaskDetail{Task: want})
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

func TestPatchTaskChangesOnlyTheFieldsGiven(t *testing.T) {
	for _, tc := range []struct {
		name  string
		patch tracker.TaskPatch
		want  func(*tracker.Task)
	}{
		{"summary", tracker.TaskPatch{Summary: new(" new ")}, func(t *tracker.Task) { t.Summary = "new" }},
		{"description", tracker.TaskPatch{Description: new("  new\n")}, func(t *tracker.Task) { t.Description = "  new\n" }},
		{"empty description", tracker.TaskPatch{Description: new("")}, func(t *tracker.Task) { t.Description = "" }},
		{"status", tracker.TaskPatch{Status: new(done)}, func(t *tracker.Task) { t.Status, t.Rank = done, 1 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			e.project("PROJ")
			if _, err := e.svc.CreateTask("PROJ", tracker.NewTask{Summary: "old", Description: "old text", Status: todo}); err != nil {
				t.Fatal(err)
			}
			e.task("PROJ", "other", done)
			want := e.detail("PROJ-1").Task
			e.clock.Advance(time.Hour)

			tc.patch.BaseUpdatedAt = want.UpdatedAt
			got, err := e.svc.PatchTask("PROJ-1", tc.patch)
			if err != nil {
				t.Fatal(err)
			}
			tc.want(&want)
			want.UpdatedAt = start.Add(time.Hour)
			equal(t, "returned", got, tracker.TaskDetail{Task: want})
			equal(t, "stored", e.detail("PROJ-1"), got)
		})
	}
}

func TestPatchTaskStatusChangeMovesToTheEndOfTheColumn(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.tasks("PROJ", 3, todo)
	e.tasks("PROJ", 2, done)

	_, err := e.svc.PatchTask("PROJ-1", tracker.TaskPatch{Status: new(done), BaseUpdatedAt: start})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "columns", e.columns("PROJ"), map[tracker.Status][]string{
		todo: {"PROJ-2", "PROJ-3"},
		done: {"PROJ-4", "PROJ-5", "PROJ-1"},
	})
}

func TestPatchTaskWithNoDifferenceWritesNothing(t *testing.T) {
	for _, tc := range []struct {
		name  string
		patch tracker.TaskPatch
	}{
		{"no fields", tracker.TaskPatch{}},
		{"the stored values", tracker.TaskPatch{Summary: new(" a task "), Description: new(""), Status: new(todo)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := linkEnv(t, 2)
			e.link("PROJ-1", blocks, "PROJ-2")
			want := e.detail("PROJ-1")
			writes := e.recordWrites()
			e.clock.Advance(time.Hour)

			tc.patch.BaseUpdatedAt = start.Add(-time.Hour) // stale, but there is nothing to overwrite
			got, err := e.svc.PatchTask("PROJ-1", tc.patch)
			if err != nil {
				t.Fatal(err)
			}
			equal(t, "returned", got, want)
			equal(t, "writes", len(writes()), 0)
		})
	}
}

func TestPatchTaskReturnsResolvedLinks(t *testing.T) {
	e := linkEnv(t, 3)
	e.link("PROJ-2", parent, "PROJ-1")
	e.link("PROJ-3", blocks, "PROJ-2")
	if _, err := e.svc.AddComment("PROJ-2", "ann", "note"); err != nil {
		t.Fatal(err)
	}

	got, err := e.svc.PatchTask("PROJ-2", tracker.TaskPatch{Status: new(done), BaseUpdatedAt: start})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "links", got.Links, []tracker.LinkedTask{
		{Kind: parent, ID: "PROJ-1", Summary: "a task", Status: todo},
		{Kind: blockedBy, ID: "PROJ-3", Summary: "a task", Status: todo},
	})
	equal(t, "comments", len(got.Task.Comments), 1)
}

func TestPatchTaskConflictCarriesTheCurrentTask(t *testing.T) {
	e := linkEnv(t, 2)
	e.link("PROJ-1", blocks, "PROJ-2")
	e.clock.Advance(time.Second)
	if _, err := e.svc.PatchTask("PROJ-1", tracker.TaskPatch{Summary: new("theirs"), BaseUpdatedAt: start}); err != nil {
		t.Fatal(err)
	}
	current := e.detail("PROJ-1")
	before := e.snapshot()

	e.clock.Advance(time.Second)
	mine := tracker.TaskPatch{Summary: new("mine"), BaseUpdatedAt: start}
	_, err := e.svc.PatchTask("PROJ-1", mine)
	wantErr(t, err, tracker.ErrConflict)
	var conflict *tracker.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("error %v is not a *ConflictError", err)
	}
	equal(t, "current", conflict.Current, current)
	equal(t, "message", err.Error(), `update task: task "PROJ-1": changed by someone else`)
	equal(t, "store", e.snapshot(), before)

	// Overwrite: the same edit on top of the version it collided with.
	mine.BaseUpdatedAt = conflict.Current.Task.UpdatedAt
	got, err := e.svc.PatchTask("PROJ-1", mine)
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "summary", got.Task.Summary, "mine")
}

func TestPatchTaskErrors(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.task("PROJ", "task", todo)
	before := e.snapshot()

	for _, tc := range []struct {
		name  string
		id    string
		patch tracker.TaskPatch
		want  error
	}{
		{"empty summary", "PROJ-1", tracker.TaskPatch{Summary: new("  ")}, tracker.ErrInvalid},
		{"bad status", "PROJ-1", tracker.TaskPatch{Status: new(tracker.Status("doing"))}, tracker.ErrInvalid},
		{"empty status", "PROJ-1", tracker.TaskPatch{Status: new(tracker.Status(""))}, tracker.ErrInvalid},
		{"unknown task", "PROJ-9", tracker.TaskPatch{Summary: new("ok")}, tracker.ErrNotFound},
		{"no base", "PROJ-1", tracker.TaskPatch{Summary: new("ok")}, tracker.ErrConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := e.svc.PatchTask(tc.id, tc.patch)
			wantErr(t, err, tc.want)
		})
	}
	equal(t, "store", e.snapshot(), before)
}

func TestCreateTaskWithLinks(t *testing.T) {
	e := linkEnv(t, 6)
	e.link("PROJ-2", parent, "PROJ-6") // replaced by the child link below
	e.clock.Advance(time.Hour)

	got, err := e.svc.CreateTask("PROJ", tracker.NewTask{Summary: "new", Status: todo, Links: []tracker.NewLink{
		{Kind: related, TaskID: "PROJ-5"},
		{Kind: blockedBy, TaskID: "PROJ-4"},
		{Kind: blocks, TaskID: "PROJ-3"},
		{Kind: child, TaskID: "PROJ-2"},
		{Kind: parent, TaskID: "PROJ-1"},
		// Repeats are not errors.
		{Kind: parent, TaskID: "PROJ-1"},
		{Kind: blocks, TaskID: "PROJ-3"},
		{Kind: related, TaskID: "PROJ-5"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "returned", got, e.detail("PROJ-7"))
	equal(t, "links", e.resolved("PROJ-7"), []linked{
		{parent, "PROJ-1"}, {child, "PROJ-2"}, {blocks, "PROJ-3"}, {blockedBy, "PROJ-4"}, {related, "PROJ-5"},
	})
	equal(t, "comments", len(got.Task.Comments), 0)
	equal(t, "old parent", e.resolved("PROJ-6"), []linked(nil))
	for _, id := range []string{"PROJ-2", "PROJ-4"} {
		equal(t, id+" updated_at", e.detail(id).Task.UpdatedAt, start)
	}
}

func TestCreateTaskWithABadLinkCreatesNothing(t *testing.T) {
	// PROJ-2 is the parent of PROJ-1. The new task would be PROJ-4.
	for _, tc := range []struct {
		name  string
		links []tracker.NewLink
		want  error
		entry string
	}{
		{"two different parents", []tracker.NewLink{{Kind: parent, TaskID: "PROJ-1"}, {Kind: parent, TaskID: "PROJ-3"}}, tracker.ErrInvalid, "links[1]: "},
		{"cycle, parent first", []tracker.NewLink{{Kind: parent, TaskID: "PROJ-1"}, {Kind: child, TaskID: "PROJ-2"}}, tracker.ErrCycle, "links[1]: "},
		{"cycle, child first", []tracker.NewLink{{Kind: child, TaskID: "PROJ-2"}, {Kind: parent, TaskID: "PROJ-1"}}, tracker.ErrCycle, "links[1]: "},
		{"self link", []tracker.NewLink{{Kind: related, TaskID: "PROJ-4"}}, tracker.ErrInvalid, "links[0]: "},
		{"another project's task", []tracker.NewLink{{Kind: blocks, TaskID: "OTHER-1"}}, tracker.ErrInvalid, "links[0]: "},
		{"unknown task after good ones", []tracker.NewLink{
			{Kind: child, TaskID: "PROJ-3"}, {Kind: blockedBy, TaskID: "PROJ-1"}, {Kind: blocks, TaskID: "PROJ-9"},
		}, tracker.ErrInvalid, "links[2]: "},
		{"malformed ID", []tracker.NewLink{{Kind: blocks, TaskID: "proj-1"}}, tracker.ErrInvalid, "links[0]: "},
		{"unknown kind", []tracker.NewLink{{Kind: "duplicates", TaskID: "PROJ-1"}}, tracker.ErrInvalid, "links[0]: "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := linkEnv(t, 3)
			e.project("OTHER")
			e.tasks("OTHER", 1, todo)
			e.link("PROJ-1", parent, "PROJ-2")
			before := e.snapshot() // includes the next task number

			_, err := e.svc.CreateTask("PROJ", tracker.NewTask{Summary: "new", Status: todo, Links: tc.links})
			wantErr(t, err, tc.want)
			if errors.Is(err, tracker.ErrNotFound) {
				t.Errorf("error %v matches ErrNotFound, which must only mean the project", err)
			}
			if !strings.Contains(err.Error(), tc.entry) {
				t.Errorf("error %v doesn't name the entry %q", err, tc.entry)
			}
			equal(t, "store", e.snapshot(), before)
		})
	}
}

// With gaps in the stored ranks, creating a task also saves its neighbours. One that links to the new task must not
// be saved before it exists.
func TestCreateTaskWithLinksFromRenumberedTasks(t *testing.T) {
	e := newEnv(t)
	e.seedRanks(3, 5)
	_, err := e.svc.CreateTask("PROJ", tracker.NewTask{Summary: "new", Status: todo, Links: []tracker.NewLink{
		{Kind: child, TaskID: "PROJ-1"}, {Kind: blockedBy, TaskID: "PROJ-2"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "links", e.resolved("PROJ-3"), []linked{{child, "PROJ-1"}, {blockedBy, "PROJ-2"}})
	equal(t, "todo", e.columns("PROJ")[todo], []string{"PROJ-1", "PROJ-2", "PROJ-3"})
}
