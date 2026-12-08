package tracker_test

import (
	"testing"
	"time"

	"board/tracker"
)

const (
	parent    = tracker.LinkParent
	child     = tracker.LinkChild
	blocks    = tracker.LinkBlocks
	blockedBy = tracker.LinkBlockedBy
	related   = tracker.LinkRelated
)

func (e *env) link(id string, kind tracker.LinkKind, other string) {
	e.t.Helper()
	if err := e.svc.AddLink(id, kind, other); err != nil {
		e.t.Fatalf("%s %s %s: %v", id, kind, other, err)
	}
}

// declared returns the links a task stores itself.
func (e *env) declared(id string) tracker.Links {
	e.t.Helper()
	return e.detail(id).Task.Links
}

// linked is the short form of a resolved link, for comparing.
type linked struct {
	kind tracker.LinkKind
	id   string
}

func (e *env) resolved(id string) []linked {
	e.t.Helper()
	var out []linked
	for _, l := range e.detail(id).Links {
		out = append(out, linked{l.Kind, l.ID})
	}
	return out
}

// linkEnv has project PROJ with tasks PROJ-1…PROJ-n in To Do.
func linkEnv(t *testing.T, n int) *env {
	e := newEnv(t)
	e.project("PROJ")
	e.tasks("PROJ", n, todo)
	return e
}

func TestInverseLinksResolve(t *testing.T) {
	e := linkEnv(t, 6)
	e.link("PROJ-3", parent, "PROJ-1")
	e.link("PROJ-2", parent, "PROJ-1")
	e.link("PROJ-1", blocks, "PROJ-5")
	e.link("PROJ-1", blocks, "PROJ-4")
	e.link("PROJ-6", blocks, "PROJ-1")
	e.link("PROJ-1", related, "PROJ-6")
	e.link("PROJ-4", related, "PROJ-1")

	equal(t, "PROJ-1", e.resolved("PROJ-1"), []linked{
		{child, "PROJ-2"}, {child, "PROJ-3"},
		{blocks, "PROJ-4"}, {blocks, "PROJ-5"},
		{blockedBy, "PROJ-6"},
		{related, "PROJ-4"}, {related, "PROJ-6"},
	})
	equal(t, "PROJ-2", e.resolved("PROJ-2"), []linked{{parent, "PROJ-1"}})
	equal(t, "PROJ-4", e.resolved("PROJ-4"), []linked{{blockedBy, "PROJ-1"}, {related, "PROJ-1"}})
	equal(t, "PROJ-6", e.resolved("PROJ-6"), []linked{{blocks, "PROJ-1"}, {related, "PROJ-1"}})

	// The resolved link carries the other task's summary and status.
	if err := e.svc.MoveTask("PROJ-1", done, 0); err != nil {
		t.Fatal(err)
	}
	equal(t, "PROJ-2's parent", e.detail("PROJ-2").Links[0], tracker.LinkedTask{
		Kind: parent, ID: "PROJ-1", Summary: "a task", Status: done,
	})
}

func TestAddLinkByInverseKind(t *testing.T) {
	e := linkEnv(t, 3)

	e.link("PROJ-1", blockedBy, "PROJ-2")
	equal(t, "PROJ-2 declares", e.declared("PROJ-2"), tracker.Links{Blocks: []string{"PROJ-1"}})
	equal(t, "PROJ-1 declares", e.declared("PROJ-1"), tracker.Links{})

	e.link("PROJ-1", child, "PROJ-3")
	equal(t, "PROJ-3 parent", e.declared("PROJ-3").Parent, "PROJ-1")

	e.link("PROJ-2", child, "PROJ-3")
	equal(t, "PROJ-3 parent", e.declared("PROJ-3").Parent, "PROJ-2")
	equal(t, "PROJ-1", e.resolved("PROJ-1"), []linked{{blockedBy, "PROJ-2"}})
}

func TestParentLinkReplacesTheOldParent(t *testing.T) {
	e := linkEnv(t, 3)
	e.link("PROJ-1", parent, "PROJ-2")
	e.link("PROJ-1", parent, "PROJ-3")
	equal(t, "PROJ-1", e.resolved("PROJ-1"), []linked{{parent, "PROJ-3"}})
	equal(t, "PROJ-2", e.resolved("PROJ-2"), []linked(nil))
}

