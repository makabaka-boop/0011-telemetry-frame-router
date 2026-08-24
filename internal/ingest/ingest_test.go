package ingest

import (
	"context"
	"os"
	"testing"

	"telemetry-frame-router/internal/db"
	"telemetry-frame-router/internal/device"
	"telemetry-frame-router/internal/droplog"
	"telemetry-frame-router/internal/frame"
	"telemetry-frame-router/internal/idempotency"
	"telemetry-frame-router/internal/model"
	"telemetry-frame-router/internal/point"
	"telemetry-frame-router/internal/route"
)

func setup(t *testing.T) *Service {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping DB-backed integration test")
	}
	ctx := context.Background()
	d, err := db.New(ctx, url)
	if err != nil {
		t.Fatalf("db connect: %v", err)
	}
	t.Cleanup(d.Close)
	if err := d.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// clean tables for deterministic test
	for _, tbl := range []string{"telemetry_records", "dedup_keys", "frame_drop_logs", "change_history", "point_mappings", "route_configs", "devices"} {
		if _, err := d.Pool.Exec(ctx, "DELETE FROM "+tbl); err != nil {
			t.Fatalf("clean %s: %v", tbl, err)
		}
	}
	devices := device.NewService(d.Pool)
	points := point.NewService(d.Pool)
	routes := route.NewService(d.Pool)
	dedup := idempotency.NewService(d.Pool)
	drops := droplog.NewService(d.Pool)
	return NewService(d.Pool, devices, points, routes, dedup, drops)
}

func TestProcessIdempotencyAndRouting(t *testing.T) {
	ctx := context.Background()
	svc := setup(t)

	// create device
	if _, err := svc.devices.Create(ctx, model.DeviceInput{DeviceNo: "DEV00000001", Name: "d", Plant: "p"}); err != nil {
		t.Fatalf("create device: %v", err)
	}
	if _, err := svc.points.Create(ctx, model.PointInput{DeviceNo: "DEV00000001", PointCode: "TEMP0001", PointType: "temperature", Unit: "C"}); err != nil {
		t.Fatalf("create point: %v", err)
	}
	if _, err := svc.routes.Create(ctx, model.RouteInput{Name: "r", Topic: "telemetry/temperature", MatchType: "point_type", MatchValue: "temperature"}); err != nil {
		t.Fatalf("create route: %v", err)
	}

	raw := frame.Build(1, "DEV00000001", 7, 1000, "TEMP0001", 21.0)

	res1, err := svc.Process(ctx, raw)
	if err != nil {
		t.Fatalf("first process: %v", err)
	}
	if res1.Dedup || res1.Status != "stored" {
		t.Fatalf("first = %+v, want stored dedup=false", res1)
	}

	res2, err := svc.Process(ctx, raw)
	if err != nil {
		t.Fatalf("second process: %v", err)
	}
	if !res2.Dedup || res2.Status != "duplicate" || res2.HitCount != 2 {
		t.Fatalf("second = %+v, want duplicate hit_count=2", res2)
	}

	// exactly one telemetry record
	var n int64
	if err := svc.pool.QueryRow(ctx, "SELECT count(*) FROM telemetry_records WHERE device_no='DEV00000001'").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("telemetry_records count = %d, want 1", n)
	}

	// route topic assigned
	var topic string
	if err := svc.pool.QueryRow(ctx, "SELECT route_topic FROM telemetry_records WHERE device_no='DEV00000001' LIMIT 1").Scan(&topic); err != nil {
		t.Fatal(err)
	}
	if topic != "telemetry/temperature" {
		t.Fatalf("route_topic = %q, want telemetry/temperature", topic)
	}
}

func TestProcessUnregisteredDevice(t *testing.T) {
	ctx := context.Background()
	svc := setup(t)
	raw := frame.Build(1, "DEV00000099", 1, 1000, "TEMP0001", 21.0)
	_, err := svc.Process(ctx, raw)
	var ie *Error
	if err == nil || !asError(err, &ie) {
		t.Fatalf("expected ingest error, got %v", err)
	}
	if ie.Code != "DEVICE_NOT_REGISTERED" {
		t.Fatalf("code = %s, want DEVICE_NOT_REGISTERED", ie.Code)
	}
}

func asError(err error, target **Error) bool {
	e, ok := err.(*Error)
	if ok {
		*target = e
	}
	return ok
}
