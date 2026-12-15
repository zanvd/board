package sqlitestore

import (
	"database/sql"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"board/tracker"
)

func openSteps(t *testing.T, path string, steps []string) *Store {
	t.Helper()
	s, err := open(path, testPoll, steps)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func userVersion(t *testing.T, s *Store) int {
	t.Helper()
	var v int
	if err := s.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func schema(t *testing.T, s *Store) []string {
	t.Helper()
	rows, err := s.db.Query(`SELECT type || ' ' || name || ': ' || coalesce(sql, '') FROM sqlite_schema ORDER BY type, name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFirstOpenCreatesLatestSchema(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	s := openAt(t, path)
	if v := userVersion(t, s); v != len(migrations) {
		t.Errorf("user_version = %d, want %d", v, len(migrations))
	}
	got := schema(t, s)
	for _, want := range []string{"table projects", "table tasks", "table links", "table comments", "table settings", "index comments_task_id"} {
		if !slices.ContainsFunc(got, func(line string) bool { return strings.HasPrefix(line, want+":") }) {
			t.Errorf("schema has no %s:\n%s", want, strings.Join(got, "\n"))
		}
	}
	seed(t, s, "PROJ", 2)
	s.Close()

	// Reopening is a no-op: same version, same schema, same rows.
	s = openAt(t, path)
	if v := userVersion(t, s); v != len(migrations) {
		t.Errorf("reopened user_version = %d, want %d", v, len(migrations))
	}
	if again := schema(t, s); !reflect.DeepEqual(again, got) {
		t.Errorf("reopened schema =\n%s\nwant\n%s", strings.Join(again, "\n"), strings.Join(got, "\n"))
	}
	if n := len(loadTasks(t, s, "PROJ")); n != 2 {
		t.Errorf("reopened: %d tasks, want 2", n)
	}
}

func TestOlderDatabaseMigrates(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	s := openSteps(t, path, migrations[:1])
	seed(t, s, "PROJ", 2)
	update(t, s, func(tx tracker.Tx) error {
		tk := task("PROJ", 1)
		tk.Links.Blocks = []string{"PROJ-2"}
		if err := tx.SaveTask(tk); err != nil {
			return err
		}
		_, err := tx.AddComment("PROJ-1", comment("kept"))
		return err
	})
	before := loadTasks(t, s, "PROJ")
	s.Close()

	// A made-up v2 step that rebuilds a table, the hard case: with foreign keys on, dropping the old tasks table
	// would cascade into links and comments.
	v2 := `
CREATE TABLE tasks_new (
  id          TEXT PRIMARY KEY,
  project_key TEXT NOT NULL REFERENCES projects(key) ON DELETE CASCADE,
  number      INTEGER NOT NULL,
  summary     TEXT NOT NULL,
  description TEXT NOT NULL,
  status      TEXT NOT NULL,
  rank        INTEGER NOT NULL,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL,
  estimate    INTEGER NOT NULL DEFAULT 0,
  UNIQUE (project_key, number)
);
INSERT INTO tasks_new (id, project_key, number, summary, description, status, rank, created_at, updated_at)
  SELECT id, project_key, number, summary, description, status, rank, created_at, updated_at FROM tasks;
DROP TABLE tasks;
ALTER TABLE tasks_new RENAME TO tasks;
`
	s = openSteps(t, path, slices.Concat(migrations[:1], []string{v2}))
	if v := userVersion(t, s); v != 2 {
		t.Errorf("user_version = %d, want 2", v)
	}
	if got := loadTasks(t, s, "PROJ"); !reflect.DeepEqual(got, before) {
		t.Errorf("tasks after migration =\n%+v\nwant\n%+v", got, before)
	}
	var estimate int
	if err := s.db.QueryRow(`SELECT estimate FROM tasks WHERE id = 'PROJ-1'`).Scan(&estimate); err != nil {
		t.Errorf("new column: %v", err)
	}
	var fk int
	if err := s.db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Errorf("foreign_keys after migration = %d, %v; want 1", fk, err)
	}
}

func TestNewerDatabaseIsRefused(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	s := openSteps(t, path, slices.Concat(migrations, []string{`CREATE TABLE later (x)`}))
	s.Close()

	_, err := Open(path, testPoll)
	want := fmt.Sprintf("schema v%d is newer than this build (v%d); pull and rebuild", len(migrations)+1, len(migrations))
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("Open = %v, want an error containing %q", err, want)
	}
	s = openSteps(t, path, slices.Concat(migrations, []string{`CREATE TABLE later (x)`}))
	if v := userVersion(t, s); v != len(migrations)+1 {
		t.Errorf("user_version = %d, want %d", v, len(migrations)+1)
	}
}

func TestFailingStepChangesNothing(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	s := openAt(t, path)
	seed(t, s, "PROJ", 1)
	before := schema(t, s)
	s.Close()

	steps := slices.Concat(migrations, []string{`CREATE TABLE extra (x); ALTER TABLE projects ADD COLUMN; `})
	if _, err := open(path, testPoll, steps); err == nil {
		t.Fatal("open with a broken step succeeded")
	} else if want := fmt.Sprintf("migrate schema v%d to v%d", len(migrations), len(migrations)+1); !strings.Contains(err.Error(), want) {
		t.Errorf("error %q does not name the step (%q)", err, want)
	}

	s = openAt(t, path)
	if v := userVersion(t, s); v != len(migrations) {
		t.Errorf("user_version = %d, want %d", v, len(migrations))
	}
	if after := schema(t, s); !reflect.DeepEqual(after, before) {
		t.Errorf("schema changed:\n%s", strings.Join(after, "\n"))
	}
	if n := len(loadTasks(t, s, "PROJ")); n != 1 {
		t.Errorf("%d tasks, want 1", n)
	}
}

func TestStepBreakingForeignKeysFails(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	s := openAt(t, path)
	seed(t, s, "PROJ", 1)
	s.Close()

	steps := slices.Concat(migrations, []string{`DELETE FROM projects`})
	_, err := open(path, testPoll, steps)
	if err == nil || !strings.Contains(err.Error(), "tasks row 1 has no matching row in projects") {
		t.Fatalf("open = %v, want a foreign key error", err)
	}
	s = openAt(t, path)
	if n := len(loadProjects(t, s)); n != 1 {
		t.Errorf("%d projects, want 1", n)
	}
}

func TestConcurrentOpenMigratesOnce(t *testing.T) {
	t.Parallel()
	path := dbPath(t)
	errs := make(chan error, 4)
	stores := make(chan *Store, 4)
	for range 4 {
		go func() {
			s, err := Open(path, testPoll)
			errs <- err
			stores <- s
		}()
	}
	for range 4 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
		if s := <-stores; s != nil {
			defer s.Close()
		}
	}
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != len(migrations) {
		t.Errorf("user_version = %d, %v; want %d", v, err, len(migrations))
	}
}
