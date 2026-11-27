// Package trackertest holds test support for code that uses tracker: an in-memory tracker.Store and a settable clock.
package trackertest

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"board/tracker"
)

var (
	// ErrReadOnly is returned by every write made inside Store.View.
	ErrReadOnly = errors.New("write in a read-only transaction")
	// ErrConstraint mimics a failed SQLite constraint: a missing project or target (foreign key),
	// or a duplicate ID or number (unique key).
	ErrConstraint = errors.New("constraint failed")
)

// Store is an in-memory tracker.Store that behaves like the SQLite one where the service relies on it:
//   - Update works on a copy and keeps it only if fn returns nil.
//   - Comment IDs only go up and are never reused. The counter is part of the copied state,
//     so a rolled-back Update doesn't use an ID up.
//   - Foreign keys and unique keys are enforced, and deletes cascade.
//   - SaveTask replaces the task's links and leaves its comments alone.
//
// It does not validate values: the service does that before saving. Link order is the order saved.
// Times are stored in UTC without a monotonic reading, as SQLite returns them.
//
// Unlike SQLite it serializes View and Update with one lock, so nesting one inside the other deadlocks,
// and a FailOn hook that records calls must be safe for concurrent use.
type Store struct {
	// mu serializes transactions, like SQLite's single writer.
	mu sync.RWMutex
	st state

	hookMu sync.Mutex
	hook   func(op, arg string) error
}

type state struct {
	projects    map[string]tracker.Project
	tasks       map[string]tracker.Task
	nextComment int64
}

func NewStore() *Store {
	return &Store{st: state{
		projects:    map[string]tracker.Project{},
		tasks:       map[string]tracker.Task{},
		nextComment: 1,
	}}
}

// FailOn installs a hook that runs before every Tx method, in View and in Update. A write inside View fails
// with ErrReadOnly before the hook runs. op is the method name ("SaveTask", "DeleteComment", ...) and arg its key:
// the project key for the project methods and LoadTasks, the task ID for SaveTask, DeleteTask and AddComment,
// and the comment ID in decimal for UpdateComment and DeleteComment. LoadProjects passes "". A non-nil result
// is returned from the method and nothing is changed. The hook also works as a call counter.
// FailOn(nil) removes it. The hook must not use the Store.
func (s *Store) FailOn(fn func(op, arg string) error) {
	s.hookMu.Lock()
	defer s.hookMu.Unlock()
	s.hook = fn
}

func (s *Store) fail(op, arg string) error {
	s.hookMu.Lock()
	hook := s.hook
	s.hookMu.Unlock()
	if hook == nil {
		return nil
	}
	return hook(op, arg)
}

func (s *Store) View(fn func(tracker.Tx) error) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return fn(&tx{s: s, st: &s.st, readOnly: true})
}

func (s *Store) Update(fn func(tracker.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	work := s.st.clone()
	if err := fn(&tx{s: s, st: work}); err != nil {
		return err
	}
	s.st = *work
	return nil
}

func (st *state) clone() *state {
	c := &state{
		projects:    make(map[string]tracker.Project, len(st.projects)),
		tasks:       make(map[string]tracker.Task, len(st.tasks)),
		nextComment: st.nextComment,
	}
	maps.Copy(c.projects, st.projects)
	for id, t := range st.tasks {
		c.tasks[id] = cloneTask(t)
	}
	return c
}

// cloneTask copies the slices, so the copy shares nothing with t. Empty slices become nil,
// as they would after a round trip through SQLite.
func cloneTask(t tracker.Task) tracker.Task {
	t.Links.Blocks = slices.Clone(t.Links.Blocks)
	t.Links.Related = slices.Clone(t.Links.Related)
	t.Comments = slices.Clone(t.Comments)
	if len(t.Links.Blocks) == 0 {
		t.Links.Blocks = nil
	}
	if len(t.Links.Related) == 0 {
		t.Links.Related = nil
	}
	if len(t.Comments) == 0 {
		t.Comments = nil
	}
	return t
}

type tx struct {
	s        *Store
	st       *state
	readOnly bool
}

// begin runs the checks every method starts with.
func (x *tx) begin(op, arg string, write bool) error {
	if write && x.readOnly {
		return fmt.Errorf("%s: %w", op, ErrReadOnly)
	}
	return x.s.fail(op, arg)
}

// stored returns t as it would come back from SQLite: in UTC, without Go's monotonic clock reading.
// Without this, a test comparing times with == could pass here and fail against the real store.
func stored(t time.Time) time.Time {
	return t.UTC().Round(0)
}

func (x *tx) LoadProjects() ([]tracker.Project, error) {
	if err := x.begin("LoadProjects", "", false); err != nil {
		return nil, err
	}
	out := make([]tracker.Project, 0, len(x.st.projects))
	for _, p := range x.st.projects {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b tracker.Project) int { return strings.Compare(a.Key, b.Key) })
	return out, nil
}

func (x *tx) SaveProject(p tracker.Project) error {
	if err := x.begin("SaveProject", p.Key, true); err != nil {
		return err
	}
	x.st.projects[p.Key] = p
	return nil
}

func (x *tx) DeleteProject(key string) error {
	if err := x.begin("DeleteProject", key, true); err != nil {
		return err
	}
	if _, ok := x.st.projects[key]; !ok {
		return fmt.Errorf("project %q: %w", key, tracker.ErrNotFound)
	}
	delete(x.st.projects, key)
	for id, t := range x.st.tasks {
		if t.ProjectKey == key {
			x.removeTask(id)
		}
	}
	return nil
}

