package job

import (
	"context"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Scheduler runs periodic maintenance jobs: drop-summary aggregation and
// expired outbox cleanup. Each job is a real business behaviour invoked by the
// startup path.
type Scheduler struct {
	pool            *pgxpool.Pool
	dropSummarize   func(ctx context.Context) error
	outboxCleanup   func(ctx context.Context) error
	onlineRecompute func(ctx context.Context) (int64, error)
	interval        time.Duration
}

type Dependencies struct {
	Pool            *pgxpool.Pool
	DropSummarize   func(ctx context.Context) error
	OutboxCleanup   func(ctx context.Context) error
	OnlineRecompute func(ctx context.Context) (int64, error)
}

func NewScheduler(dep Dependencies, interval time.Duration) *Scheduler {
	if interval <= 0 {
		interval = time.Minute
	}
	return &Scheduler{
		pool:            dep.Pool,
		dropSummarize:   dep.DropSummarize,
		outboxCleanup:   dep.OutboxCleanup,
		onlineRecompute: dep.OnlineRecompute,
		interval:        interval,
	}
}

func (s *Scheduler) Run(ctx context.Context) {
	t := time.NewTicker(s.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.tick(ctx)
		}
	}
}

func (s *Scheduler) tick(ctx context.Context) {
	if s.dropSummarize != nil {
		if err := s.dropSummarize(ctx); err != nil {
			log.Printf("drop summarize: %v", err)
		}
	}
	if s.outboxCleanup != nil {
		if err := s.outboxCleanup(ctx); err != nil {
			log.Printf("outbox cleanup: %v", err)
		}
	}
	if s.onlineRecompute != nil {
		if _, err := s.onlineRecompute(ctx); err != nil {
			log.Printf("online recompute: %v", err)
		}
	}
}
