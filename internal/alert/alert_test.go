package alert

import (
	"context"
	"os"
	"testing"

	"telemetry-frame-router/internal/db"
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
	for _, tbl := range []string{"alerts", "outbox_events"} {
		if _, err := d.Pool.Exec(ctx, "DELETE FROM "+tbl); err != nil {
			t.Fatalf("clean %s: %v", tbl, err)
		}
	}
	return NewService(d.Pool)
}

func TestEvaluateThresholdStateMachine(t *testing.T) {
	ctx := context.Background()
	svc := setup(t)

	high := 80.0
	low := 10.0

	// Within bounds: no alert.
	if a, err := svc.Evaluate(ctx, Evaluation{
		DeviceNo: "DEV00000001", PointCode: "TEMP0001", PointType: "temperature",
		Value: 50, AlarmHigh: &high, AlarmLow: &low, Topic: "t/alert",
	}); err != nil || a != nil {
		t.Fatalf("within-bounds = %v, %v; want nil, nil", a, err)
	}

	// Above high threshold: active alert created.
	a, err := svc.Evaluate(ctx, Evaluation{
		DeviceNo: "DEV00000001", PointCode: "TEMP0001", PointType: "temperature",
		Value: 95, AlarmHigh: &high, AlarmLow: &low, Topic: "t/alert",
	})
	if err != nil || a == nil {
		t.Fatalf("high breach = %v, %v; want alert", a, err)
	}
	if a.Status != "active" || a.AlertType != "high" {
		t.Fatalf("alert = %+v, want active/high", a)
	}

	// Return within bounds: active alert recovered.
	if a2, err := svc.Evaluate(ctx, Evaluation{
		DeviceNo: "DEV00000001", PointCode: "TEMP0001", PointType: "temperature",
		Value: 50, AlarmHigh: &high, AlarmLow: &low, Topic: "t/alert",
	}); err != nil || a2 != nil {
		t.Fatalf("recover = %v, %v; want nil, nil", a2, err)
	}

	var status string
	if err := svc.pool.QueryRow(ctx,
		`SELECT status FROM alerts WHERE device_no='DEV00000001' AND point_code='TEMP0001' ORDER BY id DESC LIMIT 1`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "recovered" {
		t.Fatalf("latest status = %q, want recovered", status)
	}
}

func TestAcknowledge(t *testing.T) {
	ctx := context.Background()
	svc := setup(t)
	high := 80.0
	a, err := svc.Evaluate(ctx, Evaluation{
		DeviceNo: "DEV00000002", PointCode: "TEMP0001", PointType: "temperature",
		Value: 99, AlarmHigh: &high, Topic: "t/alert",
	})
	if err != nil || a == nil {
		t.Fatalf("setup alert: %v, %v", a, err)
	}
	a, err = svc.Acknowledge(ctx, a.ID, "operator-1")
	if err != nil {
		t.Fatalf("ack: %v", err)
	}
	if a.Status != "acknowledged" || a.AckBy != "operator-1" {
		t.Fatalf("ack = %+v, want acknowledged/operator-1", a)
	}

	// A second ack on a non-active alert returns ErrNotFound.
	if _, err := svc.Acknowledge(ctx, a.ID, "operator-2"); err != ErrNotFound {
		t.Fatalf("second ack err = %v, want ErrNotFound", err)
	}
}
