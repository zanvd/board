package tracker

import (
	"fmt"
	"strings"
	"time"
)

type Project struct {
	Key            string
	Name           string
	NextTaskNumber int
}

func (p Project) Validate() error {
	if err := ValidateKey(p.Key); err != nil {
		return err
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("project name must not be empty: %w", ErrInvalid)
	}
	if p.NextTaskNumber < 1 {
		return fmt.Errorf("next task number %d must be at least 1: %w", p.NextTaskNumber, ErrInvalid)
	}
	return nil
}

type Links struct {
	Parent  string
	Blocks  []string
	Related []string
}

type Task struct {
	ID          string
	ProjectKey  string
	Number      int
	Summary     string
	Description string
	Status      Status
	Rank        int
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Links       Links
	Comments    []Comment
}

func (t Task) Validate() error {
	if err := ValidateKey(t.ProjectKey); err != nil {
		return err
	}
	if t.Number < 1 {
		return fmt.Errorf("task number %d must be at least 1: %w", t.Number, ErrInvalid)
	}
	if want := FormatID(t.ProjectKey, t.Number); t.ID != want {
		return fmt.Errorf("task ID %q does not match project %q and number %d (want %q): %w", t.ID, t.ProjectKey, t.Number, want, ErrInvalid)
	}
	if err := ValidateSummary(t.Summary); err != nil {
		return err
	}
	if !t.Status.Valid() {
		return fmt.Errorf("invalid status %q: %w", t.Status, ErrInvalid)
	}
	if t.Rank < 0 {
		return fmt.Errorf("rank %d must not be negative: %w", t.Rank, ErrInvalid)
	}
	if t.CreatedAt.IsZero() || t.UpdatedAt.IsZero() {
		return fmt.Errorf("created_at and updated_at must be set: %w", ErrInvalid)
	}
	return nil
}

func ValidateSummary(s string) error {
	if strings.TrimSpace(s) == "" {
		return fmt.Errorf("summary must not be empty: %w", ErrInvalid)
	}
	return nil
}

type Comment struct {
	ID        int64
	Author    string
	CreatedAt time.Time
	UpdatedAt time.Time
	Body      string
}

func (c Comment) Edited() bool {
	return !c.UpdatedAt.Equal(c.CreatedAt)
}

func (c Comment) Validate() error {
	if c.ID < 1 {
		return fmt.Errorf("comment id %d must be at least 1: %w", c.ID, ErrInvalid)
	}
	if err := ValidateCommentBody(c.Body); err != nil {
		return err
	}
	if c.CreatedAt.IsZero() || c.UpdatedAt.IsZero() {
		return fmt.Errorf("created_at and updated_at must be set: %w", ErrInvalid)
	}
	return nil
}

// ValidateAuthor checks the author of a new comment. Stored authors aren't checked when loading.
func ValidateAuthor(author string) error {
	if strings.TrimSpace(author) == "" {
		return fmt.Errorf("comment author must not be empty: %w", ErrInvalid)
	}
	if strings.ContainsAny(author, "\r\n") {
		return fmt.Errorf("comment author %q must not contain a line break: %w", author, ErrInvalid)
	}
	return nil
}

func ValidateCommentBody(body string) error {
	if strings.TrimSpace(body) == "" {
		return fmt.Errorf("comment body must not be empty: %w", ErrInvalid)
	}
	return nil
}
