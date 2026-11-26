package tracker_test

import (
	"testing"

	"board/tracker"
)

func TestStatus(t *testing.T) {
	labels := map[tracker.Status]string{
		tracker.StatusTodo: "To Do", tracker.StatusInProgress: "In Progress",
		tracker.StatusInReview: "In Review", tracker.StatusDone: "Done",
	}
	if len(tracker.Statuses) != 4 {
		t.Fatalf("Statuses = %v", tracker.Statuses)
	}
	for _, s := range tracker.Statuses {
		if !s.Valid() || s.Label() != labels[s] {
			t.Errorf("status %q: valid=%v label=%q", s, s.Valid(), s.Label())
		}
	}
	if tracker.Status("doing").Valid() || tracker.Status("").Valid() {
		t.Error("unknown status reported valid")
	}
}
