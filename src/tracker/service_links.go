package tracker

import (
	"fmt"
	"slices"
)

// linkEnds checks a link between id and otherID and returns the project's tasks with the indexes of the declaring task
// and the target, as Declared maps them.
func linkEnds(tx Tx, id string, kind LinkKind, otherID string) (tasks []Task, declarer, target int, stored LinkKind, err error) {
	if !kind.Valid() {
		return nil, 0, 0, "", fmt.Errorf("invalid link kind %q: %w", kind, ErrInvalid)
	}
	tasks, i, err := loadTask(tx, id)
	if err != nil {
		return nil, 0, 0, "", err
	}
	if otherID == id {
		return nil, 0, 0, "", fmt.Errorf("task %q cannot link to itself: %w", id, ErrInvalid)
	}
	otherKey, _, err := ParseID(otherID)
	if err != nil {
		return nil, 0, 0, "", err
	}
	if otherKey != tasks[i].ProjectKey {
		return nil, 0, 0, "", fmt.Errorf("task %q cannot link to %q in another project: %w", id, otherID, ErrInvalid)
	}
	j := slices.IndexFunc(tasks, func(t Task) bool { return t.ID == otherID })
	if j < 0 {
		return nil, 0, 0, "", fmt.Errorf("task %q: %w", otherID, ErrNotFound)
	}
	declarerID, stored, _, _ := Declared(id, kind, otherID)
	if declarerID == id {
		return tasks, i, j, stored, nil
	}
	return tasks, j, i, stored, nil
}

func (s *Service) AddLink(id string, kind LinkKind, otherID string) error {
	err := s.store.Update(func(tx Tx) error {
		tasks, di, ti, stored, err := linkEnds(tx, id, kind, otherID)
		if err != nil {
			return err
		}
		decl, target := &tasks[di], &tasks[ti]
		switch stored {
		case LinkParent:
			if decl.Links.Parent == target.ID {
				return nil
			}
			parentOf := func(taskID string) string {
				if k := slices.IndexFunc(tasks, func(o Task) bool { return o.ID == taskID }); k >= 0 {
					return tasks[k].Links.Parent
				}
				return ""
			}
			if WouldCycle(parentOf, decl.ID, target.ID) {
				return fmt.Errorf("%s as parent of %s: %w", target.ID, decl.ID, ErrCycle)
			}
			decl.Links.Parent = target.ID
		case LinkBlocks:
			if slices.Contains(decl.Links.Blocks, target.ID) {
				return nil
			}
			decl.Links.Blocks = append(decl.Links.Blocks, target.ID)
		case LinkRelated:
			// Related is symmetric, so either direction is the same link.
			if slices.Contains(decl.Links.Related, target.ID) || slices.Contains(target.Links.Related, decl.ID) {
				return nil
			}
			decl.Links.Related = append(decl.Links.Related, target.ID)
		}
		return saveTask(tx, *decl)
	})
	if err != nil {
		return fmt.Errorf("add link: %w", err)
	}
	return nil
}

func (s *Service) RemoveLink(id string, kind LinkKind, otherID string) error {
	err := s.store.Update(func(tx Tx) error {
		tasks, di, ti, stored, err := linkEnds(tx, id, kind, otherID)
		if err != nil {
			return err
		}
		decl, target := &tasks[di], &tasks[ti]
		// changed holds the tasks that lost a link and need saving.
		var changed []*Task
		remove := func(from *Task, ids *[]string, drop string) {
			n := len(*ids)
			*ids = slices.DeleteFunc(*ids, func(x string) bool { return x == drop })
			if len(*ids) != n {
				changed = append(changed, from)
			}
		}
		switch stored {
		case LinkParent:
			if decl.Links.Parent == target.ID {
				decl.Links.Parent = ""
				changed = append(changed, decl)
			}
		case LinkBlocks:
			remove(decl, &decl.Links.Blocks, target.ID)
		case LinkRelated:
			// Related is symmetric: either task may declare it, and
			// hand-edited data may have it on both.
			remove(decl, &decl.Links.Related, target.ID)
			remove(target, &target.Links.Related, decl.ID)
		}
		if len(changed) == 0 {
			return fmt.Errorf("no %s link from %q to %q: %w", kind, id, otherID, ErrNotFound)
		}
		for _, c := range changed {
			if err := saveTask(tx, *c); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("remove link: %w", err)
	}
	return nil
}
