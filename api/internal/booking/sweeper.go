package booking

import (
	"context"
	"log"
	"time"
)

const holdSweepInterval = time.Minute

func (r *Repository) ExpireStaleHolds(ctx context.Context) (int, error) {
	var expired int
	err := r.db.QueryRow(ctx,
		`WITH due AS (
		     SELECT id FROM bookings
		     WHERE status = 'held' AND hold_expires_at <= now()
		     ORDER BY id
		     FOR UPDATE SKIP LOCKED
		 ), expired AS (
		     UPDATE bookings SET status = 'expired' WHERE id IN (SELECT id FROM due) RETURNING id
		 ), logged AS (
		     INSERT INTO booking_events (booking_id, from_status, to_status, note)
		     SELECT id, 'held', 'expired', 'hold expired' FROM expired
		     RETURNING 1
		 )
		 SELECT count(*)::int FROM expired`).Scan(&expired)
	return expired, err
}

func (s *Service) ExpireStaleHolds(ctx context.Context) (int, error) {
	return s.repo.ExpireStaleHolds(ctx)
}

func (s *Service) RunHoldSweeper(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = holdSweepInterval
	}
	sweep := func() {
		expired, err := s.ExpireStaleHolds(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("hold sweeper: %v", err)
			return
		}
		if expired > 0 {
			log.Printf("hold sweeper: expired %d holds", expired)
		}
		if _, err := s.PurgeIdempotencyKeys(ctx); err != nil && ctx.Err() == nil {
			log.Printf("hold sweeper: purge idempotency keys: %v", err)
		}
	}

	sweep()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			sweep()
		}
	}
}