func (x *tx) LoadTasks(projectKey string) ([]tracker.Task, error) {
	if err := x.begin("LoadTasks", projectKey, false); err != nil {
		return nil, err
	}
	var out []tracker.Task
	for _, t := range x.st.tasks {
		if t.ProjectKey == projectKey {
			out = append(out, cloneTask(t))
		}
	}
	slices.SortFunc(out, func(a, b tracker.Task) int { return a.Number - b.Number })
	return out, nil
}

func (x *tx) SaveTask(t tracker.Task) error {
	if err := x.begin("SaveTask", t.ID, true); err != nil {
		return err
	}
	if _, ok := x.st.projects[t.ProjectKey]; !ok {
		return fmt.Errorf("task %q: project %q does not exist: %w", t.ID, t.ProjectKey, ErrConstraint)
	}
	for _, other := range x.st.tasks {
		if other.ID != t.ID && other.ProjectKey == t.ProjectKey && other.Number == t.Number {
			return fmt.Errorf("task %q: number %d of project %q is taken by %q: %w",
				t.ID, t.Number, t.ProjectKey, other.ID, ErrConstraint)
		}
	}
	kept := cloneTask(t)
	kept.CreatedAt, kept.UpdatedAt = stored(t.CreatedAt), stored(t.UpdatedAt)
	kept.Comments = x.st.tasks[t.ID].Comments // comments are left alone
	if err := x.checkLinks(kept); err != nil {
		return err
	}
	x.st.tasks[t.ID] = kept
	return nil
}

// checkLinks enforces the links table's keys: every target exists and a (kind, target) pair is stored once.
func (x *tx) checkLinks(t tracker.Task) error {
	check := func(kind tracker.LinkKind, targets ...string) error {
		seen := map[string]bool{}
		for _, target := range targets {
			if _, ok := x.st.tasks[target]; !ok && target != t.ID {
				return fmt.Errorf("task %q: %s link to %q: target does not exist: %w", t.ID, kind, target, ErrConstraint)
			}
			if seen[target] {
				return fmt.Errorf("task %q: duplicate %s link to %q: %w", t.ID, kind, target, ErrConstraint)
			}
			seen[target] = true
		}
		return nil
	}
	var parent []string
	if t.Links.Parent != "" {
		parent = []string{t.Links.Parent}
	}
	if err := check(tracker.LinkParent, parent...); err != nil {
		return err
	}
	if err := check(tracker.LinkBlocks, t.Links.Blocks...); err != nil {
		return err
	}
	return check(tracker.LinkRelated, t.Links.Related...)
}

func (x *tx) DeleteTask(id string) error {
	if err := x.begin("DeleteTask", id, true); err != nil {
		return err
	}
	if _, ok := x.st.tasks[id]; !ok {
		return fmt.Errorf("task %q: %w", id, tracker.ErrNotFound)
	}
	x.removeTask(id)
	return nil
}

// removeTask deletes a task together with its comments (they are part of it) and every link other tasks declare to it,
// like ON DELETE CASCADE.
func (x *tx) removeTask(id string) {
	delete(x.st.tasks, id)
	for otherID, other := range x.st.tasks {
		if other.Links.Parent == id {
			other.Links.Parent = ""
		}
		other.Links.Blocks = slices.DeleteFunc(other.Links.Blocks, func(s string) bool { return s == id })
		other.Links.Related = slices.DeleteFunc(other.Links.Related, func(s string) bool { return s == id })
		x.st.tasks[otherID] = other
	}
}

func (x *tx) AddComment(taskID string, c tracker.Comment) (int64, error) {
	if err := x.begin("AddComment", taskID, true); err != nil {
		return 0, err
	}
	t, ok := x.st.tasks[taskID]
	if !ok {
		return 0, fmt.Errorf("comment on task %q: task does not exist: %w", taskID, ErrConstraint)
	}
	c.CreatedAt, c.UpdatedAt = stored(c.CreatedAt), stored(c.UpdatedAt)
	c.ID = x.st.nextComment
	x.st.nextComment++
	t.Comments = append(t.Comments, c) // IDs only go up, so this stays sorted
	x.st.tasks[taskID] = t
	return c.ID, nil
}

func (x *tx) UpdateComment(c tracker.Comment) error {
	if err := x.begin("UpdateComment", strconv.FormatInt(c.ID, 10), true); err != nil {
		return err
	}
	for id, t := range x.st.tasks {
		for i := range t.Comments {
			if t.Comments[i].ID == c.ID {
				t.Comments[i].Body = c.Body
				t.Comments[i].UpdatedAt = stored(c.UpdatedAt)
				x.st.tasks[id] = t
				return nil
			}
		}
	}
	return fmt.Errorf("comment %d: %w", c.ID, tracker.ErrNotFound)
}

func (x *tx) DeleteComment(id int64) error {
	if err := x.begin("DeleteComment", strconv.FormatInt(id, 10), true); err != nil {
		return err
	}
	for taskID, t := range x.st.tasks {
		for i := range t.Comments {
			if t.Comments[i].ID == id {
				t.Comments = slices.Delete(t.Comments, i, i+1)
				x.st.tasks[taskID] = t
				return nil
			}
		}
	}
	return fmt.Errorf("comment %d: %w", id, tracker.ErrNotFound)
}
