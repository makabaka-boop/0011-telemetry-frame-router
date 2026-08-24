package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/model"
)

var ErrNotFound = errors.New("outbox event not found")

// Delivery is the downstream transport used by the worker. The default
// implementation logs at info level; production adapters can replace it in
// NewService wiring when a real broker client is available.
type Delivery interface {
	Send(ctx context.Context, topic string, payload []byte) error
}

type loggingDelivery struct{}

func (loggingDelivery) Send(_ context.Context, topic string, payload []byte) error {
	log.Printf("outbox deliver topic=%s payload=%s", topic, string(payload))
	return nil
}

type Service struct {
	pool     *pgxpool.Pool
	delivery Delivery
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, delivery: loggingDelivery{}}
}

// EmitOutbox persists a pending downstream event. It is the canonical forward
// path: any downstream delivery intent is durably recorded here before the
// background worker attempts delivery.
func (s *Service) EmitOutbox(ctx context.Context, eventType, topic string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx,
		`INSERT INTO outbox_events (event_type, topic, payload) VALUES ($1,$2,$3)`,
		eventType, topic, string(b))
	return err
}

// Pending returns up to limit pending events ordered by next_attempt_at.
func (s *Service) Pending(ctx context.Context, limit int) ([]model.OutboxEvent, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, event_type, topic, payload::text, status, attempts, next_attempt_at, last_error, created_at, delivered_at
		 FROM outbox_events WHERE status='pending' AND next_attempt_at<=now()
		 ORDER BY next_attempt_at, id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]model.OutboxEvent, 0, limit)
	for rows.Next() {
		var e model.OutboxEvent
		if err := rows.Scan(&e.ID, &e.EventType, &e.Topic, &e.Payload, &e.Status, &e.Attempts, &e.NextAttemptAt, &e.LastError, &e.CreatedAt, &e.DeliveredAt); err != nil {
			return nil, err
		}
		items = append(items, e)
	}
	return items, rows.Err()
}

// MarkDelivered records a successful delivery.
func (s *Service) MarkDelivered(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx,
		`UPDATE outbox_events SET status='delivered', delivered_at=now() WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// MarkFailed records a failed attempt and schedules a retry with backoff.
func (s *Service) MarkFailed(ctx context.Context, id int64, err error) error {
	next := time.Now().UTC().Add(5 * time.Second)
	_, e := s.pool.Exec(ctx,
		`UPDATE outbox_events SET attempts=attempts+1, next_attempt_at=$2, last_error=$3, status=CASE WHEN attempts+1>=10 THEN 'failed' ELSE 'pending' END
		 WHERE id=$1`, id, next, err.Error())
	return e
}

type Query struct {
	Status string
	Limit  int
	Offset int
}

func (s *Service) List(ctx context.Context, q Query) (model.Page[model.OutboxEvent], error) {
	where := ""
	var args []any
	if q.Status != "" {
		where = " WHERE status=$1"
		args = append(args, q.Status)
	}
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events`+where, args...).Scan(&total); err != nil {
		return model.Page[model.OutboxEvent]{}, err
	}
	args = append(args, q.Limit, q.Offset)
	order := where + " ORDER BY id DESC LIMIT $" + itoa(len(args)-1) + " OFFSET $" + itoa(len(args))
	rows, err := s.pool.Query(ctx,
		`SELECT id, event_type, topic, payload::text, status, attempts, next_attempt_at, last_error, created_at, delivered_at
		 FROM outbox_events`+order, args...)
	if err != nil {
		return model.Page[model.OutboxEvent]{}, err
	}
	defer rows.Close()
	items := make([]model.OutboxEvent, 0)
	for rows.Next() {
		var e model.OutboxEvent
		if err := rows.Scan(&e.ID, &e.EventType, &e.Topic, &e.Payload, &e.Status, &e.Attempts, &e.NextAttemptAt, &e.LastError, &e.CreatedAt, &e.DeliveredAt); err != nil {
			return model.Page[model.OutboxEvent]{}, err
		}
		items = append(items, e)
	}
	return model.Page[model.OutboxEvent]{Items: items, Total: total, Limit: q.Limit, Offset: q.Offset}, rows.Err()
}

// CleanupExpired removes delivered and failed events older than the given
// cutoff. It feeds the periodic outbox-cleanup maintenance job.
func (s *Service) CleanupExpired(ctx context.Context, olderThan time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx,
		`DELETE FROM outbox_events WHERE status IN ('delivered','failed') AND delivered_at < $1`, olderThan)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// Worker polls for pending outbox events, attempts delivery and updates status.
type Worker struct {
	svc      *Service
	interval time.Duration
	stop     chan struct{}
	once     sync.Once
}

func NewWorker(svc *Service, interval time.Duration) *Worker {
	return &Worker{svc: svc, interval: interval, stop: make(chan struct{})}
}

func (w *Worker) Run(ctx context.Context) {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.stop:
			return
		case <-t.C:
			w.drain(ctx)
		}
	}
}

func (w *Worker) Stop() { w.once.Do(func() { close(w.stop) }) }

func (w *Worker) drain(ctx context.Context) {
	events, err := w.svc.Pending(ctx, 100)
	if err != nil {
		log.Printf("outbox pending: %v", err)
		return
	}
	for _, e := range events {
		payload := []byte(e.Payload)
		if err := w.svc.delivery.Send(ctx, e.Topic, payload); err != nil {
			_ = w.svc.MarkFailed(ctx, e.ID, err)
			continue
		}
		_ = w.svc.MarkDelivered(ctx, e.ID)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
