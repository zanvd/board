package sqlitestore

import (
	"database/sql"
	"fmt"
	"time"

	"board/tracker"
)

func (x *storeTx) LoadProjects() ([]tracker.Project, error) {
	rows, err := x.q.QueryContext(x.ctx, `SELECT key, name, next_task_number FROM projects ORDER BY key`)
	if err != nil {
		return nil, fmt.Errorf("load projects: %w", err)
	}
	defer rows.Close()
	out := []tracker.Project{}
	err = eachRow(rows, 3, func(d *decoder) error {
		p := tracker.Project{
			Key:            d.text(0, "key"),
			Name:           d.text(1, "name"),
			NextTaskNumber: int(d.integer(2, "next_task_number")),
		}
		if err := d.check(p.Validate); err != nil {
			return corrupt(fmt.Sprintf("projects row %q", d.name(0)), err)
		}
		out = append(out, p)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load projects: %w", err)
	}
	return out, nil
}

func (x *storeTx) LoadTasks(projectKey string) ([]tracker.Task, error) {
	tasks, err := x.loadTasks(projectKey)
	if err != nil {
		return nil, fmt.Errorf("load tasks of project %q: %w", projectKey, err)
	}
	return tasks, nil
}

func (x *storeTx) loadTasks(projectKey string) ([]tracker.Task, error) {
	rows, err := x.q.QueryContext(x.ctx, `
		SELECT id, project_key, number, summary, description, status, rank, created_at, updated_at
		FROM tasks WHERE project_key = ? ORDER BY number`, projectKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []tracker.Task
	err = eachRow(rows, 9, func(d *decoder) error {
		t := tracker.Task{
			ID:          d.text(0, "id"),
			ProjectKey:  d.text(1, "project_key"),
			Number:      int(d.integer(2, "number")),
			Summary:     d.text(3, "summary"),
			Description: d.text(4, "description"),
			Status:      tracker.Status(d.text(5, "status")),
			Rank:        int(d.integer(6, "rank")),
			CreatedAt:   d.time(7, "created_at"),
			UpdatedAt:   d.time(8, "updated_at"),
		}
		if err := d.check(t.Validate); err != nil {
			return corrupt(fmt.Sprintf("tasks row %q", d.name(0)), err)
		}
		tasks = append(tasks, t)
		return nil
	})
	if err != nil {
		return nil, err
	}

	byID := make(map[string]*tracker.Task, len(tasks))
	for i := range tasks {
		byID[tasks[i].ID] = &tasks[i]
	}
	if err := x.loadLinks(projectKey, byID); err != nil {
		return nil, err
	}
	if err := x.loadComments(projectKey, byID); err != nil {
		return nil, err
	}
	return tasks, nil
}

func (x *storeTx) loadLinks(projectKey string, byID map[string]*tracker.Task) error {
	rows, err := x.q.QueryContext(x.ctx, `
		SELECT l.task_id, l.kind, l.target_id
		FROM links l JOIN tasks t ON t.id = l.task_id
		WHERE t.project_key = ? ORDER BY l.rowid`, projectKey)
	if err != nil {
		return err
	}
	defer rows.Close()
	return eachRow(rows, 3, func(d *decoder) error {
		taskID, kind, target := d.text(0, "task_id"), tracker.LinkKind(d.text(1, "kind")), d.text(2, "target_id")
		err := d.check(func() error {
			t := byID[taskID]
			switch {
			case kind != tracker.LinkParent && kind != tracker.LinkBlocks && kind != tracker.LinkRelated:
				return fmt.Errorf("invalid link kind %q: %w", kind, tracker.ErrInvalid)
			case target == taskID:
				return fmt.Errorf("link to the task itself: %w", tracker.ErrInvalid)
			case byID[target] == nil:
				return fmt.Errorf("target %q is not a task of project %q: %w", target, projectKey, tracker.ErrInvalid)
			case kind == tracker.LinkParent && t.Links.Parent != "":
				return fmt.Errorf("second parent (already %q): %w", t.Links.Parent, tracker.ErrInvalid)
			}
			switch kind {
			case tracker.LinkParent:
				t.Links.Parent = target
			case tracker.LinkBlocks:
				t.Links.Blocks = append(t.Links.Blocks, target)
			case tracker.LinkRelated:
				t.Links.Related = append(t.Links.Related, target)
			}
			return nil
		})
		if err != nil {
			return corrupt(fmt.Sprintf("links row %q", fmt.Sprintf("%s %s %s", d.name(0), d.name(1), d.name(2))), err)
		}
		return nil
	})
}

func (x *storeTx) loadComments(projectKey string, byID map[string]*tracker.Task) error {
	rows, err := x.q.QueryContext(x.ctx, `
		SELECT c.id, c.task_id, c.author, c.created_at, c.updated_at, c.body
		FROM comments c JOIN tasks t ON t.id = c.task_id
		WHERE t.project_key = ? ORDER BY c.id`, projectKey)
	if err != nil {
		return err
	}
	defer rows.Close()
	return eachRow(rows, 6, func(d *decoder) error {
		c := tracker.Comment{
			ID:        d.integer(0, "id"),
			Author:    d.text(2, "author"),
			CreatedAt: d.time(3, "created_at"),
			UpdatedAt: d.time(4, "updated_at"),
			Body:      d.text(5, "body"),
		}
		taskID := d.text(1, "task_id")
		if err := d.check(c.Validate); err != nil {
			return corrupt(fmt.Sprintf("comments row %s", d.name(0)), err)
		}
		t := byID[taskID]
		t.Comments = append(t.Comments, c)
		return nil
	})
}

// corrupt is the error for a stored row that fails validation. err already wraps ErrInvalid; ErrCorrupt tells it
// apart from invalid input.
func corrupt(row string, err error) error {
	return fmt.Errorf("%s: %w: %w", row, err, tracker.ErrCorrupt)
}

// eachRow scans every row as n raw values and calls fn with a decoder for it.
func eachRow(rows *sql.Rows, n int, fn func(*decoder) error) error {
	vals := make([]any, n)
	ptrs := make([]any, n)
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		clear(vals)
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		if err := fn(&decoder{vals: vals}); err != nil {
			return err
		}
	}
	return rows.Err()
}

// decoder converts one row's raw values. The first conversion that fails is kept, and check reports it
// before running the validator.
type decoder struct {
	vals []any
	err  error
}

func (d *decoder) name(i int) string {
	if b, ok := d.vals[i].([]byte); ok {
		return string(b)
	}
	return fmt.Sprint(d.vals[i])
}

func (d *decoder) fail(col string, i int, want string) {
	if d.err == nil {
		d.err = fmt.Errorf("%s %#v is not %s: %w", col, d.vals[i], want, tracker.ErrInvalid)
	}
}

func (d *decoder) text(i int, col string) string {
	switch v := d.vals[i].(type) {
	case string:
		return v
	case []byte:
		return string(v)
	}
	d.fail(col, i, "text")
	return ""
}

func (d *decoder) integer(i int, col string) int64 {
	if v, ok := d.vals[i].(int64); ok {
		return v
	}
	d.fail(col, i, "an integer")
	return 0
}

func (d *decoder) time(i int, col string) time.Time {
	s := d.text(i, col)
	if d.err != nil {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		d.fail(col, i, "an RFC 3339 timestamp")
		return time.Time{}
	}
	return t.UTC()
}

func (d *decoder) check(validate func() error) error {
	if d.err != nil {
		return d.err
	}
	return validate()
}
