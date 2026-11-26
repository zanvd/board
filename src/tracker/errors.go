package tracker

import "errors"

var (
	ErrNotFound = errors.New("not found")
	ErrInvalid  = errors.New("invalid")
	ErrExists   = errors.New("already exists")
	ErrConflict = errors.New("changed by someone else")
	ErrCycle    = errors.New("parent cycle")
)
