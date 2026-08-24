package alert

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/model"
)

var ErrNotFound = errors.New("alert not found")

const alertCols = "id, device_no, point_code, point_type, alert_type, threshold, value, unit, status, route_topic, triggered_at, acknowledged_at, recovered_at, ack_by"

// eventEmitter abstracts the outbox publisher used to forward alert events.
type eventEmitter interface {
	EmitOutbox(ctx context.Context, eventType, topic string, payload any) error
}

type Service struct {
	pool    *pgxpool.Pool
	emitter eventEmitter
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// SetEmitter wires the outbox publisher. The alert service emits alert and
// alert.recovered events through it for real downstream delivery.
func (s *Service) SetEmitter(e eventEmitter) { s.emitter = e }

// Evaluation is the threshold input produced after a telemetry value is parsed
// and routed. It carries the point's configured high/low thresholds (nullable).
type Evaluation struct {
	DeviceNo  string
	PointCode string
	PointType string
	Value     float64
	Unit      string
	AlarmHigh *float64
	AlarmLow  *float64
	Topic     string
}

// Evaluate runs the threshold state machine. When the value breaches a
// configured threshold it creates and persists a new alert and emits an alert
// event; when the value returns within bounds it recovers the outstanding
// active alert (if any) and emits an alert.recovered event. It returns the
// alert when one was created, otherwise nil.
func (s *Service) Evaluate(ctx context.Context, e Evaluation) (*model.Alert, error) {
	if e.AlarmHigh == nil && e.AlarmLow == nil {
		return nil, nil
	}
	kind := ""
	var threshold *float64
	if e.AlarmHigh != nil && e.Value > *e.AlarmHigh {
		kind = "high"
		threshold = e.AlarmHigh
	} else if e.AlarmLow != nil && e.Value < *e.AlarmLow {
		kind = "low"
		threshold = e.AlarmLow
	}
	if kind == "" {
		return s.recoverActive(ctx, e.DeviceNo, e.PointCode, e.Topic)
	}

	a := &model.Alert{
		DeviceNo:   e.DeviceNo,
		PointCode:  e.PointCode,
		PointType:  e.PointType,
		AlertType:  kind,
		Threshold:  threshold,
		Value:      e.Value,
		Unit:       e.Unit,
		Status:     "active",
		RouteTopic: e.Topic,
	}
	if err := s.insert(ctx, a); err != nil {
		return nil, err
	}
	if s.emitter != nil {
		_ = s.emitter.EmitOutbox(ctx, "alert", a.RouteTopic, a)
	}
	return a, nil
}

func (s *Service) insert(ctx context.Context, a *model.Alert) error {
	return s.pool.QueryRow(ctx,
		`INSERT INTO alerts (device_no, point_code, point_type, alert_type, threshold, value, unit, status, route_topic)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		a.DeviceNo, a.PointCode, a.PointType, a.AlertType, a.Threshold, a.Value, a.Unit, a.Status, a.RouteTopic).
		Scan(&a.ID)
}

func (s *Service) recoverActive(ctx context.Context, deviceNo, pointCode, topic string) (*model.Alert, error) {
	var a model.Alert
	err := s.pool.QueryRow(ctx,
		`UPDATE alerts SET status='recovered', recovered_at=now()
		 WHERE device_no=$1 AND point_code=$2 AND status='active'
		 RETURNING `+alertCols, deviceNo, pointCode).
		Scan(&a.ID, &a.DeviceNo, &a.PointCode, &a.PointType, &a.AlertType, &a.Threshold, &a.Value, &a.Unit, &a.Status, &a.RouteTopic, &a.TriggeredAt, &a.AcknowledgedAt, &a.RecoveredAt, &a.AckBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if s.emitter != nil {
		_ = s.emitter.EmitOutbox(ctx, "alert.recovered", topic, &a)
	}
	return nil, nil
}

// Acknowledge marks an active alert as acknowledged by an operator.
func (s *Service) Acknowledge(ctx context.Context, id int64, operator string) (*model.Alert, error) {
	var a model.Alert
	err := s.pool.QueryRow(ctx,
		`UPDATE alerts SET status='acknowledged', acknowledged_at=now(), ack_by=$2
		 WHERE id=$1 AND status='active'
		 RETURNING `+alertCols, id, operator).
		Scan(&a.ID, &a.DeviceNo, &a.PointCode, &a.PointType, &a.AlertType, &a.Threshold, &a.Value, &a.Unit, &a.Status, &a.RouteTopic, &a.TriggeredAt, &a.AcknowledgedAt, &a.RecoveredAt, &a.AckBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

type Query struct {
	Status   string
	DeviceNo string
	Limit    int
	Offset   int
}

func (s *Service) List(ctx context.Context, q Query) (model.Page[model.Alert], error) {
	where := ""
	args := make([]any, 0)
	if q.Status != "" {
		where = " WHERE status=$1"
		args = append(args, q.Status)
	}
	if q.DeviceNo != "" {
		if where == "" {
			where = " WHERE device_no=$1"
		} else {
			where += " AND device_no=$" + itoa(len(args)+1)
		}
		args = append(args, q.DeviceNo)
	}

	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM alerts`+where, args...).Scan(&total); err != nil {
		return model.Page[model.Alert]{}, err
	}
	args = append(args, q.Limit, q.Offset)
	order := where + " ORDER BY id DESC LIMIT $" + itoa(len(args)-1) + " OFFSET $" + itoa(len(args))
	rows, err := s.pool.Query(ctx, `SELECT `+alertCols+` FROM alerts`+order, args...)
	if err != nil {
		return model.Page[model.Alert]{}, err
	}
	defer rows.Close()
	items := make([]model.Alert, 0)
	for rows.Next() {
		var a model.Alert
		if err := rows.Scan(&a.ID, &a.DeviceNo, &a.PointCode, &a.PointType, &a.AlertType, &a.Threshold, &a.Value, &a.Unit, &a.Status, &a.RouteTopic, &a.TriggeredAt, &a.AcknowledgedAt, &a.RecoveredAt, &a.AckBy); err != nil {
			return model.Page[model.Alert]{}, err
		}
		items = append(items, a)
	}
	return model.Page[model.Alert]{Items: items, Total: total, Limit: q.Limit, Offset: q.Offset}, rows.Err()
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
