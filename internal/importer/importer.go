package importer

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/model"
)

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

// ImportResult reports individual row-level errors collected during an import.
type ImportResult struct {
	Job       *model.ImportJob
	RowErrors []string `json:"row_errors"`
}

// ImportDevices parses a CSV stream of device rows (device_no,name,plant) and
// inserts each valid row, collecting per-row errors into the returned job.
func (s *Service) ImportDevices(ctx context.Context, r io.Reader) (*ImportResult, error) {
	reader := csv.NewReader(r)
	reader.TrimLeadingSpace = true
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	job := &model.ImportJob{Kind: "device", TotalRows: len(rows)}
	var errs []string
	for i, row := range rows {
		if len(row) < 2 {
			errs = appendFailure(errs, i, "requires device_no,name,plant")
			continue
		}
		deviceNo := strings.TrimSpace(row[0])
		name := strings.TrimSpace(row[1])
		plant := ""
		if len(row) > 2 {
			plant = strings.TrimSpace(row[2])
		}
		if err := s.insertDevice(ctx, deviceNo, name, plant); err != nil {
			errs = appendFailure(errs, i, err.Error())
			continue
		}
		job.OKRows++
	}
	job.FailedRows = len(errs)
	return finalizeJob(ctx, s.pool, job, errs), nil
}

// ImportPoints parses a CSV stream of point rows and inserts each valid row.
func (s *Service) ImportPoints(ctx context.Context, r io.Reader) (*ImportResult, error) {
	reader := csv.NewReader(r)
	reader.TrimLeadingSpace = true
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	job := &model.ImportJob{Kind: "point", TotalRows: len(rows)}
	var errs []string
	for i, row := range rows {
		if len(row) < 3 {
			errs = appendFailure(errs, i, "requires device_no,point_code,point_type[,unit,high,low]")
			continue
		}
		deviceNo := strings.TrimSpace(row[0])
		pointCode := strings.TrimSpace(row[1])
		pointType := strings.TrimSpace(row[2])
		unit := ""
		if len(row) > 3 {
			unit = strings.TrimSpace(row[3])
		}
		var high, low *float64
		if len(row) > 4 && strings.TrimSpace(row[4]) != "" {
			if v, e := parseFloat(row[4]); e == nil {
				high = &v
			}
		}
		if len(row) > 5 && strings.TrimSpace(row[5]) != "" {
			if v, e := parseFloat(row[5]); e == nil {
				low = &v
			}
		}
		if err := s.insertPoint(ctx, deviceNo, pointCode, pointType, unit, high, low); err != nil {
			errs = appendFailure(errs, i, err.Error())
			continue
		}
		job.OKRows++
	}
	job.FailedRows = len(errs)
	return finalizeJob(ctx, s.pool, job, errs), nil
}

func (s *Service) insertDevice(ctx context.Context, deviceNo, name, plant string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO devices (device_no, name, plant) VALUES ($1,$2,$3)
		 ON CONFLICT (device_no) DO NOTHING`, deviceNo, name, plant)
	return err
}

func (s *Service) insertPoint(ctx context.Context, deviceNo, pointCode, pointType, unit string, high, low *float64) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO point_mappings (device_no, point_code, point_type, unit, alarm_high, alarm_low)
		 VALUES ($1,$2,$3,$4,$5,$6)
		 ON CONFLICT (device_no, point_code) DO NOTHING`, deviceNo, pointCode, pointType, unit, high, low)
	return err
}

func finalizeJob(ctx context.Context, pool *pgxpool.Pool, job *model.ImportJob, errs []string) *ImportResult {
	b, _ := json.Marshal(errs)
	job.Errors = string(b)
	_ = pool.QueryRow(ctx,
		`INSERT INTO import_jobs (kind, total_rows, ok_rows, failed_rows, errors)
		 VALUES ($1,$2,$3,$4,$5) RETURNING id, created_at`,
		job.Kind, job.TotalRows, job.OKRows, job.FailedRows, job.Errors).Scan(&job.ID, &job.CreatedAt)
	return &ImportResult{Job: job, RowErrors: errs}
}

func appendFailure(errs []string, row int, msg string) []string {
	return append(errs, itoa(row+1)+": "+msg)
}

func parseFloat(s string) (float64, error) {
	var v float64
	_, err := fmt.Sscanf(strings.TrimSpace(s), "%g", &v)
	return v, err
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
