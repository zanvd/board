package tracker

import (
	"fmt"
	"slices"
)

func checkLinkKind(kind LinkKind) error {
	if !kind.Valid() {
		return fmt.Errorf("invalid link kind %q: %w", kind, ErrInvalid)
	}
	return nil
}

// loadForLink checks kind, then loads the project of task id.
func loadForLink(tx Tx, id string, kind LinkKind) ([]Task, int, error) {
	if err := checkLinkKind(kind); err != nil {
		return nil, 0, err
	}
	return loadTask(tx, id)
}

// linkEnds checks a link "tasks[i] kind otherID" within the project's tasks, and returns the indexes of the declaring
// task and the target, as Declared maps them.
func linkEnds(tasks []Task, i int, kind LinkKind, otherID string) (declarer, target int, stored LinkKind, err error) {
	if err := checkLinkKind(kind); err != nil {
		return 0, 0, "", err
	}
	id := tasks[i].ID
	if otherID == id {
		return 0, 0, "", fmt.Errorf("task %q cannot link to itself: %w", id, ErrInvalid)
	}
	otherKey, _, err := ParseID(otherID)
	if err != nil {
		return 0, 0, "", err
	}
	if otherKey != tasks[i].ProjectKey {
		return 0, 0, "", fmt.Errorf("task %q cannot link to %q in another project: %w", id, otherID, ErrInvalid)
	}
	j := slices.IndexFunc(tasks, func(t Task) bool { return t.ID == otherID })
	if j < 0 {
		return 0, 0, "", fmt.Errorf("task %q: %w", otherID, ErrNotFound)
	}
	declarerID, stored, _, _ := Declared(id, kind, otherID)
	if declarerID == id {
		return i, j, stored, nil
	}
	return j, i, stored, nil
}

// addLink applies the rules for adding the link "tasks[i] kind otherID" to the project's loaded tasks. It saves
// nothing: declarer is the index of the task that stores the link, and added is false if it was already there.
func addLink(tasks []Task, i int, kind LinkKind, otherID string) (declarer int, added bool, err error) {
	di, ti, stored, err := linkEnds(tasks, i, kind, otherID)
	if err != nil {
		return 0, false, err
	}
	decl, target := &tasks[di], &tasks[ti]
	switch stored {
	case LinkParent:
		if decl.Links.Parent == target.ID {
			return di, false, nil
		}
		parentOf := func(taskID string) string {
			if k := slices.IndexFunc(tasks, func(o Task) bool { return o.ID == taskID }); k >= 0 {
				return tasks[k].Links.Parent
			}
			return ""
		}
		if err := CheckParentCycle(parentOf, decl.ID, target.ID); err != nil {
			return 0, false, err
		}
		decl.Links.Parent = target.ID
	case LinkBlocks:
		if slices.Contains(decl.Links.Blocks, target.ID) {
			return di, false, nil
		}
		decl.Links.Blocks = append(decl.Links.Blocks, target.ID)
	case LinkRelated:
		// Related is symmetric, so either direction is the same link.
		if slices.Contains(decl.Links.Related, target.ID) || slices.Contains(target.Links.Related, decl.ID) {
			return di, false, nil
		}
		decl.Links.Related = append(decl.Links.Related, target.ID)
	}
	return di, true, nil
}

func (s *Service) AddLink(id string, kind LinkKind, otherID string) error {
	err := s.store.Update(func(tx Tx) error {
		tasks, i, err := loadForLink(tx, id, kind)
		if err != nil {
			return err
		}
		declarer, added, err := addLink(tasks, i, kind, otherID)
		if err != nil || !added {
			return err
		}
		return saveTask(tx, tasks[declarer])
	})
	if err != nil {
		return fmt.Errorf("add link: %w", err)
	}
	return nil
}

func (s *Service) RemoveLink(id string, kind LinkKind, otherID string) error {
	err := s.store.Update(func(tx Tx) error {
		tasks, i, err := loadForLink(tx, id, kind)
		if err != nil {
			return err
		}
		di, ti, stored, err := linkEnds(tasks, i, kind, otherID)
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
