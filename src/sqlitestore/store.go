package sqlitestore

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"sync"
	"time"

	"board/tracker"

	"modernc.org/sqlite" // also registers the "sqlite" driver
	sqlite3 "modernc.org/sqlite/lib"
)

// busyTimeout is how long a connection waits for a lock another connection holds.
const busyTimeout = 5 * time.Second

// ErrReadOnly is returned by every write made inside Store.View.
var ErrReadOnly = errors.New("write in a read-only transaction")

var _ tracker.Store = (*Store)(nil)

// Store is a tracker.Store on one SQLite file. It is safe for concurrent use, and several Stores,
// in one process or several, can share the same file.
type Store struct {
	db *sql.DB
	// writeMu queues this process's writers, so only writers from other processes wait on SQLite's busy timeout.
	// SQLite allows a single writer in any case.
	writeMu sync.Mutex
	// pollInterval is how often Watch reads data_version. Set once by Open.
	pollInterval time.Duration
}

// Open opens the database at path, creating it if it's missing, and migrates it to the latest schema.
func Open(path string, pollInterval time.Duration) (*Store, error) {
	return open(path, pollInterval, migrations)
}

func open(path string, pollInterval time.Duration, steps []string) (*Store, error) {
	if pollInterval <= 0 {
		return nil, fmt.Errorf("open database %s: poll interval %v is not positive: %w",
			path, pollInterval, tracker.ErrInvalid)
	}
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	s := &Store{db: db, pollInterval: pollInterval}
	if err := s.migrate(steps); err != nil {
		db.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return s, nil
}

// dsn builds a file: URI with the connection pragmas, so every connection in the pool gets them.
// The path is escaped, so a folder whose name has spaces, '?' or '#' still works.
//
// temp_store(memory) keeps SQLite's temporary files (sorts, statement journals, transient indexes) in memory.
func dsn(path string) string {
	u := url.URL{Scheme: "file", Path: path, OmitHost: true}
	q := url.Values{}
	q.Add("_pragma", fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()))
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "temp_store(memory)")
	u.RawQuery = q.Encode()
	return u.String()
}

// Close closes the database. Cancel any Watch context first.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate(steps []string) error {
	ctx := context.Background()
	conn, err := firstConn(ctx, s.db)
	if err != nil {
		return err
	}
	defer conn.Close()
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := migrate(ctx, conn, steps); err != nil {
		// The connection may still have foreign keys off; never hand it back to the pool.
		discard(conn)
		return err
	}
	return nil
}

// firstConn gets the connection that migrates.
//
// On a new file, the journal_mode(WAL) pragma in the DSN converts the file, which takes a write lock. When two
// connections convert at the same moment, SQLite returns SQLITE_BUSY at once instead of waiting, because waiting
// could deadlock, so busy_timeout doesn't cover it. Retry for as long as busy_timeout would wait.
// Once the file is in WAL mode, the pragma only reads it, so later connections don't need this.
func firstConn(ctx context.Context, db *sql.DB) (*sql.Conn, error) {
	deadline := time.Now().Add(busyTimeout)
	for {
		conn, err := db.Conn(ctx)
		if err == nil || !isBusy(err) || time.Now().After(deadline) {
			return conn, err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func isBusy(err error) bool {
	var e *sqlite.Error
	return errors.As(err, &e) && e.Code()&0xff == sqlite3.SQLITE_BUSY
}

func (s *Store) View(fn func(tracker.Tx) error) error {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return fmt.Errorf("begin read transaction: %w", err)
	}
	defer tx.Rollback() // nothing to commit
	return fn(&storeTx{ctx: ctx, q: tx, readOnly: true})
}

func (s *Store) Update(fn func(tracker.Tx) error) error {
	return s.write(func(ctx context.Context, conn *sql.Conn) error {
		return fn(&storeTx{ctx: ctx, q: conn})
	})
}

func (s *Store) write(fn func(context.Context, *sql.Conn) error) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("get connection: %w", err)
	}
	defer conn.Close()
	return inImmediate(ctx, conn, func() error { return fn(ctx, conn) })
}

func inImmediate(ctx context.Context, conn *sql.Conn, fn func() error) (err error) {
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return fmt.Errorf("begin write transaction: %w", err)
	}
	done := false
	defer func() {
		if done {
			return
		}
		if _, rerr := conn.ExecContext(ctx, "ROLLBACK"); rerr != nil {
			discard(conn)
		}
	}()
	if err := fn(); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	done = true
	return nil
}

// discard closes conn's driver connection instead of returning it to the pool.
func discard(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
}
