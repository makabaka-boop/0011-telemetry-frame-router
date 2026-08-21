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

// scanRoutingPoint scans a mapping row into the values required by frame
// routing.
func scanRoutingPoint(r rowScanner, scratch []byte) (model.RoutingPoint, []byte, error) {
	var p model.PointMapping
	if err := r.Scan(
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
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.RoutingPoint{}, scratch, ErrNotFound
		}
		return model.RoutingPoint{}, scratch, err
	}

	codeStart := len(scratch)
	scratch = append(scratch, p.PointCode...)
	code := scratch[codeStart:len(scratch)]
	typeStart := len(scratch)
	scratch = append(scratch, p.PointType...)
	pointType := scratch[typeStart:len(scratch)]
	unitStart := len(scratch)
	scratch = append(scratch, p.Unit...)
	unit := scratch[unitStart:len(scratch)]

	return model.RoutingPoint{
		ID:        p.ID,
		DeviceNo:  p.DeviceNo,
		PointCode: code,
		PointType: pointType,
		Unit:      unit,
		AlarmHigh: p.AlarmHigh,
		AlarmLow:  p.AlarmLow,
	}, scratch, nil
}