func TestDuplicateLinksAreIgnored(t *testing.T) {
	e := linkEnv(t, 2)
	e.link("PROJ-1", parent, "PROJ-2")
	e.link("PROJ-1", blocks, "PROJ-2")
	e.link("PROJ-1", related, "PROJ-2")
	writes := e.recordWrites()

	e.link("PROJ-1", parent, "PROJ-2")
	e.link("PROJ-2", child, "PROJ-1")
	e.link("PROJ-1", blocks, "PROJ-2")
	e.link("PROJ-2", blockedBy, "PROJ-1")
	e.link("PROJ-1", related, "PROJ-2")
	e.link("PROJ-2", related, "PROJ-1") // either direction is the same link
	equal(t, "writes", len(writes()), 0)
	equal(t, "PROJ-1 declares", e.declared("PROJ-1"), tracker.Links{
		Parent: "PROJ-2", Blocks: []string{"PROJ-2"}, Related: []string{"PROJ-2"},
	})
	equal(t, "PROJ-2 declares", e.declared("PROJ-2"), tracker.Links{})
}

func TestBlockingCyclesAreAllowed(t *testing.T) {
	e := linkEnv(t, 2)
	e.link("PROJ-1", blocks, "PROJ-2")
	e.link("PROJ-2", blocks, "PROJ-1")
	equal(t, "PROJ-1", e.resolved("PROJ-1"), []linked{{blocks, "PROJ-2"}, {blockedBy, "PROJ-2"}})
}

func TestAddLinkRejects(t *testing.T) {
	e := linkEnv(t, 4)
	e.project("OTHER")
	e.tasks("OTHER", 1, todo)
	e.link("PROJ-1", parent, "PROJ-2")
	e.link("PROJ-2", parent, "PROJ-3")
	before := e.snapshot()

	for _, tc := range []struct {
		name  string
		id    string
		kind  tracker.LinkKind
		other string
		want  error
	}{
		{"link to itself", "PROJ-1", related, "PROJ-1", tracker.ErrInvalid},
		{"link to another project", "PROJ-1", blocks, "OTHER-1", tracker.ErrInvalid},
		{"link to another project's unknown task", "PROJ-1", blocks, "OTHER-9", tracker.ErrInvalid},
		{"unknown target", "PROJ-1", blocks, "PROJ-9", tracker.ErrNotFound},
		{"unknown task", "PROJ-9", blocks, "PROJ-1", tracker.ErrNotFound},
		{"malformed target", "PROJ-1", blocks, "proj-2", tracker.ErrInvalid},
		{"unknown kind", "PROJ-1", "duplicates", "PROJ-2", tracker.ErrInvalid},
		{"parent cycle of two", "PROJ-2", parent, "PROJ-1", tracker.ErrCycle},
		{"parent cycle of three", "PROJ-3", parent, "PROJ-1", tracker.ErrCycle},
		{"parent cycle by child kind", "PROJ-1", child, "PROJ-3", tracker.ErrCycle},
		{"parent of itself by child kind", "PROJ-4", child, "PROJ-4", tracker.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wantErr(t, e.svc.AddLink(tc.id, tc.kind, tc.other), tc.want)
		})
	}
	equal(t, "store", e.snapshot(), before)
}

func TestRemoveLink(t *testing.T) {
	for _, tc := range []struct {
		name        string
		add, remove [3]string
	}{
		{"parent", [3]string{"PROJ-1", "parent", "PROJ-2"}, [3]string{"PROJ-1", "parent", "PROJ-2"}},
		{"parent by child kind", [3]string{"PROJ-1", "parent", "PROJ-2"}, [3]string{"PROJ-2", "child", "PROJ-1"}},
		{"blocks", [3]string{"PROJ-1", "blocks", "PROJ-2"}, [3]string{"PROJ-1", "blocks", "PROJ-2"}},
		{"blocks by blocked_by kind", [3]string{"PROJ-1", "blocks", "PROJ-2"}, [3]string{"PROJ-2", "blocked_by", "PROJ-1"}},
		{"related from the declaring side", [3]string{"PROJ-1", "related", "PROJ-2"}, [3]string{"PROJ-1", "related", "PROJ-2"}},
		{"related from the other side", [3]string{"PROJ-1", "related", "PROJ-2"}, [3]string{"PROJ-2", "related", "PROJ-1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := linkEnv(t, 2)
			e.link("PROJ-1", blocks, "PROJ-2") // stays, unless it is the one removed
			e.link(tc.add[0], tracker.LinkKind(tc.add[1]), tc.add[2])

			if err := e.svc.RemoveLink(tc.remove[0], tracker.LinkKind(tc.remove[1]), tc.remove[2]); err != nil {
				t.Fatal(err)
			}
			want := []linked{{blocks, "PROJ-2"}}
			if tc.add[1] == "blocks" {
				want = nil
			}
			equal(t, "PROJ-1", e.resolved("PROJ-1"), want)
			wantErr(t, e.svc.RemoveLink(tc.remove[0], tracker.LinkKind(tc.remove[1]), tc.remove[2]), tracker.ErrNotFound)
		})
	}
}

