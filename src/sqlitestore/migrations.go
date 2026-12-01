package sqlitestore

import (
	"context"
	"database/sql"
	"fmt"
)

// migrations[i] upgrades the schema from version i to i+1.
// The list is append-only: never edit, reorder or remove a released step.
var migrations = []string{
	// v1: initial schema.
	`
CREATE TABLE projects (
  key              TEXT PRIMARY KEY,
  name             TEXT NOT NULL,
  next_task_number INTEGER NOT NULL
);

CREATE TABLE tasks (
  id          TEXT PRIMARY KEY,
  project_key TEXT NOT NULL REFERENCES projects(key) ON DELETE CASCADE,
  number      INTEGER NOT NULL,
  summary     TEXT NOT NULL,
  description TEXT NOT NULL,
  status      TEXT NOT NULL,
  rank        INTEGER NOT NULL,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL,
  UNIQUE (project_key, number)
);

CREATE TABLE links (
  task_id   TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  kind      TEXT NOT NULL,
  target_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  PRIMARY KEY (task_id, kind, target_id)
);

CREATE TABLE comments (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id    TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  author     TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  body       TEXT NOT NULL
);

CREATE INDEX comments_task_id ON comments(task_id);

CREATE TABLE settings (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
`,
}

// migrate brings the database on conn up to len(steps).
//
// Foreign keys are turned off for the whole run, because a step that rebuilds a table (create, copy, drop, rename)
// would otherwise cascade the drop into the dependent tables, and the pragma has no effect inside a transaction.
// PRAGMA foreign_key_check runs before the commit instead, as in SQLite's documented procedure.
// The version is written in the same transaction as the steps, so a failed step leaves both unchanged.
func migrate(ctx context.Context, conn *sql.Conn, steps []string) (err error) {
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		return fmt.Errorf("turn foreign keys off: %w", err)
	}
	defer func() {
		if _, ferr := conn.ExecContext(ctx, "PRAGMA foreign_keys = ON"); ferr != nil && err == nil {
			err = fmt.Errorf("turn foreign keys back on: %w", ferr)
		}
	}()

	return inImmediate(ctx, conn, func() error {
		var current int
		if err := conn.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
			return fmt.Errorf("read schema version: %w", err)
		}
		if current > len(steps) {
			return fmt.Errorf("schema v%d is newer than this build (v%d); pull and rebuild", current, len(steps))
		}
		if current == len(steps) {
			return nil
		}
		for i := current; i < len(steps); i++ {
			if _, err := conn.ExecContext(ctx, steps[i]); err != nil {
				return fmt.Errorf("migrate schema v%d to v%d: %w", i, i+1, err)
			}
		}
		if err := foreignKeyCheck(ctx, conn); err != nil {
			return fmt.Errorf("migrate schema v%d to v%d: %w", current, len(steps), err)
		}
		// PRAGMA takes no bound parameters, so the number is formatted in.
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", len(steps))); err != nil {
			return fmt.Errorf("write schema version: %w", err)
		}
		return nil
	})
}

func foreignKeyCheck(ctx context.Context, conn *sql.Conn) error {
	rows, err := conn.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("foreign key check: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		var table, parent string
		var rowid sql.NullInt64
		var fkid int
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return fmt.Errorf("foreign key check: %w", err)
		}
		return fmt.Errorf("foreign key check: %s row %d has no matching row in %s", table, rowid.Int64, parent)
	}
	return rows.Err()
}
