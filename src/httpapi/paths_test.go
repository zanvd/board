package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"board/tracker"
)

func withPathValue(name, value string) *http.Request {
	r := newRequest("GET", "/", "")
	r.SetPathValue(name, value)
	return r
}

func TestPathValuesThatCanNameNothingAreNotFound(t *testing.T) {
	check := func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, tracker.ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
		if errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("err = %v also matches ErrInvalid, which would be a 422", err)
		}
	}
	for _, key := range []string{"", "proj", "P", "1PROJ", "PROJ-1", "ABCDEFGHIJK", "PR OJ"} {
		t.Run("key "+key, func(t *testing.T) {
			_, err := pathKey(withPathValue("key", key))
			check(t, err)
		})
	}
	ids := []string{"", "PROJ", "PROJ-0", "PROJ-01", "proj-1", "PROJ-x", "PROJ-1-2", "PROJ-99999999999999999999"}
	for _, id := range ids {
		t.Run("task "+id, func(t *testing.T) {
			_, err := pathTaskID(withPathValue("id", id))
			check(t, err)
		})
	}
	for _, id := range []string{"", "0", "-1", "+1", "01", "1.5", "x", "99999999999999999999"} {
		t.Run("comment "+id, func(t *testing.T) {
			_, err := pathCommentID(withPathValue("comment_id", id))
			check(t, err)
		})
	}
	for _, kind := range []string{"", "Parent", "children", "blockedby", "blocked-by"} {
		t.Run("kind "+kind, func(t *testing.T) {
			_, err := pathLinkKind(withPathValue("kind", kind))
			check(t, err)
		})
	}
}

func TestPathValuesThatCanNameSomething(t *testing.T) {
	if key, err := pathKey(withPathValue("key", "PROJ2")); err != nil || key != "PROJ2" {
		t.Errorf("pathKey = %q, %v", key, err)
	}
	if id, err := pathTaskID(withPathValue("id", "PROJ-12")); err != nil || id != "PROJ-12" {
		t.Errorf("pathTaskID = %q, %v", id, err)
	}
	if id, err := pathCommentID(withPathValue("comment_id", "120")); err != nil || id != 120 {
		t.Errorf("pathCommentID = %d, %v", id, err)
	}
	for _, kind := range tracker.LinkKinds {
		if got, err := pathLinkKind(withPathValue("kind", string(kind))); err != nil || got != kind {
			t.Errorf("pathLinkKind(%q) = %q, %v", kind, got, err)
		}
	}
}
