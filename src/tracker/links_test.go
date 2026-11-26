package tracker_test

import (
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

func TestWouldCycle(t *testing.T) {
	parents := map[string]string{"B": "A", "C": "B"}
	of := func(id string) string { return parents[id] }
	if !tracker.WouldCycle(of, "A", "C") {
		t.Error("A under C should cycle")
	}
	if !tracker.WouldCycle(of, "A", "A") {
		t.Error("A under itself should cycle")
	}
	if tracker.WouldCycle(of, "C", "A") {
		t.Error("C under A is fine")
	}
	// Hand-edited data with an existing cycle must terminate.
	loop := map[string]string{"X": "Y", "Y": "X"}
	if tracker.WouldCycle(func(id string) string { return loop[id] }, "Z", "X") {
		t.Error("unrelated task reported as cycle")
	}
}
