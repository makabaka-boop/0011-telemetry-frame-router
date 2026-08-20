package history

import (
	"context"
	"strconv"

	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/model"
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

type Query struct {
	EntityType string
	EntityKey  string
	Limit      int
	Offset     int
}

func (s *Service) List(ctx context.Context, q Query) (model.Page[model.ChangeHistory], error) {
	where := ""
	args := make([]any, 0)
	idx := 1
	if q.EntityType != "" {
		where += " WHERE entity_type=$1"
		args = append(args, q.EntityType)
	}
	if q.EntityKey != "" {
		if where == "" {
			where = " WHERE"
		} else {
			where += " AND"
		}
		where += " entity_key=$" + strconv.Itoa(idx)
		if len(args) == 0 {
			idx++
		}
		args = append(args, q.EntityKey)
		idx++
	}

	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM change_history`+where, args...).Scan(&total); err != nil {
		return model.Page[model.ChangeHistory]{}, err
	}

	args = append(args, q.Limit, q.Offset)
	orderIdx := len(args) - 1
	order := where + " ORDER BY id DESC LIMIT $" + strconv.Itoa(orderIdx) + " OFFSET $" + strconv.Itoa(orderIdx+1)
	rows, err := s.pool.Query(ctx,
		`SELECT id, entity_type, entity_key, operation, before_json, after_json, operator, changed_at FROM change_history`+order, args...)
	if err != nil {
		return model.Page[model.ChangeHistory]{}, err
	}
	defer rows.Close()
	items := make([]model.ChangeHistory, 0)
	for rows.Next() {
		var h model.ChangeHistory
		if err := rows.Scan(&h.ID, &h.EntityType, &h.EntityKey, &h.Operation, &h.BeforeJSON, &h.AfterJSON, &h.Operator, &h.ChangedAt); err != nil {
			return model.Page[model.ChangeHistory]{}, err
		}
		items = append(items, h)
	}
	return model.Page[model.ChangeHistory]{Items: items, Total: total, Limit: q.Limit, Offset: q.Offset}, rows.Err()
}
