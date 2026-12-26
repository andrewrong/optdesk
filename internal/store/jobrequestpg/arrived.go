package jobrequestpg

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Arrived blocks until a request may have been posted or withdrawn (docs/design/scheduler.md). The first call, and the
// first after an error, returns as soon as it listens: what was posted before is to be read. It is not safe for
// concurrent calls. The connection is closed when ctx ends it.
func (s *Store) Arrived(ctx context.Context) error {
	if s.listener == nil {
		conn, err := pgx.ConnectConfig(ctx, s.pool.Config().ConnConfig)
		if err != nil {
			return fmt.Errorf("jobrequestpg: listen: %w", err)
		}
		if _, err := conn.Exec(ctx, "LISTEN "+requestChannel); err != nil {
			_ = conn.Close(context.WithoutCancel(ctx))
			return fmt.Errorf("jobrequestpg: listen: %w", err)
		}
		s.listener = conn
		return nil
	}
	if _, err := s.listener.WaitForNotification(ctx); err != nil {
		_ = s.listener.Close(context.WithoutCancel(ctx))
		s.listener = nil
		return fmt.Errorf("jobrequestpg: wait: %w", err)
	}
	return nil
}
