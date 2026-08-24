package device

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/model"
)

var ErrNotFound = errors.New("device not found")
var ErrConflict = errors.New("device already exists")

type Repository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

const deviceCols = "id, device_no, name, plant, status, version, created_at, updated_at"

func scanDevice(r pgx.Row) (*model.Device, error) {
	var d model.Device
	err := r.Scan(&d.ID, &d.DeviceNo, &d.Name, &d.Plant, &d.Status, &d.Version, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &d, nil
}

type DeviceCreate struct {
	DeviceNo string
	Name     string
	Plant    string
}

func (r *Repository) Create(ctx context.Context, in DeviceCreate) (*model.Device, error) {
	var d model.Device
	err := r.pool.QueryRow(ctx,
		`INSERT INTO devices (device_no, name, plant) VALUES ($1,$2,$3)
		 ON CONFLICT (device_no) DO NOTHING
		 RETURNING `+deviceCols,
		in.DeviceNo, in.Name, in.Plant).Scan(&d.ID, &d.DeviceNo, &d.Name, &d.Plant, &d.Status, &d.Version, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrConflict
		}
		return nil, err
	}
	return &d, nil
}

func (r *Repository) Get(ctx context.Context, deviceNo string) (*model.Device, error) {
	return scanDevice(r.pool.QueryRow(ctx,
		`SELECT `+deviceCols+` FROM devices WHERE device_no=$1`, deviceNo))
}

func (r *Repository) List(ctx context.Context, limit, offset int) ([]model.Device, int64, error) {
	var total int64
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM devices`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx,
		`SELECT `+deviceCols+` FROM devices ORDER BY id LIMIT $1 OFFSET $2`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]model.Device, 0)
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, *d)
	}
	return items, total, rows.Err()
}

type DeviceUpdate struct {
	Name  string
	Plant string
}

func (r *Repository) Update(ctx context.Context, deviceNo string, in DeviceUpdate) (*model.Device, error) {
	var d model.Device
	err := r.pool.QueryRow(ctx,
		`UPDATE devices SET name=$2, plant=$3, version=version+1, updated_at=now()
		 WHERE device_no=$1 RETURNING `+deviceCols,
		deviceNo, in.Name, in.Plant).Scan(&d.ID, &d.DeviceNo, &d.Name, &d.Plant, &d.Status, &d.Version, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &d, nil
}

func (r *Repository) Delete(ctx context.Context, deviceNo string) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM devices WHERE device_no=$1`, deviceNo)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
