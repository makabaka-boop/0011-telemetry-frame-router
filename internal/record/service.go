package record

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/model"
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

const recordCols = "id, device_no, point_code, point_type, value, unit, frame_seq, source_ts, ingested_at, route_topic"

type Query struct {
	DeviceNo  string
	PointCode string
	Start     *time.Time
	End       *time.Time
	Limit     int
	Offset    int
}

func (s *Service) List(ctx context.Context, q Query) (model.Page[model.TelemetryRecord], error) {
	where := ""
	args := make([]any, 0)
	argIdx := 1
	if q.DeviceNo != "" {
		where += " WHERE device_no=$" + strconv.Itoa(argIdx)
		args = append(args, q.DeviceNo)
		argIdx++
	}
	if q.PointCode != "" {
		if where == "" {
			where += " WHERE"
		} else {
			where += " AND"
		}
		where += " point_code=$" + strconv.Itoa(argIdx)
		args = append(args, q.PointCode)
		argIdx++
	}
	if q.Start != nil {
		if where == "" {
			where += " WHERE"
		} else {
			where += " AND"
		}
		where += " ingested_at >= $" + strconv.Itoa(argIdx)
		args = append(args, *q.Start)
		argIdx++
	}
	if q.End != nil {
		if where == "" {
			where += " WHERE"
		} else {
			where += " AND"
		}
		where += " ingested_at <= $" + strconv.Itoa(argIdx)
		args = append(args, *q.End)
		argIdx++
	}

	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM telemetry_records`+where, args...).Scan(&total); err != nil {
		return model.Page[model.TelemetryRecord]{}, err
	}
	args = append(args, q.Limit, q.Offset)
	order := where + " ORDER BY id DESC LIMIT $" + strconv.Itoa(argIdx) + " OFFSET $" + strconv.Itoa(argIdx+1)
	rows, err := s.pool.Query(ctx, `SELECT `+recordCols+` FROM telemetry_records`+order, args...)
	if err != nil {
		return model.Page[model.TelemetryRecord]{}, err
	}
	defer rows.Close()
	items := make([]model.TelemetryRecord, 0)
	for rows.Next() {
		var r model.TelemetryRecord
		if err := rows.Scan(&r.ID, &r.DeviceNo, &r.PointCode, &r.PointType, &r.Value, &r.Unit, &r.FrameSeq, &r.SourceTs, &r.IngestedAt, &r.RouteTopic); err != nil {
			return model.Page[model.TelemetryRecord]{}, err
		}
		items = append(items, r)
	}
	return model.Page[model.TelemetryRecord]{Items: items, Total: total, Limit: q.Limit, Offset: q.Offset}, rows.Err()
}
