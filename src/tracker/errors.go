package tracker

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid")
	ErrExists   = errors.New("already exists")
	ErrConflict = errors.New("changed by someone else")
	ErrCycle    = errors.New("parent cycle")
	// ErrCorrupt marks invalid stored data, as opposed to invalid input. It is always wrapped together with
	// ErrInvalid, and after it, so the message still reads the same up to the end.
	ErrCorrupt = errors.New("corrupt data")
)

// ConflictError is the ErrConflict that PatchTask returns. Current is the stored task the edit collided with.
type ConflictError struct {
	Current TaskDetail
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("task %q: %v", e.Current.Task.ID, ErrConflict)
}

func (e *ConflictError) Unwrap() error { return ErrConflict }
