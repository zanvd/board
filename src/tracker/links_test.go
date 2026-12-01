package tracker_test

import (
	"errors"
	"strings"
	"testing"

	"board/tracker"
)

func TestLinkKind(t *testing.T) {
	labels := map[tracker.LinkKind]string{
		tracker.LinkParent: "Parent", tracker.LinkChild: "Children", tracker.LinkBlocks: "Blocks",
		tracker.LinkBlockedBy: "Blocked by", tracker.LinkRelated: "Related",
	}
	for _, k := range tracker.LinkKinds {
		if !k.Valid() || k.Label() != labels[k] {
			t.Errorf("kind %q: valid=%v label=%q", k, k.Valid(), k.Label())
		}
	}
	if tracker.LinkKind("friend").Valid() {
		t.Error("unknown kind reported valid")
	}
}

func TestDeclared(t *testing.T) {
	cases := []struct {
		kind             tracker.LinkKind
		declarer, target string
		stored           tracker.LinkKind
		ok               bool
	}{
		{tracker.LinkParent, "A-1", "B-1", tracker.LinkParent, true},
		{tracker.LinkBlocks, "A-1", "B-1", tracker.LinkBlocks, true},
		{tracker.LinkRelated, "A-1", "B-1", tracker.LinkRelated, true},
		{tracker.LinkChild, "B-1", "A-1", tracker.LinkParent, true},
		{tracker.LinkBlockedBy, "B-1", "A-1", tracker.LinkBlocks, true},
		{"nope", "", "", "", false},
	}
	for _, c := range cases {
		d, s, o, ok := tracker.Declared("A-1", c.kind, "B-1")
		if d != c.declarer || s != c.stored || o != c.target || ok != c.ok {
			t.Errorf("Declared(%q) = %q %q %q %v", c.kind, d, s, o, ok)
		}
	}
}

func TestCheckParentCycle(t *testing.T) {
	parents := map[string]string{"B": "A", "C": "B"}
	of := func(id string) string { return parents[id] }
	if err := tracker.CheckParentCycle(of, "A", "C"); !errors.Is(err, tracker.ErrCycle) {
		t.Errorf("A under C = %v, want ErrCycle", err)
	}
	if err := tracker.CheckParentCycle(of, "A", "A"); !errors.Is(err, tracker.ErrCycle) {
		t.Errorf("A under itself = %v, want ErrCycle", err)
	}
	if err := tracker.CheckParentCycle(of, "C", "A"); err != nil {
		t.Errorf("C under A = %v, want nil", err)
	}
	loop := map[string]string{"X": "Y", "Y": "X"}
	err := tracker.CheckParentCycle(func(id string) string { return loop[id] }, "Z", "X")
	if !errors.Is(err, tracker.ErrCycle) || !strings.Contains(err.Error(), "already form a cycle") {
		t.Errorf("Z under an existing loop = %v, want ErrCycle for the existing cycle", err)
	}
}
