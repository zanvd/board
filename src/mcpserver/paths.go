package mcpserver

import (
	"fmt"

	"board/tracker"
)

// Checks for the tool inputs that the HTTP API takes from the path. As there, a malformed one is ErrNotFound,
// the same as one that names nothing. A handler checks them before anything else, as the HTTP API reads its
// path before the body. A value the HTTP API takes from the body is left to tracker, which reports ErrInvalid.

func checkKey(key string) error {
	if tracker.ValidateKey(key) != nil {
		return fmt.Errorf("project %q: %w", key, tracker.ErrNotFound)
	}
	return nil
}

func checkTaskID(id string) error {
	if _, _, err := tracker.ParseID(id); err != nil {
		return fmt.Errorf("task %q: %w", id, tracker.ErrNotFound)
	}
	return nil
}

func checkCommentID(id int64) error {
	if id < 1 {
		return fmt.Errorf("comment %d: %w", id, tracker.ErrNotFound)
	}
	return nil
}
