package point

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/model"
)

var ErrNotFound = errors.New("point not found")
var ErrConflict = errors.New("point already exists")

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

const pointCols = "id, device_no, point_code, point_type, unit, alarm_high, alarm_low, status, created_at, updated_at"

func (s *Service) Create(ctx context.Context, in model.PointInput) (*model.PointMapping, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var p model.PointMapping
	err = tx.QueryRow(ctx,
		`INSERT INTO point_mappings (device_no, point_code, point_type, unit, alarm_high, alarm_low)
		 VALUES ($1,$2,$3,$4,$5,$6) RETURNING `+pointCols,
		in.DeviceNo, in.PointCode, in.PointType, in.Unit, in.AlarmHigh, in.AlarmLow).
		Scan(&p.ID, &p.DeviceNo, &p.PointCode, &p.PointType, &p.Unit, &p.AlarmHigh, &p.AlarmLow, &p.Status, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, mapConflict(err)
	}
	after, _ := json.Marshal(&p)
	if err := writeHistory(ctx, tx, "point", in.DeviceNo+"/"+in.PointCode, "create", nil, after, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Service) Get(ctx context.Context, deviceNo, pointCode string) (*model.PointMapping, error) {
	return scanPoint(s.pool.QueryRow(ctx,
		`SELECT `+pointCols+` FROM point_mappings WHERE device_no=$1 AND point_code=$2`, deviceNo, pointCode))
}

func (s *Service) List(ctx context.Context, deviceNo string, limit, offset int) (model.Page[model.PointMapping], error) {
	var total int64
	var rows pgx.Rows
	var err error
	if deviceNo == "" {
		err = s.pool.QueryRow(ctx, `SELECT count(*) FROM point_mappings`).Scan(&total)
		if err == nil {
			rows, err = s.pool.Query(ctx, `SELECT `+pointCols+` FROM point_mappings ORDER BY id LIMIT $1 OFFSET $2`, limit, offset)
		}
	} else {
		err = s.pool.QueryRow(ctx, `SELECT count(*) FROM point_mappings WHERE device_no=$1`, deviceNo).Scan(&total)
		if err == nil {
			rows, err = s.pool.Query(ctx, `SELECT `+pointCols+` FROM point_mappings WHERE device_no=$1 ORDER BY id LIMIT $2 OFFSET $3`, deviceNo, limit, offset)
		}
	}
	if err != nil {
		return model.Page[model.PointMapping]{}, err
	}
	defer rows.Close()
	items := make([]model.PointMapping, 0)
	for rows.Next() {
		p, err := scanPoint(rows)
		if err != nil {
			return model.Page[model.PointMapping]{}, err
		}
		items = append(items, *p)
	}
	return model.Page[model.PointMapping]{Items: items, Total: total, Limit: limit, Offset: offset}, rows.Err()
}

func (s *Service) Update(ctx context.Context, deviceNo, pointCode string, in model.PointInput) (*model.PointMapping, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	before, berr := scanPoint(tx.QueryRow(ctx,
		`SELECT `+pointCols+` FROM point_mappings WHERE device_no=$1 AND point_code=$2`, deviceNo, pointCode))
	if berr != nil {
		return nil, berr
	}
	beforeJSON, _ := json.Marshal(before)

	var p model.PointMapping
	err = tx.QueryRow(ctx,
		`UPDATE point_mappings SET point_type=$3, unit=$4, alarm_high=$5, alarm_low=$6, updated_at=now()
		 WHERE device_no=$1 AND point_code=$2 RETURNING `+pointCols,
		deviceNo, pointCode, in.PointType, in.Unit, in.AlarmHigh, in.AlarmLow).
		Scan(&p.ID, &p.DeviceNo, &p.PointCode, &p.PointType, &p.Unit, &p.AlarmHigh, &p.AlarmLow, &p.Status, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, mapConflict(err)
	}
	afterJSON, _ := json.Marshal(&p)
	if err := writeHistory(ctx, tx, "point", deviceNo+"/"+pointCode, "update", beforeJSON, afterJSON, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Service) Delete(ctx context.Context, deviceNo, pointCode string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	before, berr := scanPoint(tx.QueryRow(ctx,
		`SELECT `+pointCols+` FROM point_mappings WHERE device_no=$1 AND point_code=$2`, deviceNo, pointCode))
	if berr != nil {
		return berr
	}
	beforeJSON, _ := json.Marshal(before)

	tag, err := tx.Exec(ctx, `DELETE FROM point_mappings WHERE device_no=$1 AND point_code=$2`, deviceNo, pointCode)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if err := writeHistory(ctx, tx, "point", deviceNo+"/"+pointCode, "delete", beforeJSON, nil, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// GetByDevice retrieves all enabled point mappings for a device (used by routing).
func (s *Service) GetByDevice(ctx context.Context, deviceNo string) ([]*model.PointMapping, error) {
	query := `SELECT ` + pointCols + `
		FROM point_mappings
		WHERE device_no=$1 AND status='enabled'
		ORDER BY id`
	rows, err := s.pool.Query(ctx, query, deviceNo)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]*model.PointMapping, 0)
	for rows.Next() {
		// Declare a fresh struct per row so each appended pointer owns a
		// distinct value. Reusing a single variable across iterations makes
		// every returned pointer alias the same struct, leaving all entries
		// holding the last scanned row and breaking point selection in ingest.
		var mapping model.PointMapping
		if err := scanPointInto(rows, &mapping); err != nil {
			return nil, err
		}
		items = append(items, &mapping)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func scanPointInto(r rowScanner, p *model.PointMapping) error {
	return r.Scan(
		&p.ID,
		&p.DeviceNo,
		&p.PointCode,
		&p.PointType,
		&p.Unit,
		&p.AlarmHigh,
		&p.AlarmLow,
		&p.Status,
		&p.CreatedAt,
		&p.UpdatedAt,
	)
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
