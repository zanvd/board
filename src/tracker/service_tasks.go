package tracker

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

type Board struct {
	Project Project
	Columns []Column
}

type Column struct {
	Status Status
	Tasks  []Task
}

type TaskDetail struct {
	Task  Task
	Links []LinkedTask
}

type LinkedTask struct {
	Kind    LinkKind
	ID      string
	Summary string
	Status  Status
}

type NewTask struct {
	Summary     string
	Description string
	Status      Status
}

type TaskUpdate struct {
	Summary       string
	Description   string
	Status        Status
	BaseUpdatedAt time.Time // The version edit started from; it detects edits made elsewhere.
}

func (s *Service) Board(key string) (Board, error) {
	var b Board
	err := s.store.View(func(tx Tx) error {
		p, err := loadProject(tx, key)
		if err != nil {
			return err
		}
		tasks, err := tx.LoadTasks(key)
		if err != nil {
			return err
		}
		b = Board{Project: p, Columns: make([]Column, 0, len(Statuses))}
		for _, st := range Statuses {
			col := Column{Status: st}
			for _, i := range columnOf(tasks, st, -1) {
				col.Tasks = append(col.Tasks, tasks[i])
			}
			b.Columns = append(b.Columns, col)
		}
		return nil
	})
	if err != nil {
		return Board{}, fmt.Errorf("load board: %w", err)
	}
	return b, nil
}

func (s *Service) Task(id string) (TaskDetail, error) {
	var d TaskDetail
	err := s.store.View(func(tx Tx) error {
		tasks, i, err := loadTask(tx, id)
		if err != nil {
			return err
		}
		t := tasks[i]
		slices.SortFunc(t.Comments, func(a, b Comment) int { return cmp.Compare(a.ID, b.ID) })
		links, err := resolveLinks(t, tasks)
		if err != nil {
			return err
		}
		d = TaskDetail{Task: t, Links: links}
		return nil
	})
	if err != nil {
		return TaskDetail{}, fmt.Errorf("load task: %w", err)
	}
	return d, nil
}

func resolveLinks(t Task, tasks []Task) ([]LinkedTask, error) {
	byID := make(map[string]Task, len(tasks))
	for _, o := range tasks {
		byID[o.ID] = o
	}
	groups := map[LinkKind][]Task{}
	seen := map[LinkKind]map[string]bool{}
	add := func(kind LinkKind, otherID string) error {
		o, ok := byID[otherID]
		if !ok {
			return fmt.Errorf("task %q: %s link to unknown task %q: %w", t.ID, kind, otherID, ErrInvalid)
		}
		if seen[kind] == nil {
			seen[kind] = map[string]bool{}
		}
		// A related link declared on both sides is still one link.
		if !seen[kind][otherID] {
			seen[kind][otherID] = true
			groups[kind] = append(groups[kind], o)
		}
		return nil
	}

	if t.Links.Parent != "" {
		if err := add(LinkParent, t.Links.Parent); err != nil {
			return nil, err
		}
	}
	for _, b := range t.Links.Blocks {
		if err := add(LinkBlocks, b); err != nil {
			return nil, err
		}
	}
	for _, r := range t.Links.Related {
		if err := add(LinkRelated, r); err != nil {
			return nil, err
		}
	}
	for _, o := range tasks {
		if o.ID == t.ID {
			continue
		}
		if o.Links.Parent == t.ID {
			groups[LinkChild] = append(groups[LinkChild], o)
		}
		if slices.Contains(o.Links.Blocks, t.ID) {
			groups[LinkBlockedBy] = append(groups[LinkBlockedBy], o)
		}
		if slices.Contains(o.Links.Related, t.ID) {
			if err := add(LinkRelated, o.ID); err != nil {
				return nil, err
			}
		}
	}

	var out []LinkedTask
	for _, kind := range []LinkKind{LinkParent, LinkChild, LinkBlocks, LinkBlockedBy, LinkRelated} {
		g := groups[kind]
		slices.SortFunc(g, func(a, b Task) int { return cmp.Compare(a.Number, b.Number) })
		for _, o := range g {
			out = append(out, LinkedTask{Kind: kind, ID: o.ID, Summary: o.Summary, Status: o.Status})
		}
	}
	return out, nil
}

