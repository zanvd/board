package tracker_test

import (
	"errors"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"board/tracker"
	"board/tracker/trackertest"
)

var start = time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)

type env struct {
	t     *testing.T
	svc   *tracker.Service
	store *trackertest.Store
	clock *trackertest.Clock
}

func newEnv(t *testing.T) *env {
	t.Helper()
	store := trackertest.NewStore()
	clock := trackertest.NewClock(start)
	svc := tracker.NewService(store, clock)
	return &env{t: t, svc: svc, store: store, clock: clock}
}

func (e *env) project(key string) {
	e.t.Helper()
	if _, err := e.svc.CreateProject(key, "Project "+key); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) task(key, summary string, status tracker.Status) tracker.Task {
	e.t.Helper()
	d, err := e.svc.CreateTask(key, tracker.NewTask{Summary: summary, Status: status})
	if err != nil {
		e.t.Fatal(err)
	}
	return d.Task
}

func (e *env) tasks(key string, n int, status tracker.Status) {
	e.t.Helper()
	for range n {
		e.task(key, "a task", status)
	}
}

func (e *env) detail(id string) tracker.TaskDetail {
	e.t.Helper()
	d, err := e.svc.Task(id)
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

func (e *env) board(key string) tracker.Board {
	e.t.Helper()
	b, err := e.svc.Board(key)
	if err != nil {
		e.t.Fatal(err)
	}
	return b
}

func (e *env) columns(key string) map[tracker.Status][]string {
	e.t.Helper()
	out := map[tracker.Status][]string{}
	for _, col := range e.board(key).Columns {
		for rank, t := range col.Tasks {
			if t.Rank != rank {
				e.t.Errorf("%s in %s has rank %d, want %d", t.ID, col.Status, t.Rank, rank)
			}
			if t.Status != col.Status {
				e.t.Errorf("%s has status %s but is in column %s", t.ID, t.Status, col.Status)
			}
			out[col.Status] = append(out[col.Status], t.ID)
		}
	}
	return out
}

type stored struct {
	projects []tracker.Project
	tasks    map[string][]tracker.Task
}

func (e *env) snapshot() stored {
	e.t.Helper()
	s := stored{tasks: map[string][]tracker.Task{}}
	err := e.store.View(func(tx tracker.Tx) error {
		var err error
		if s.projects, err = tx.LoadProjects(); err != nil {
			return err
		}
		for _, p := range s.projects {
			if s.tasks[p.Key], err = tx.LoadTasks(p.Key); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return s
}

// recordWrites counts the store's write calls. The result lists each write as "op arg", in call order.
func (e *env) recordWrites() func() []string {
	var mu sync.Mutex
	var calls []string
	e.store.FailOn(func(op, arg string) error {
		switch op {
		case "LoadProjects", "LoadTasks":
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, op+" "+arg)
		return nil
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(calls)
	}
}

var errInjected = errors.New("injected failure")

func (e *env) failNth(op string, n int) {
	var mu sync.Mutex
	seen := 0
	e.store.FailOn(func(gotOp, _ string) error {
		if gotOp != op {
			return nil
		}
		mu.Lock()
		defer mu.Unlock()
		seen++
		if seen == n {
			return errInjected
		}
		return nil
	})
}

func wantErr(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("got error %v, want %v", err, target)
	}
}

func equal[T any](t *testing.T, what string, got, want T) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// wrappedStore runs every transaction of a store through wrap, so a test can change what a Tx returns
// or see what it's given.
type wrappedStore struct {
	tracker.Store
	wrap func(tracker.Tx) tracker.Tx
}

func (w wrappedStore) View(fn func(tracker.Tx) error) error {
	return w.Store.View(func(tx tracker.Tx) error { return fn(w.wrap(tx)) })
}

func (w wrappedStore) Update(fn func(tracker.Tx) error) error {
	return w.Store.Update(func(tx tracker.Tx) error { return fn(w.wrap(tx)) })
}

// serviceOn returns a second service on e's store and clock, with every Tx wrapped.
func (e *env) serviceOn(wrap func(tracker.Tx) tracker.Tx) *tracker.Service {
	return tracker.NewService(wrappedStore{e.store, wrap}, e.clock)
}
