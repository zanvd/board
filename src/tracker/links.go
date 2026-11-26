package tracker

import "slices"

// LinkKind is a kind of link a user can add. Parent, Blocks and Related are
// stored on the declaring task; Child and BlockedBy are their inverses.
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

// Declared maps "id kind other" to the link as stored: which task declares
// it, with which stored kind, and the other end. Inverse kinds swap the two
// tasks. ok is false for an unknown kind.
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

// WouldCycle reports whether making parent the parent of child creates a
// cycle. It walks up from parent through parentOf (which returns "" at a
// root). The visited set stops it looping on data that already has a cycle.
func WouldCycle(parentOf func(id string) string, child, parent string) bool {
	seen := map[string]bool{}
	for cur := parent; cur != ""; cur = parentOf(cur) {
		if cur == child {
			return true
		}
		if seen[cur] {
			return false
		}
		seen[cur] = true
	}
	return false
}
