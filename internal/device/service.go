package device

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/model"
)

type Service struct {
	repo *Repository
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{repo: NewRepository(pool), pool: pool}
}

func (s *Service) Create(ctx context.Context, in model.DeviceInput) (*model.Device, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	// Verify conflict explicitly for correct error mapping.
	if _, err := s.repo.Get(ctx, in.DeviceNo); err == nil {
		return nil, ErrConflict
	}

	d, err := createTx(ctx, tx, DeviceCreate{DeviceNo: in.DeviceNo, Name: in.Name, Plant: in.Plant})
	if err != nil {
		return nil, err
	}
	after, _ := json.Marshal(d)
	if err := writeHistory(ctx, tx, "device", d.DeviceNo, "create", nil, after, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return d, nil
}

func (s *Service) Get(ctx context.Context, deviceNo string) (*model.Device, error) {
	return s.repo.Get(ctx, deviceNo)
}

func (s *Service) List(ctx context.Context, limit, offset int) (model.Page[model.Device], error) {
	items, total, err := s.repo.List(ctx, limit, offset)
	if err != nil {
		return model.Page[model.Device]{}, err
	}
	return model.Page[model.Device]{Items: items, Total: total, Limit: limit, Offset: offset}, nil
}

func (s *Service) Update(ctx context.Context, deviceNo string, in model.DeviceInput) (*model.Device, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	before, berr := s.repo.Get(ctx, deviceNo)
	if berr != nil {
		return nil, berr
	}
	beforeJSON, _ := json.Marshal(before)

	d, err := s.repo.Update(ctx, deviceNo, DeviceUpdate{Name: in.Name, Plant: in.Plant})
	if err != nil {
		return nil, err
	}
	afterJSON, _ := json.Marshal(d)
	if err := writeHistory(ctx, tx, "device", d.DeviceNo, "update", beforeJSON, afterJSON, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return d, nil
}

// SetStatus transitions a device between registered/disabled, persisting a
// change history entry in the same transaction.
func (s *Service) SetStatus(ctx context.Context, deviceNo, status string) (*model.Device, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	before, err := scanDevice(tx.QueryRow(ctx,
		`SELECT `+deviceCols+` FROM devices WHERE device_no=$1`, deviceNo))
	if err != nil {
		return nil, err
	}
	beforeJSON, _ := json.Marshal(before)

	var d model.Device
	err = tx.QueryRow(ctx,
		`UPDATE devices SET status=$2, updated_at=now() WHERE device_no=$1 RETURNING `+deviceCols,
		deviceNo, status).Scan(&d.ID, &d.DeviceNo, &d.Name, &d.Plant, &d.Status, &d.Version, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, err
	}
	afterJSON, _ := json.Marshal(&d)
	if err := writeHistory(ctx, tx, "device", deviceNo, "update", beforeJSON, afterJSON, ""); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &d, nil
}

func (s *Service) Delete(ctx context.Context, deviceNo string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	before, berr := s.repo.Get(ctx, deviceNo)
	if berr != nil {
		return berr
	}
	beforeJSON, _ := json.Marshal(before)

	if err := s.repo.Delete(ctx, deviceNo); err != nil {
		return err
	}
	if err := writeHistory(ctx, tx, "device", deviceNo, "delete", beforeJSON, nil, ""); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func createTx(ctx context.Context, tx pgx.Tx, in DeviceCreate) (*model.Device, error) {
	var d model.Device
	err := tx.QueryRow(ctx,
		`INSERT INTO devices (device_no, name, plant) VALUES ($1,$2,$3)
		 RETURNING id, device_no, name, plant, status, version, created_at, updated_at`,
		in.DeviceNo, in.Name, in.Plant).Scan(&d.ID, &d.DeviceNo, &d.Name, &d.Plant, &d.Status, &d.Version, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &d, nil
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
