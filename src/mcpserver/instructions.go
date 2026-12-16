package mcpserver

import (
	"fmt"
	"strings"

	"board/tracker"
)

// linkSentences says in plain words what adding each link kind to a task means.
var linkSentences = map[tracker.LinkKind]string{
	tracker.LinkParent:    "the other task becomes this task's parent, replacing its existing parent.",
	tracker.LinkChild:     "this task becomes the other task's parent, replacing that task's existing parent.",
	tracker.LinkBlocks:    "this task blocks the other task.",
	tracker.LinkBlockedBy: "the other task blocks this task.",
	tracker.LinkRelated:   "the two tasks are related. It is the same either way round.",
}

// instructions is the vocabulary the client gets on connecting. Statuses and link kinds are generated from
// tracker, so they can't drift from what the service accepts.
func instructions() string {
	var b strings.Builder
	b.WriteString(`This server reads and changes the board, a local kanban tracker of projects and their tasks.

IDs
- A project key is 2-10 characters: A-Z first, then A-Z or 0-9, such as BRD.
- A task ID is <KEY>-<number>, such as BRD-12.

Statuses, the board's columns from left to right (value, then label):
`)
	for _, s := range tracker.Statuses {
		fmt.Fprintf(&b, "- %s (%s)\n", s, s.Label())
	}
	b.WriteString(`
Priority means a task's position in its column: 0 is the top.

Link kinds. Each line is a kind's value, what adding a link of that kind from this task to the other task means, and the kind's label:
`)
	for _, k := range tracker.LinkKinds {
		// The label goes last, apart from the sentence: some labels name a group of links, such as
		// "Children", and would read wrongly as the subject of a sentence about one link.
		fmt.Fprintf(&b, "- %s: %s Label: %s.\n", k, linkSentences[k], k.Label())
	}
	b.WriteString(`
Rules
- Confirm with the user before any delete. Deletes are permanent.
- On an update conflict, don't overwrite unless the user says so.
`)
	return b.String()
}
