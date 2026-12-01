package sqlitestore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"board/tracker"
)

type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type storeTx struct {
	ctx      context.Context
	q        querier
	readOnly bool
}

func (x *storeTx) exec(op string, query string, args ...any) (sql.Result, error) {
	if x.readOnly {
		return nil, fmt.Errorf("%s: %w", op, ErrReadOnly)
	}
	res, err := x.q.ExecContext(x.ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	return res, nil
}

// execOne runs a statement that must change exactly one existing row, and wraps ErrNotFound when it changed none.
func (x *storeTx) execOne(op string, query string, args ...any) error {
	res, err := x.exec(op, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}
	if n == 0 {
		return fmt.Errorf("%s: %w", op, tracker.ErrNotFound)
	}
	return nil
}

// formatTime is the stored form of a timestamp: RFC 3339 in UTC with nanoseconds, so the conflict check compares
// exact values after a round trip.
func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func (x *storeTx) SaveProject(p tracker.Project) error {
	// Never INSERT OR REPLACE: REPLACE deletes the old row first, and ON DELETE CASCADE would take the tasks with it.
	_, err := x.exec(fmt.Sprintf("save project %q", p.Key), `
		INSERT INTO projects (key, name, next_task_number) VALUES (?, ?, ?)
		ON CONFLICT (key) DO UPDATE SET name = excluded.name, next_task_number = excluded.next_task_number`,
		p.Key, p.Name, p.NextTaskNumber)
	return err
}

func (x *storeTx) DeleteProject(key string) error {
	// ON DELETE CASCADE removes the tasks, and through them their links and comments.
	return x.execOne(fmt.Sprintf("delete project %q", key), `DELETE FROM projects WHERE key = ?`, key)
}

// SaveTask writes the task row and replaces the links it declares. Comments are left alone.
func (x *storeTx) SaveTask(t tracker.Task) error {
	op := fmt.Sprintf("save task %q", t.ID)
	// An upsert, not INSERT OR REPLACE, which would cascade-delete the task's comments and the links other tasks
	// declare to it.
	if _, err := x.exec(op, `
		INSERT INTO tasks (id, project_key, number, summary, description, status, rank, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			project_key = excluded.project_key,
			number      = excluded.number,
			summary     = excluded.summary,
			description = excluded.description,
			status      = excluded.status,
			rank        = excluded.rank,
			created_at  = excluded.created_at,
			updated_at  = excluded.updated_at`,
		t.ID, t.ProjectKey, t.Number, t.Summary, t.Description, string(t.Status), t.Rank,
		formatTime(t.CreatedAt), formatTime(t.UpdatedAt)); err != nil {
		return err
	}
	if _, err := x.exec(op, `DELETE FROM links WHERE task_id = ?`, t.ID); err != nil {
		return err
	}
	insert := func(kind tracker.LinkKind, target string) error {
		_, err := x.exec(op, `INSERT INTO links (task_id, kind, target_id) VALUES (?, ?, ?)`, t.ID, string(kind), target)
		return err
	}
	if t.Links.Parent != "" {
		if err := insert(tracker.LinkParent, t.Links.Parent); err != nil {
			return err
		}
	}
	for _, target := range t.Links.Blocks {
		if err := insert(tracker.LinkBlocks, target); err != nil {
			return err
		}
	}
	for _, target := range t.Links.Related {
		if err := insert(tracker.LinkRelated, target); err != nil {
			return err
		}
	}
	return nil
}

func (x *storeTx) DeleteTask(id string) error {
	// ON DELETE CASCADE removes its comments and the links on both ends.
	return x.execOne(fmt.Sprintf("delete task %q", id), `DELETE FROM tasks WHERE id = ?`, id)
}

func (x *storeTx) AddComment(taskID string, c tracker.Comment) (int64, error) {
	res, err := x.exec(fmt.Sprintf("add comment to task %q", taskID), `
		INSERT INTO comments (task_id, author, created_at, updated_at, body) VALUES (?, ?, ?, ?, ?)`,
		taskID, c.Author, formatTime(c.CreatedAt), formatTime(c.UpdatedAt), c.Body)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("add comment to task %q: %w", taskID, err)
	}
	return id, nil
}

func (x *storeTx) UpdateComment(c tracker.Comment) error {
	return x.execOne(fmt.Sprintf("update comment %d", c.ID),
		`UPDATE comments SET body = ?, updated_at = ? WHERE id = ?`, c.Body, formatTime(c.UpdatedAt), c.ID)
}

func (x *storeTx) DeleteComment(id int64) error {
	return x.execOne(fmt.Sprintf("delete comment %d", id), `DELETE FROM comments WHERE id = ?`, id)
}
