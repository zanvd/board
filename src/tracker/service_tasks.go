package tracker

import (
	"cmp"
	"errors"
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
	Links       []NewLink
}

// NewLink is a link from a new task: "new task Kind TaskID".
type NewLink struct {
	Kind   LinkKind
	TaskID string
}

// TaskPatch changes the fields that aren't nil.
type TaskPatch struct {
	Summary       *string
	Description   *string
	Status        *Status
	BaseUpdatedAt time.Time // the version edit started from; it detects edits made elsewhere
}

type TaskUpdate struct {
	Summary       string
	Description   string
	Status        Status
	BaseUpdatedAt time.Time // the version edit started from; it detects edits made elsewhere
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
		d, err = detailOf(tasks, i)
		return err
	})
	if err != nil {
		return TaskDetail{}, fmt.Errorf("load task: %w", err)
	}
	return d, nil
}

// detailOf is tasks[i] with its comments sorted and its links resolved against the project's tasks.
func detailOf(tasks []Task, i int) (TaskDetail, error) {
	t := tasks[i]
	slices.SortFunc(t.Comments, func(a, b Comment) int { return cmp.Compare(a.ID, b.ID) })
	links, err := resolveLinks(t, tasks)
	if err != nil {
		return TaskDetail{}, err
	}
	return TaskDetail{Task: t, Links: links}, nil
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
			// Only stored data can hold such a link: the service never writes one.
			return fmt.Errorf("task %q: %s link to unknown task %q: %w: %w", t.ID, kind, otherID, ErrInvalid, ErrCorrupt)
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

// CreateTask creates a task and its links in one transaction: if a link fails, nothing is created.
// ErrNotFound always means the project.
func (s *Service) CreateTask(key string, nt NewTask) (TaskDetail, error) {
	var created TaskDetail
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
		// The new task is saved first, because other tasks may link to it by the time they are saved.
		changed := changeSet{i}
		// The column is renumbered too, in case stored ranks have gaps.
		for _, j := range placeInColumn(tasks, i, t.Status, math.MaxInt) {
			changed.add(j)
		}
		if err := linkNewTask(tasks, i, nt.Links, &changed); err != nil {
			return err
		}
		if err := saveTasks(tx, tasks, changed); err != nil {
			return err
		}
		created, err = detailOf(tasks, i)
		return err
	})
	if err != nil {
		return TaskDetail{}, fmt.Errorf("create task: %w", err)
	}
	return created, nil
}

// linkNewTask adds the links of the new task tasks[i], in the order given, and adds the tasks that then need saving
// to changed. Every error names its entry.
func linkNewTask(tasks []Task, i int, links []NewLink, changed *changeSet) error {
	for n, l := range links {
		// AddLink replaces a parent, but two in one request contradict each other.
		if p := tasks[i].Links.Parent; l.Kind == LinkParent && p != "" && p != l.TaskID {
			return fmt.Errorf("links[%d]: a task has only one parent, and %q is already given: %w", n, p, ErrInvalid)
		}
		declarer, added, err := addLink(tasks, i, l.Kind, l.TaskID)
		if errors.Is(err, ErrNotFound) {
			// Not wrapped: ErrNotFound from CreateTask must only ever mean the project.
			err = fmt.Errorf("task %q does not exist: %w", l.TaskID, ErrInvalid)
		}
		if err != nil {
			return fmt.Errorf("links[%d]: %w", n, err)
		}
		if added {
			changed.add(declarer)
		}
	}
	return nil
}

// UpdateTask is PatchTask with all three fields set, so the two can't drift apart.
func (s *Service) UpdateTask(id string, u TaskUpdate) (Task, error) {
	d, err := s.PatchTask(id, TaskPatch{
		Summary:       &u.Summary,
		Description:   &u.Description,
		Status:        &u.Status,
		BaseUpdatedAt: u.BaseUpdatedAt,
	})
	if err != nil {
		return Task{}, err
	}
	return d.Task, nil
}

// PatchTask applies the fields of p that aren't nil to the stored task. If nothing differs, nothing is written, even
// when p.BaseUpdatedAt is out of date. Otherwise a stale base is a *ConflictError.
func (s *Service) PatchTask(id string, p TaskPatch) (TaskDetail, error) {
	var out TaskDetail
	err := s.store.Update(func(tx Tx) error {
		if p.Summary != nil {
			if err := ValidateSummary(*p.Summary); err != nil {
				return err
			}
		}
		if p.Status != nil && !p.Status.Valid() {
			return fmt.Errorf("invalid status %q: %w", *p.Status, ErrInvalid)
		}
		tasks, i, err := loadTask(tx, id)
		if err != nil {
			return err
		}
		t := &tasks[i]
		summary, desc, status := t.Summary, t.Description, t.Status
		if p.Summary != nil {
			summary = strings.TrimSpace(*p.Summary)
		}
		if p.Description != nil {
			desc = *p.Description
		}
		if p.Status != nil {
			status = *p.Status
		}
		if t.Summary == summary && t.Description == desc && t.Status == status {
			out, err = detailOf(tasks, i)
			return err
		}
		if !t.UpdatedAt.Equal(p.BaseUpdatedAt) {
			current, err := detailOf(tasks, i)
			if err != nil {
				return err
			}
			return &ConflictError{Current: current}
		}
		t.Summary, t.Description = summary, desc
		t.UpdatedAt = s.timestamp()
		changed := changeSet{i}
		if t.Status != status {
			for _, j := range placeInColumn(tasks, i, status, math.MaxInt) {
				changed.add(j)
			}
		}
		if err := saveTasks(tx, tasks, changed); err != nil {
			return err
		}
		out, err = detailOf(tasks, i)
		return err
	})
	if err != nil {
		return TaskDetail{}, fmt.Errorf("update task: %w", err)
	}
	return out, nil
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