func TestRemoveLinkErrors(t *testing.T) {
	e := linkEnv(t, 3)
	e.link("PROJ-1", parent, "PROJ-2")
	e.link("PROJ-1", blocks, "PROJ-2")
	before := e.snapshot()

	// The links exist, but not in the direction asked for.
	wantErr(t, e.svc.RemoveLink("PROJ-2", parent, "PROJ-1"), tracker.ErrNotFound)
	wantErr(t, e.svc.RemoveLink("PROJ-2", blocks, "PROJ-1"), tracker.ErrNotFound)
	wantErr(t, e.svc.RemoveLink("PROJ-1", parent, "PROJ-3"), tracker.ErrNotFound)
	wantErr(t, e.svc.RemoveLink("PROJ-1", related, "PROJ-2"), tracker.ErrNotFound)
	wantErr(t, e.svc.RemoveLink("PROJ-1", "duplicates", "PROJ-2"), tracker.ErrInvalid)
	wantErr(t, e.svc.RemoveLink("PROJ-1", blocks, "PROJ-9"), tracker.ErrNotFound)
	equal(t, "store", e.snapshot(), before)
}

func TestRemoveRelatedDeclaredOnBothSides(t *testing.T) {
	e := linkEnv(t, 2)
	// Only a hand edit can store it twice.
	err := e.store.Update(func(tx tracker.Tx) error {
		tasks, err := tx.LoadTasks("PROJ")
		if err != nil {
			return err
		}
		tasks[0].Links.Related = []string{"PROJ-2"}
		tasks[1].Links.Related = []string{"PROJ-1"}
		if err := tx.SaveTask(tasks[0]); err != nil {
			return err
		}
		return tx.SaveTask(tasks[1])
	})
	if err != nil {
		t.Fatal(err)
	}
	equal(t, "PROJ-1 before", e.resolved("PROJ-1"), []linked{{related, "PROJ-2"}})

	if err := e.svc.RemoveLink("PROJ-1", related, "PROJ-2"); err != nil {
		t.Fatal(err)
	}
	equal(t, "PROJ-1 declares", e.declared("PROJ-1"), tracker.Links{})
	equal(t, "PROJ-2 declares", e.declared("PROJ-2"), tracker.Links{})
}

func TestLinksDoNotChangeUpdatedAt(t *testing.T) {
	e := linkEnv(t, 2)
	e.clock.Advance(time.Hour)
	e.link("PROJ-1", parent, "PROJ-2")
	e.link("PROJ-1", blockedBy, "PROJ-2")
	if err := e.svc.RemoveLink("PROJ-1", parent, "PROJ-2"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"PROJ-1", "PROJ-2"} {
		equal(t, id+" updated_at", e.detail(id).Task.UpdatedAt, start)
	}
}

func TestTaskReportsALinkItCannotResolve(t *testing.T) {
	e := linkEnv(t, 1)
	e.project("OTHER")
	e.tasks("OTHER", 1, todo)
	// Bypass the service: a link to another project can only come from a hand edit.
	err := e.store.Update(func(tx tracker.Tx) error {
		tasks, err := tx.LoadTasks("PROJ")
		if err != nil {
			return err
		}
		tasks[0].Links.Blocks = []string{"OTHER-1"}
		return tx.SaveTask(tasks[0])
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Task("PROJ-1")
	wantErr(t, err, tracker.ErrInvalid)
	wantErr(t, err, tracker.ErrCorrupt)
}

func TestAddParentReportsACycleMadeByHand(t *testing.T) {
	e := linkEnv(t, 3)
	// Bypass the service: only a hand edit can make PROJ-1 and PROJ-2 each other's parent.
	err := e.store.Update(func(tx tracker.Tx) error {
		tasks, err := tx.LoadTasks("PROJ")
		if err != nil {
			return err
		}
		tasks[0].Links.Parent, tasks[1].Links.Parent = "PROJ-2", "PROJ-1"
		if err := tx.SaveTask(tasks[0]); err != nil {
			return err
		}
		return tx.SaveTask(tasks[1])
	})
	if err != nil {
		t.Fatal(err)
	}
	before := e.snapshot()
	wantErr(t, e.svc.AddLink("PROJ-3", parent, "PROJ-1"), tracker.ErrCycle)
	wantErr(t, e.svc.AddLink("PROJ-1", child, "PROJ-3"), tracker.ErrCycle)
	equal(t, "store", e.snapshot(), before)
	// The tasks still load, so the loop can be undone from the UI.
	e.detail("PROJ-1")
	if err := e.svc.RemoveLink("PROJ-1", parent, "PROJ-2"); err != nil {
		t.Fatal(err)
	}
	e.link("PROJ-3", parent, "PROJ-1")
}
