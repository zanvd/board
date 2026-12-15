package sqlitestore

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"board/tracker"
)

var t0 = time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)

// testPoll is how often the stores in these tests poll data_version.
const testPoll = 10 * time.Millisecond

func dbPath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "board.db")
}

func openAt(t *testing.T, path string) *Store {
	t.Helper()
	s, err := Open(path, testPoll)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func newStore(t *testing.T) *Store {
	t.Helper()
	return openAt(t, dbPath(t))
}

func task(key string, n int) tracker.Task {
	return tracker.Task{
		ID: tracker.FormatID(key, n), ProjectKey: key, Number: n,
		Summary: "task " + strconv.Itoa(n), Status: tracker.StatusTodo, Rank: n - 1,
		CreatedAt: t0, UpdatedAt: t0,
	}
}

func comment(body string) tracker.Comment {
	return tracker.Comment{Author: "ann", CreatedAt: t0, UpdatedAt: t0, Body: body}
}

func update(t *testing.T, s *Store, fn func(tracker.Tx) error) {
	t.Helper()
	if err := s.Update(fn); err != nil {
		t.Fatal(err)
	}
}

// seed saves project key with tasks 1..n, and sets next_task_number to n+1.
func seed(t *testing.T, s *Store, key string, n int) {
	t.Helper()
	update(t, s, func(tx tracker.Tx) error {
		if err := tx.SaveProject(tracker.Project{Key: key, Name: "Project " + key, NextTaskNumber: n + 1}); err != nil {
			return err
		}
		for i := 1; i <= n; i++ {
			if err := tx.SaveTask(task(key, i)); err != nil {
				return err
			}
		}
		return nil
	})
}

func loadProjects(t *testing.T, s *Store) []tracker.Project {
	t.Helper()
	var out []tracker.Project
	if err := s.View(func(tx tracker.Tx) (err error) {
		out, err = tx.LoadProjects()
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func loadTasks(t *testing.T, s *Store, key string) []tracker.Task {
	t.Helper()
	var out []tracker.Task
	if err := s.View(func(tx tracker.Tx) (err error) {
		out, err = tx.LoadTasks(key)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func exec(t *testing.T, s *Store, query string, args ...any) {
	t.Helper()
	if _, err := s.db.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func count(t *testing.T, s *Store, table string) int {
	t.Helper()
	var n int
	if err := s.db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestOpenRefusesANonPositivePollInterval(t *testing.T) {
	t.Parallel()
	for _, d := range []time.Duration{0, -time.Second} {
		path := dbPath(t)
		if _, err := Open(path, d); !errors.Is(err, tracker.ErrInvalid) {
			t.Errorf("Open(_, %v) = %v, want ErrInvalid", d, err)
		}
		// Refused before anything is created.
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("Open(_, %v) left %s: %v", d, path, err)
		}
	}
}

func TestPathWithSpecialCharacters(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "my data?x=1#frag %20")
	path := filepath.Join(dir, "board.db")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s := openAt(t, path)
	seed(t, s, "PROJ", 1)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database not created at %q", path)
	}
	s.Close()
	if got := loadTasks(t, openAt(t, path), "PROJ"); len(got) != 1 {
		t.Errorf("reopened: %d tasks, want 1", len(got))
	}
}

func TestConnectionPragmas(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	for range 3 {
		conn, err := s.db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var fk, busy, temp int
		var journal string
		for q, dst := range map[string]any{
			"PRAGMA foreign_keys": &fk, "PRAGMA busy_timeout": &busy, "PRAGMA journal_mode": &journal, "PRAGMA temp_store": &temp,
		} {
			if err := conn.QueryRowContext(t.Context(), q).Scan(dst); err != nil {
				t.Fatal(err)
			}
		}
		if fk != 1 || busy != 5000 || journal != "wal" || temp != 2 {
			t.Errorf("foreign_keys=%d busy_timeout=%d journal_mode=%s temp_store=%d; want 1, 5000, wal, 2", fk, busy, journal, temp)
		}
	}
}

func TestUpdateRollsBack(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	seed(t, s, "PROJ", 1)
	boom := errors.New("boom")
	err := s.Update(func(tx tracker.Tx) error {
		if err := tx.SaveProject(tracker.Project{Key: "NEW", Name: "New", NextTaskNumber: 1}); err != nil {
			return err
		}
		tk := task("PROJ", 1)
		tk.Summary = "changed"
		if err := tx.SaveTask(tk); err != nil {
			return err
		}
		if _, err := tx.AddComment("PROJ-1", comment("lost")); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("Update = %v, want boom", err)
	}
	if got := loadProjects(t, s); len(got) != 1 {
		t.Errorf("projects = %+v, want only PROJ", got)
	}
	if got := loadTasks(t, s, "PROJ"); !reflect.DeepEqual(got, []tracker.Task{task("PROJ", 1)}) {
		t.Errorf("tasks = %+v, want unchanged", got)
	}
	var id int64
	update(t, s, func(tx tracker.Tx) (err error) {
		id, err = tx.AddComment("PROJ-1", comment("kept"))
		return err
	})
	if id != 1 {
		t.Errorf("comment ID after rollback = %d, want 1", id)
	}
}

func TestUpdateRollsBackOnPanic(t *testing.T) {
	t.Parallel()
	s := newStore(t)
	seed(t, s, "PROJ", 0)
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("Update did not pass the panic on")
			}
		}()
		_ = s.Update(func(tx tracker.Tx) error {
			if err := tx.SaveTask(task("PROJ", 1)); err != nil {
				return err
			}
			panic("boom")
		})
	}()
	if got := loadTasks(t, s, "PROJ"); got != nil {
		t.Errorf("tasks = %+v, want none", got)
	}
	// The write lock was released: another write goes through at once.
	seed(t, s, "NEXT", 1)
}

func TestDataFolderHoldsOnlyTheDatabaseFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s := openAt(t, filepath.Join(dir, "board.db"))
	seed(t, s, "PROJ", 3)
	update(t, s, func(tx tracker.Tx) error {
		_, err := tx.AddComment("PROJ-1", comment("c"))
		return err
	})
	if err := s.SetSetting("k", "v"); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		switch e.Name() {
		case "board.db", "board.db-wal", "board.db-shm":
		default:
			t.Errorf("unexpected file %q in the data folder", e.Name())
		}
	}
}
