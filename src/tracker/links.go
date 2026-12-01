package tracker

import (
	"fmt"
	"slices"
)

// LinkKind is a kind of link a user can add. Parent, Blocks and Related are stored on the declaring task;
// Child and BlockedBy are their inverses.
type LinkKind string

const (
	LinkParent    LinkKind = "parent"
	LinkChild     LinkKind = "child"
	LinkBlocks    LinkKind = "blocks"
	LinkBlockedBy LinkKind = "blocked_by"
	LinkRelated   LinkKind = "related"
)

var LinkKinds = []LinkKind{LinkParent, LinkChild, LinkBlocks, LinkBlockedBy, LinkRelated}

func (k LinkKind) Valid() bool {
	return slices.Contains(LinkKinds, k)
}

func (k LinkKind) Label() string {
	switch k {
	case LinkParent:
		return "Parent"
	case LinkChild:
		return "Children"
	case LinkBlocks:
		return "Blocks"
	case LinkBlockedBy:
		return "Blocked by"
	case LinkRelated:
		return "Related"
	}
	return string(k)
}

// Declared maps "id kind other" to the link as stored: which task declares it, with which stored kind,
// and the other end. Inverse kinds swap the two tasks. ok is false for an unknown kind.
func Declared(id string, kind LinkKind, other string) (declarer string, stored LinkKind, target string, ok bool) {
	switch kind {
	case LinkParent, LinkBlocks, LinkRelated:
		return id, kind, other, true
	case LinkChild:
		return other, LinkParent, id, true
	case LinkBlockedBy:
		return other, LinkBlocks, id, true
	}
	return "", "", "", false
}

// CheckParentCycle returns an error wrapping ErrCycle if making parent the parent of child would create a cycle,
// or if the chain of parents above parent already loops (only a hand edit can do that). It walks up from parent
// through parentOf, which returns "" at a root. The visited set stops it looping forever on such data.
func CheckParentCycle(parentOf func(id string) string, child, parent string) error {
	seen := map[string]bool{}
	for cur := parent; cur != ""; cur = parentOf(cur) {
		if cur == child {
			return fmt.Errorf("%s as parent of %s would make a cycle: %w", parent, child, ErrCycle)
		}
		if seen[cur] {
			return fmt.Errorf("the parents above %s already form a cycle through %s: %w", parent, cur, ErrCycle)
		}
		seen[cur] = true
	}
	return nil
}
