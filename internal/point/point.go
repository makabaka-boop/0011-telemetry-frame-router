package point

import (
	"errors"

	"github.com/jackc/pgx/v5"

	"telemetry-frame-router/internal/model"
)

// rowScanner abstracts the Scan method shared by pgx.Row and pgx.Rows so that
// the scan helper works for single-row and multi-row queries alike.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanPoint maps a database row into a PointMapping value, translating a no-rows
// result into the package-level ErrNotFound sentinel.
func scanPoint(r rowScanner) (*model.PointMapping, error) {
	var p model.PointMapping
	err := r.Scan(&p.ID, &p.DeviceNo, &p.PointCode, &p.PointType, &p.Unit, &p.AlarmHigh, &p.AlarmLow, &p.Status, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &p, nil
}
