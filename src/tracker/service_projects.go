package tracker

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

type ProjectSummary struct {
	Project Project
	Counts  map[Status]int
}

func (s *Service) ListProjects() ([]ProjectSummary, error) {
	var out []ProjectSummary
	err := s.store.View(func(tx Tx) error {
		projects, err := tx.LoadProjects()
		if err != nil {
			return err
		}
		slices.SortFunc(projects, func(a, b Project) int { return strings.Compare(a.Key, b.Key) })
		out = make([]ProjectSummary, 0, len(projects))
		for _, p := range projects {
			sum, err := summarize(tx, p)
			if err != nil {
				return err
			}
			out = append(out, sum)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	return out, nil
}

func (s *Service) Project(key string) (ProjectSummary, error) {
	var out ProjectSummary
	err := s.store.View(func(tx Tx) error {
		p, err := loadProject(tx, key)
		if err != nil {
			return err
		}
		out, err = summarize(tx, p)
		return err
	})
	if err != nil {
		return ProjectSummary{}, fmt.Errorf("load project: %w", err)
	}
	return out, nil
}

// summarize counts project's tasks per status. Every status has a count, even if it is 0.
func summarize(tx Tx, p Project) (ProjectSummary, error) {
	tasks, err := tx.LoadTasks(p.Key)
	if err != nil {
		return ProjectSummary{}, err
	}
	counts := make(map[Status]int, len(Statuses))
	for _, st := range Statuses {
		counts[st] = 0
	}
	for _, t := range tasks {
		counts[t.Status]++
	}
	return ProjectSummary{Project: p, Counts: counts}, nil
}

func (s *Service) CreateProject(key, name string) (Project, error) {
	p := Project{Key: key, Name: strings.TrimSpace(name), NextTaskNumber: 1}
	err := s.store.Update(func(tx Tx) error {
		if err := p.Validate(); err != nil {
			return err
		}
		_, err := loadProject(tx, key)
		switch {
		case err == nil:
			return fmt.Errorf("project %q: %w", key, ErrExists)
		case !errors.Is(err, ErrNotFound):
			return err
		}
		return saveProject(tx, p)
	})
	if err != nil {
		return Project{}, fmt.Errorf("create project: %w", err)
	}
	return p, nil
}

func (s *Service) RenameProject(key, name string) error {
	err := s.store.Update(func(tx Tx) error {
		p, err := loadProject(tx, key)
		if err != nil {
			return err
		}
		p.Name = strings.TrimSpace(name)
		return saveProject(tx, p)
	})
	if err != nil {
		return fmt.Errorf("rename project: %w", err)
	}
	return nil
}

func (s *Service) DeleteProject(key string) error {
	err := s.store.Update(func(tx Tx) error {
		if _, err := loadProject(tx, key); err != nil {
			return err
		}
		return tx.DeleteProject(key)
	})
	if err != nil {
		return fmt.Errorf("delete project: %w", err)
	}
	return nil
}