func (s *Service) CreateTask(key string, nt NewTask) (Task, error) {
	var created Task
	err := s.store.Update(func(tx Tx) error {
		if err := ValidateSummary(nt.Summary); err != nil {
			return err
		}
		if !nt.Status.Valid() {
			return fmt.Errorf("invalid status %q: %w", nt.Status, ErrInvalid)
		}
		p, err := loadProject(tx, key)
		if err != nil {
			return err
		}
		tasks, err := tx.LoadTasks(key)
		if err != nil {
			return err
		}
		now := s.timestamp()
		t := Task{
			ID:          FormatID(p.Key, p.NextTaskNumber),
			ProjectKey:  p.Key,
			Number:      p.NextTaskNumber,
			Summary:     strings.TrimSpace(nt.Summary),
			Description: nt.Description,
			Status:      nt.Status,
			Rank:        -1, // not placed yet, so placeInColumn reports it as changed
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		p.NextTaskNumber++
		if err := saveProject(tx, p); err != nil {
			return err
		}
		tasks = append(tasks, t)
		i := len(tasks) - 1
		// The column is renumbered too, in case stored ranks have gaps.
		changed := placeInColumn(tasks, i, t.Status, math.MaxInt)
		if err := saveTasks(tx, tasks, changed); err != nil {
			return err
		}
		created = tasks[i]
		return nil
	})
	if err != nil {
		return Task{}, fmt.Errorf("create task: %w", err)
	}
	return created, nil
}

func (s *Service) UpdateTask(id string, u TaskUpdate) (Task, error) {
	var updated Task
	err := s.store.Update(func(tx Tx) error {
		if err := ValidateSummary(u.Summary); err != nil {
			return err
		}
		if !u.Status.Valid() {
			return fmt.Errorf("invalid status %q: %w", u.Status, ErrInvalid)
		}
		tasks, i, err := loadTask(tx, id)
		if err != nil {
			return err
		}
		t := &tasks[i]
		summary := strings.TrimSpace(u.Summary)
		if t.Summary == summary && t.Description == u.Description && t.Status == u.Status {
			updated = *t
			return nil
		}
		if !t.UpdatedAt.Equal(u.BaseUpdatedAt) {
			return fmt.Errorf("task %q: %w", id, ErrConflict)
		}
		t.Summary, t.Description = summary, u.Description
		t.UpdatedAt = s.timestamp()
		changed := changeSet{i}
		if t.Status != u.Status {
			for _, j := range placeInColumn(tasks, i, u.Status, math.MaxInt) {
				changed.add(j)
			}
		}
		if err := saveTasks(tx, tasks, changed); err != nil {
			return err
		}
		updated = tasks[i]
		return nil
	})
	if err != nil {
		return Task{}, fmt.Errorf("update task: %w", err)
	}
	return updated, nil
}

// MoveTask puts a task at index position of column status. position is the task's final index, counted without the task
// and clamped to [0, n]. A move to another column changes the status and so sets UpdatedAt; a reorder within the column
// doesn't.
func (s *Service) MoveTask(id string, status Status, position int) error {
	err := s.store.Update(func(tx Tx) error {
		if !status.Valid() {
			return fmt.Errorf("invalid status %q: %w", status, ErrInvalid)
		}
		tasks, i, err := loadTask(tx, id)
		if err != nil {
			return err
		}
		statusChanged := tasks[i].Status != status
		changed := placeInColumn(tasks, i, status, position)
		if statusChanged {
			tasks[i].UpdatedAt = s.timestamp()
		}
		return saveTasks(tx, tasks, changed)
	})
	if err != nil {
		return fmt.Errorf("move task: %w", err)
	}
	return nil
}

func (s *Service) DeleteTask(id string) error {
	err := s.store.Update(func(tx Tx) error {
		tasks, i, err := loadTask(tx, id)
		if err != nil {
			return err
		}
		changed := renumberWithout(tasks, i)
		for j := range tasks {
			if j == i {
				continue
			}
			l := &tasks[j].Links
			parent, blocks, related := l.Parent, len(l.Blocks), len(l.Related)
			if l.Parent == id {
				l.Parent = ""
			}
			l.Blocks = slices.DeleteFunc(l.Blocks, func(b string) bool { return b == id })
			l.Related = slices.DeleteFunc(l.Related, func(r string) bool { return r == id })
			if l.Parent != parent || len(l.Blocks) != blocks || len(l.Related) != related {
				changed.add(j)
			}
		}
		// The others are saved first, while the task they no longer link to still exists.
		if err := saveTasks(tx, tasks, changed); err != nil {
			return err
		}
		return tx.DeleteTask(id)
	})
	if err != nil {
		return fmt.Errorf("delete task: %w", err)
	}
	return nil
}
