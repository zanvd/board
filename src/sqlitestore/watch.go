package sqlitestore

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// Watch reports commits made to the database by other connections: another terminal, or this process's own writes.
// SQLite has no change notifications across processes, so Watch polls PRAGMA data_version, which changes when
// another connection commits.
//
// The channel has a buffer of 1 and sends never block, so signals that arrive while the reader is busy merge into one.
// It is closed when ctx is cancelled or a poll fails.
func (s *Store) Watch(ctx context.Context) (<-chan struct{}, error) {
	return s.watchTicks(ctx, time.NewTicker(s.pollInterval).C)
}

// watchTicks polls once per value received from ticks, so a test can run each poll by hand.
func (s *Store) watchTicks(ctx context.Context, ticks <-chan time.Time) (<-chan struct{}, error) {
	// data_version is per connection, so Watch keeps one for as long as it runs, and never writes on it.
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("watch: %w", err)
	}
	last, err := dataVersion(ctx, conn)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("watch: %w", err)
	}

	ch := make(chan struct{}, 1)
	go func() {
		defer close(ch)
		defer conn.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticks:
			}
			v, err := dataVersion(ctx, conn)
			if err != nil {
				return
			}
			if v != last {
				last = v
				select {
				case ch <- struct{}{}:
				default:
				}
			}
		}
	}()
	return ch, nil
}

func dataVersion(ctx context.Context, conn *sql.Conn) (int64, error) {
	var v int64
	if err := conn.QueryRowContext(ctx, "PRAGMA data_version").Scan(&v); err != nil {
		return 0, fmt.Errorf("read data_version: %w", err)
	}
	return v, nil
}
