package sqlitestore

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"board/tracker"
)

func TestConcurrentCreateTask(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	a, b := openAt(t, path), openAt(t, path)
	svcA := tracker.NewService(a, tracker.SystemClock{})
	svcB := tracker.NewService(b, tracker.SystemClock{})
	if _, err := svcA.CreateProject("PROJ", "Project"); err != nil {
		t.Fatal(err)
	}

	const perStore = 50
	var wg sync.WaitGroup
	ids := make(chan string, 2*perStore)
	errs := make(chan error, 2*perStore)
	for _, svc := range []*tracker.Service{svcA, svcB} {
		for i := range perStore {
			wg.Go(func() {
				tk, err := svc.CreateTask("PROJ", tracker.NewTask{Summary: fmt.Sprintf("task %d", i), Status: tracker.StatusTodo})
				if err != nil {
					errs <- err
					return
				}
				ids <- tk.Task.ID
			})
		}
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Error(err)
	}

	seen := map[string]bool{}
	for id := range ids {
		if seen[id] {
			t.Errorf("ID %s handed out twice", id)
		}
		seen[id] = true
	}
	if len(seen) != 2*perStore {
		t.Errorf("%d distinct IDs, want %d", len(seen), 2*perStore)
	}

	// Nothing was lost, and the column's ranks are still 0..n-1 (seen from the other store).
	board, err := svcB.Board("PROJ")
	if err != nil {
		t.Fatal(err)
	}
	todo := board.Columns[0].Tasks
	if len(todo) != 2*perStore {
		t.Fatalf("board has %d tasks, want %d", len(todo), 2*perStore)
	}
	var stored []tracker.Task
	if err := b.View(func(tx tracker.Tx) (err error) {
		stored, err = tx.LoadTasks("PROJ")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	ranks := make([]int, 0, len(stored))
	for _, tk := range stored {
		if !seen[tk.ID] {
			t.Errorf("stored task %s was never returned", tk.ID)
		}
		ranks = append(ranks, tk.Rank)
	}
	slices.Sort(ranks)
	for i, r := range ranks {
		if r != i {
			t.Fatalf("ranks = %v, want 0..%d", ranks, len(ranks)-1)
		}
	}
}
