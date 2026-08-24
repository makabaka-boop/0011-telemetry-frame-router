package route

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/model"
)

var ErrNotFound = errors.New("route not found")
var ErrConflict = errors.New("route already exists")

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

const routeCols = "id, name, topic, match_type, match_value, target, status, created_at, updated_at"

func (s *Service) Create(ctx context.Context, in model.RouteInput) (*model.RouteConfig, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var rc model.RouteConfig
	err = tx.QueryRow(ctx,
		`INSERT INTO route_configs (name, topic, match_type, match_value, target)
		 VALUES ($1,$2,$3,$4,$5) RETURNING `+routeCols,
		in.Name, in.Topic, in.MatchType, in.MatchValue, in.Target).
		Scan(&rc.ID, &rc.Name, &rc.Topic, &rc.MatchType, &rc.MatchValue, &rc.Target, &rc.Status, &rc.CreatedAt, &rc.UpdatedAt)
	if err != nil {
		return nil, mapConflict(err)
	}
	after, _ := json.Marshal(&rc)
	key := keyOf(&rc)
	if err := writeHistory(ctx, tx, "route", key, "create", nil, after, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &rc, nil
}

func (s *Service) Get(ctx context.Context, id int64) (*model.RouteConfig, error) {
	return scanRoute(s.pool.QueryRow(ctx,
		`SELECT `+routeCols+` FROM route_configs WHERE id=$1`, id))
}

func (s *Service) List(ctx context.Context, limit, offset int) (model.Page[model.RouteConfig], error) {
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM route_configs`).Scan(&total); err != nil {
		return model.Page[model.RouteConfig]{}, err
	}
	rows, err := s.pool.Query(ctx,
		`SELECT `+routeCols+` FROM route_configs ORDER BY id LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return model.Page[model.RouteConfig]{}, err
	}
	defer rows.Close()
	items := make([]model.RouteConfig, 0)
	for rows.Next() {
		r, err := scanRoute(rows)
		if err != nil {
			return model.Page[model.RouteConfig]{}, err
		}
		items = append(items, *r)
	}
	return model.Page[model.RouteConfig]{Items: items, Total: total, Limit: limit, Offset: offset}, rows.Err()
}

func (s *Service) Update(ctx context.Context, id int64, in model.RouteInput) (*model.RouteConfig, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	before, berr := scanRoute(tx.QueryRow(ctx,
		`SELECT `+routeCols+` FROM route_configs WHERE id=$1`, id))
	if berr != nil {
		return nil, berr
	}
	beforeJSON, _ := json.Marshal(before)

	var rc model.RouteConfig
	err = tx.QueryRow(ctx,
		`UPDATE route_configs SET name=$2, topic=$3, match_type=$4, match_value=$5, target=$6, updated_at=now()
		 WHERE id=$1 RETURNING `+routeCols,
		id, in.Name, in.Topic, in.MatchType, in.MatchValue, in.Target).
		Scan(&rc.ID, &rc.Name, &rc.Topic, &rc.MatchType, &rc.MatchValue, &rc.Target, &rc.Status, &rc.CreatedAt, &rc.UpdatedAt)
	if err != nil {
		return nil, mapConflict(err)
	}
	afterJSON, _ := json.Marshal(&rc)
	if err := writeHistory(ctx, tx, "route", keyOf(&rc), "update", beforeJSON, afterJSON, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &rc, nil
}

// SetStatus transitions a route between enabled/disabled, recording change
// history in the same transaction.
func (s *Service) SetStatus(ctx context.Context, id int64, status string) (*model.RouteConfig, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	before, err := scanRoute(tx.QueryRow(ctx,
		`SELECT `+routeCols+` FROM route_configs WHERE id=$1`, id))
	if err != nil {
		return nil, err
	}
	beforeJSON, _ := json.Marshal(before)

	var rc model.RouteConfig
	err = tx.QueryRow(ctx,
		`UPDATE route_configs SET status=$2, updated_at=now() WHERE id=$1 RETURNING `+routeCols,
		id, status).Scan(&rc.ID, &rc.Name, &rc.Topic, &rc.MatchType, &rc.MatchValue, &rc.Target, &rc.Status, &rc.CreatedAt, &rc.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	afterJSON, _ := json.Marshal(&rc)
	if err := writeHistory(ctx, tx, "route", keyOf(&rc), "update", beforeJSON, afterJSON, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &rc, nil
}

func (s *Service) Delete(ctx context.Context, id int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	before, berr := scanRoute(tx.QueryRow(ctx,
		`SELECT `+routeCols+` FROM route_configs WHERE id=$1`, id))
	if berr != nil {
		return berr
	}
	beforeJSON, _ := json.Marshal(before)

	tag, err := tx.Exec(ctx, `DELETE FROM route_configs WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := writeHistory(ctx, tx, "route", keyOf(before), "delete", beforeJSON, nil, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// Match resolves the topic for a device and its selected point mapping.
// Point-specific routes are preferred, with an exact device route as fallback.
func (s *Service) Match(ctx context.Context, deviceNo string, mapping *model.PointMapping) (string, error) {
	pointType := mappingPointType(mapping)
	if pointType != "" {
		topic, err := s.matchValue(ctx, "point_type", pointType)
		if err != nil {
			return "", err
		}
		if topic != "" {
			return topic, nil
		}
	}

	topic, err := s.matchValue(ctx, "device", deviceNo)
	if err != nil {
		return "", err
	}
	if topic != "" {
		return topic, nil
	}
	return "", nil
}

func mappingPointType(mapping *model.PointMapping) string {
	if mapping == nil {
		return ""
	}
	return mapping.PointType
}

func (s *Service) matchValue(ctx context.Context, matchType, value string) (string, error) {
	var topic string
	err := s.pool.QueryRow(ctx,
		`SELECT topic FROM route_configs WHERE status='enabled' AND match_type=$1 AND match_value=$2 ORDER BY id LIMIT 1`,
		matchType, value).Scan(&topic)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", err
	}
	return topic, nil
}

func keyOf(rc *model.RouteConfig) string {
	return rc.MatchType + ":" + rc.MatchValue
}

func mapConflict(err error) error {
	if pgErr, ok := err.(*pgconn.PgError); ok && pgErr.Code == "23505" {
		return ErrConflict
	}
	return err
}

func writeHistory(ctx context.Context, tx pgx.Tx, entityType, entityKey, op string, before, after []byte, operator string) error {
	var b, a *string
	if before != nil {
		s := string(before)
		b = &s
	}
	if after != nil {
		s := string(after)
		a = &s
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO change_history (entity_type, entity_key, operation, before_json, after_json, operator)
		 VALUES ($1,$2,$3,$4,$5,$6)`,
		entityType, entityKey, op, b, a, operator)
	return err
}
