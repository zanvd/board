package tracker_test

import (
	"slices"
	"testing"
	"time"

	"board/tracker"
)

func TestComments(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.task("PROJ", "task", todo)

	e.clock.Advance(time.Minute)
	first, err := e.svc.AddComment("PROJ-1", "ann", "first  \n\n")
	if err != nil {
		t.Fatal(err)
	}
	at := start.Add(time.Minute)
	equal(t, "added", first, tracker.Comment{ID: 1, Author: "ann", CreatedAt: at, UpdatedAt: at, Body: "first"})
	if first.Edited() {
		t.Error("a new comment counts as edited")
	}
	second, err := e.svc.AddComment("PROJ-1", "bob", "  second\nline")
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "second ID", second.ID, int64(2))
	// Only trailing whitespace is trimmed: leading indentation can matter.
	equal(t, "second body", second.Body, "  second\nline")

	e.clock.Advance(time.Minute)
	if err := e.svc.EditComment("PROJ-1", first.ID, "first, edited\n"); err != nil {
		t.Fatal(err)
	}
	got := e.detail("PROJ-1").Task.Comments
	edited := tracker.Comment{ID: 1, Author: "ann", CreatedAt: at, UpdatedAt: at.Add(time.Minute), Body: "first, edited"}
	equal(t, "comments", got, []tracker.Comment{edited, second})
	if !got[0].Edited() {
		t.Error("an edited comment doesn't count as edited")
	}

	if err := e.svc.DeleteComment("PROJ-1", first.ID); err != nil {
		t.Fatal(err)
	}
	equal(t, "after delete", e.detail("PROJ-1").Task.Comments, []tracker.Comment{second})
	// Comments never change the task's updated_at.
	equal(t, "task updated_at", e.detail("PROJ-1").Task.UpdatedAt, start)
}

func TestEditCommentWithTheSameBodyWritesNothing(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.task("PROJ", "task", todo)
	c, err := e.svc.AddComment("PROJ-1", "ann", "body")
	if err != nil {
		t.Fatal(err)
	}
	writes := e.recordWrites()
	e.clock.Advance(time.Minute)

	if err := e.svc.EditComment("PROJ-1", c.ID, "body \n"); err != nil {
		t.Fatal(err)
	}
	equal(t, "writes", len(writes()), 0)
	got := e.detail("PROJ-1").Task.Comments[0]
	equal(t, "comment", got, c)
	if got.Edited() {
		t.Error("an unchanged comment counts as edited")
	}
}

func TestAddCommentReturnsTheIDTheStoreAssigned(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.task("PROJ", "task", todo)
	for _, body := range []string{"one", "two"} {
		if _, err := e.svc.AddComment("PROJ-1", "ann", body); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svc.DeleteComment("PROJ-1", 2); err != nil {
		t.Fatal(err)
	}
	c, err := e.svc.AddComment("PROJ-1", "ann", "three")
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "ID", c.ID, int64(3))
	equal(t, "stored ID", e.detail("PROJ-1").Task.Comments[1].ID, int64(3))
}

func TestCommentErrors(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.tasks("PROJ", 2, todo)
	c, err := e.svc.AddComment("PROJ-1", "ann", "on PROJ-1")
	if err != nil {
		t.Fatal(err)
	}
	before := e.snapshot()

	_, err = e.svc.AddComment("PROJ-1", "ann", " \n\t")
	wantErr(t, err, tracker.ErrInvalid)
	_, err = e.svc.AddComment("PROJ-9", "ann", "body")
	wantErr(t, err, tracker.ErrNotFound)
	wantErr(t, e.svc.EditComment("PROJ-1", c.ID, "  "), tracker.ErrInvalid)
	// The comment exists, but not on PROJ-2: a stale window must not change it.
	wantErr(t, e.svc.EditComment("PROJ-2", c.ID, "hijacked"), tracker.ErrNotFound)
	wantErr(t, e.svc.DeleteComment("PROJ-2", c.ID), tracker.ErrNotFound)
	wantErr(t, e.svc.EditComment("PROJ-1", 99, "body"), tracker.ErrNotFound)
	wantErr(t, e.svc.DeleteComment("PROJ-1", 99), tracker.ErrNotFound)
	equal(t, "store", e.snapshot(), before)

	// A failed add doesn't use up an ID.
	c2, err := e.svc.AddComment("PROJ-2", "ann", "next")
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "next ID", c2.ID, int64(2))
}

type reversedComments struct{ tracker.Tx }

func (r reversedComments) LoadTasks(key string) ([]tracker.Task, error) {
	tasks, err := r.Tx.LoadTasks(key)
	for i := range tasks {
		slices.Reverse(tasks[i].Comments)
	}
	return tasks, err
}

func TestTaskSortsCommentsByID(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.task("PROJ", "task", todo)
	for _, body := range []string{"a", "b", "c"} {
		if _, err := e.svc.AddComment("PROJ-1", "ann", body); err != nil {
			t.Fatal(err)
		}
	}
	d, err := e.serviceOn(func(tx tracker.Tx) tracker.Tx { return reversedComments{tx} }).Task("PROJ-1")
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for _, c := range d.Task.Comments {
		ids = append(ids, c.ID)
	}
	equal(t, "IDs", ids, []int64{1, 2, 3})
}

func TestAddCommentChecksTheAuthor(t *testing.T) {
	e := newEnv(t)
	e.project("PROJ")
	e.task("PROJ", "task", todo)

	c, err := e.svc.AddComment("PROJ-1", " \tann smith \n", "body")
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "author", c.Author, "ann smith")
	equal(t, "stored author", e.detail("PROJ-1").Task.Comments[0].Author, "ann smith")
	before := e.snapshot()

	for _, author := range []string{"", " \t\n", "ann\nbob", "ann\rbob"} {
		_, err := e.svc.AddComment("PROJ-1", author, "body")
		wantErr(t, err, tracker.ErrInvalid)
	}
	equal(t, "store", e.snapshot(), before)
}
