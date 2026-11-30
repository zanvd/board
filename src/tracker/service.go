package tracker

import (
	"fmt"
	"slices"
	"time"
)

type Clock interface {
	Now() time.Time
}

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

type Service struct {
	store Store
	clock Clock
}

func NewService(store Store, clock Clock) *Service {
	return &Service{store: store, clock: clock}
}

func (s *Service) timestamp() time.Time {
	return s.clock.Now().UTC().Round(0)
}

func loadProject(tx Tx, key string) (Project, error) {
	projects, err := tx.LoadProjects()
	if err != nil {
		return Project{}, err
	}
	for _, p := range projects {
		if p.Key == key {
			return p, nil
		}
	}
	return Project{}, fmt.Errorf("project %q: %w", key, ErrNotFound)
}

func loadTask(tx Tx, id string) ([]Task, int, error) {
	key, _, err := ParseID(id)
	if err != nil {
		return nil, 0, err
	}
	tasks, err := tx.LoadTasks(key)
	if err != nil {
		return nil, 0, err
	}
	i := slices.IndexFunc(tasks, func(t Task) bool { return t.ID == id })
	if i < 0 {
		return nil, 0, fmt.Errorf("task %q: %w", id, ErrNotFound)
	}
	return tasks, i, nil
}

func saveProject(tx Tx, p Project) error {
	if err := p.Validate(); err != nil {
		return fmt.Errorf("project %q: %w", p.Key, err)
	}
	return tx.SaveProject(p)
}

func saveTask(tx Tx, t Task) error {
	if err := t.Validate(); err != nil {
		return fmt.Errorf("task %q: %w", t.ID, err)
	}
	return tx.SaveTask(t)
}

func saveTasks(tx Tx, tasks []Task, changed []int) error {
	for _, i := range changed {
		if err := saveTask(tx, tasks[i]); err != nil {
			return err
		}
	}
	return nil
}
