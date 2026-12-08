package tracker_test

import (
	"testing"

	"board/tracker"
)

func TestFailedOperationLeavesNoPartialChange(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   string // the store call that fails
		nth  int    // which call of op fails, from 1
		run  func(*tracker.Service) error
	}{
		{"CreateTask after the counter is saved", "SaveTask", 1, func(s *tracker.Service) error {
			_, err := s.CreateTask("PROJ", tracker.NewTask{Summary: "new", Status: todo})
			return err
		}},
		{"MoveTask on its second save", "SaveTask", 2, func(s *tracker.Service) error {
			return s.MoveTask("PROJ-1", done, 0)
		}},
		{"PatchTask with a status change on its second save", "SaveTask", 2, func(s *tracker.Service) error {
			d, err := s.Task("PROJ-1")
			if err != nil {
				return err
			}
			_, err = s.PatchTask("PROJ-1", tracker.TaskPatch{Summary: new("x"), Status: new(done), BaseUpdatedAt: d.Task.UpdatedAt})
			return err
		}},
		{"DeleteTask after cleaning up the others", "DeleteTask", 1, func(s *tracker.Service) error {
			return s.DeleteTask("PROJ-1")
		}},
		{"DeleteTask on its second save", "SaveTask", 2, func(s *tracker.Service) error {
			return s.DeleteTask("PROJ-1")
		}},
		{"AddLink", "SaveTask", 1, func(s *tracker.Service) error {
			return s.AddLink("PROJ-3", child, "PROJ-4")
		}},
		{"RemoveLink of a related link stored on both tasks", "SaveTask", 2, func(s *tracker.Service) error {
			return s.RemoveLink("PROJ-1", related, "PROJ-4")
		}},
		{"AddComment", "AddComment", 1, func(s *tracker.Service) error {
			_, err := s.AddComment("PROJ-1", "ann", "body")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			e.project("PROJ")
			e.tasks("PROJ", 3, todo)
			e.tasks("PROJ", 2, done)
			e.link("PROJ-2", parent, "PROJ-1")
			e.link("PROJ-1", blocks, "PROJ-3")
			e.link("PROJ-4", related, "PROJ-1")
			err := e.store.Update(func(tx tracker.Tx) error {
				tasks, err := tx.LoadTasks("PROJ")
				if err != nil {
					return err
				}
				tasks[0].Links.Related = []string{"PROJ-4"}
				return tx.SaveTask(tasks[0])
			})
			if err != nil {
				t.Fatal(err)
			}
			before := e.snapshot()

			e.failNth(tc.op, tc.nth)
			wantErr(t, tc.run(e.svc), errInjected)
			e.store.FailOn(nil)
			equal(t, "store", e.snapshot(), before)

			if err := tc.run(e.svc); err != nil {
				t.Fatalf("retry: %v", err)
			}
		})
	}
}
