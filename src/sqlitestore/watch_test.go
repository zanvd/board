package sqlitestore

import (
	"context"
	"errors"
	"testing"
	"time"

	"board/tracker"
)

// quiet is how long a test waits to be sure no signal comes (10 polls set in openWatched).
const quiet = 100 * time.Millisecond

// openWatched opens a store that polls every 10ms. The interval is set before any Watch starts, because each Watch
// goroutine reads it.
func openWatched(t *testing.T, path string) *Store {
	t.Helper()
	s := openAt(t, path)
	s.pollInterval = 10 * time.Millisecond
	return s
}

func watch(t *testing.T, s *Store) (<-chan struct{}, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	ch, err := s.Watch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return ch, cancel
}

func expectSignal(t *testing.T, ch <-chan struct{}, after string) {
	t.Helper()
	select {
	case _, ok := <-ch:
		if !ok {
			t.Fatalf("channel closed instead of signalling after %s", after)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("no signal after %s", after)
	}
}

func expectNone(t *testing.T, ch <-chan struct{}, after string) {
	t.Helper()
	select {
	case <-ch:
		t.Fatalf("signal after %s", after)
	case <-time.After(quiet):
	}
}

func TestWatchSignalsCommits(t *testing.T) {
	path := dbPath(t)
	watched, other := openWatched(t, path), openAt(t, path)
	ch, _ := watch(t, watched)
	expectNone(t, ch, "nothing")

	seed(t, other, "PROJ", 1)
	expectSignal(t, ch, "an Update in another store")
	if err := other.SetSetting("k", "v"); err != nil {
		t.Fatal(err)
	}
	expectSignal(t, ch, "SetSetting in another store")

	// The watched store's own writes go through other connections of its pool.
	seed(t, watched, "OWN", 1)
	expectSignal(t, ch, "an Update in the watched store")
}

func TestWatchIgnoresReadsAndRollbacks(t *testing.T) {
	path := dbPath(t)
	watched, other := openWatched(t, path), openAt(t, path)
	seed(t, other, "PROJ", 1)
	ch, _ := watch(t, watched)

	loadTasks(t, other, "PROJ")
	expectNone(t, ch, "a View")

	boom := errors.New("boom")
	if err := other.Update(func(tx tracker.Tx) error {
		if err := tx.SaveTask(task("PROJ", 2)); err != nil {
			return err
		}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("Update = %v, want boom", err)
	}
	expectNone(t, ch, "a rolled-back Update")
}

func TestWatchMergesSignals(t *testing.T) {
	path := dbPath(t)
	watched, other := openAt(t, path), openAt(t, path)
	ticks := make(chan time.Time)
	ch, err := watched.watchTicks(t.Context(), ticks)
	if err != nil {
		t.Fatal(err)
	}
	// The second tick is taken only once the watcher is back from the first poll, so the poll is done.
	poll := func() { ticks <- time.Time{}; ticks <- time.Time{} }

	for _, v := range []string{"1", "2", "3"} {
		if err := other.SetSetting("k", v); err != nil {
			t.Fatal(err)
		}
		poll()
	}
	expectSignal(t, ch, "three commits")
	poll()
	select {
	case <-ch:
		t.Fatal("second signal for commits seen before the first was read")
	default:
	}
}

func TestWatchersAreIndependent(t *testing.T) {
	path := dbPath(t)
	watched, other := openWatched(t, path), openAt(t, path)
	first, _ := watch(t, watched)
	second, _ := watch(t, watched)

	seed(t, other, "PROJ", 1)
	expectSignal(t, first, "a commit (first watcher)")
	expectSignal(t, second, "a commit (second watcher)")
}

func TestWatchClosesOnCancel(t *testing.T) {
	ch, cancel := watch(t, openWatched(t, dbPath(t)))
	cancel()
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("signal instead of close after cancel")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("channel not closed after cancel")
	}
}

func TestWatchFailsToStart(t *testing.T) {
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	if ch, err := newStore(t).Watch(cancelled); err == nil || ch != nil {
		t.Errorf("Watch with a cancelled context = %v, %v; want an error", ch, err)
	}

	closed := newStore(t)
	closed.Close()
	if ch, err := closed.Watch(t.Context()); err == nil || ch != nil {
		t.Errorf("Watch on a closed store = %v, %v; want an error", ch, err)
	}
}
