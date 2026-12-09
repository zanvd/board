package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"board/tracker"
)

// The path value readers. A path value that can't name anything is ErrNotFound, the same as one that names
// nothing: the path is the address of a resource, so a malformed one simply leads nowhere. A malformed value
// in a request body is still ErrInvalid, from tracker.
func pathKey(r *http.Request) (string, error) {
	key := r.PathValue("key")
	if tracker.ValidateKey(key) != nil {
		return "", fmt.Errorf("project %q: %w", key, tracker.ErrNotFound)
	}
	return key, nil
}

func pathTaskID(r *http.Request) (string, error) {
	id := r.PathValue("id")
	if _, _, err := tracker.ParseID(id); err != nil {
		return "", fmt.Errorf("task %q: %w", id, tracker.ErrNotFound)
	}
	return id, nil
}

// pathCommentID accepts only digits with no leading zero, so that each comment has one path.
func pathCommentID(r *http.Request) (int64, error) {
	s := r.PathValue("comment_id")
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 1 || strings.HasPrefix(s, "0") || strings.HasPrefix(s, "+") {
		return 0, fmt.Errorf("comment %q: %w", s, tracker.ErrNotFound)
	}
	return n, nil
}

func pathLinkKind(r *http.Request) (tracker.LinkKind, error) {
	kind := tracker.LinkKind(r.PathValue("kind"))
	if !kind.Valid() {
		return "", fmt.Errorf("link kind %q: %w", kind, tracker.ErrNotFound)
	}
	return kind, nil
}
