package ingest

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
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

func TestPointMappingsRemainDistinctForRouting(t *testing.T) {
	_, here, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate test file")
	}
	sourcePath := filepath.Clean(filepath.Join(filepath.Dir(here), "..", "point", "service.go"))
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, sourcePath, nil, 0)
	if err != nil {
		t.Fatalf("parse point service: %v", err)
	}

	var getByDevice *ast.FuncDecl
	ast.Inspect(file, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if ok && fn.Name.Name == "GetByDevice" {
			getByDevice = fn
			return false
		}
		return true
	})
	if getByDevice == nil {
		t.Fatal("GetByDevice not found")
	}

	var rowLoop *ast.ForStmt
	ast.Inspect(getByDevice.Body, func(n ast.Node) bool {
		if rowLoop != nil {
			return false
		}
		if loop, ok := n.(*ast.ForStmt); ok {
			rowLoop = loop
			return false
		}
		return true
	})
	if rowLoop == nil {
		t.Fatal("GetByDevice row loop not found")
	}

	var sharedMappingDecl *ast.ValueSpec
	var appendsOuterMapping bool
	ast.Inspect(getByDevice.Body, func(n ast.Node) bool {
		call, isCall := n.(*ast.CallExpr)
		if isCall && len(call.Args) == 2 {
			if fn, ok := call.Fun.(*ast.Ident); ok && fn.Name == "append" {
				if addr, ok := call.Args[1].(*ast.UnaryExpr); ok && addr.Op == token.AND {
					if id, ok := addr.X.(*ast.Ident); ok && id.Name == "mapping" {
						appendsOuterMapping = true
					}
				}
			}
		}
		decl, ok := n.(*ast.ValueSpec)
		if !ok || decl.Pos() >= rowLoop.Pos() || len(decl.Names) != 1 || decl.Names[0].Name != "mapping" {
			return true
		}
		sharedMappingDecl = decl
		return false
	})
	if appendsOuterMapping && sharedMappingDecl != nil {
		t.Fatalf("point mapping contract failed at %s", fset.Position(sharedMappingDecl.Pos()))
	}
}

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
	outbox := &recordingOutbox{}
	svc.SetOutbox(outbox)

	// create device
	if _, err := svc.devices.Create(ctx, model.DeviceInput{DeviceNo: "DEV00000001", Name: "d", Plant: "p"}); err != nil {
		t.Fatalf("create device: %v", err)
	}
	if _, err := svc.points.Create(ctx, model.PointInput{DeviceNo: "DEV00000001", PointCode: "TEMP0001", PointType: "temperature", Unit: "C"}); err != nil {
		t.Fatalf("create point: %v", err)
	}
	if _, err := svc.points.Create(ctx, model.PointInput{DeviceNo: "DEV00000001", PointCode: "PRESS0001", PointType: "pressure", Unit: "kPa"}); err != nil {
		t.Fatalf("create pressure point: %v", err)
	}
	if _, err := svc.routes.Create(ctx, model.RouteInput{Name: "temperature", Topic: "telemetry/temperature", MatchType: "point_type", MatchValue: "temperature"}); err != nil {
		t.Fatalf("create route: %v", err)
	}
	if _, err := svc.routes.Create(ctx, model.RouteInput{Name: "default", Topic: "telemetry/default", MatchType: "device", MatchValue: "DEV00000001"}); err != nil {
		t.Fatalf("create default route: %v", err)
	}

	raw := frame.Build(1, "DEV00000001", 7, 1000, "TEMP0001", 21.0)

	res1, err := svc.Process(ctx, raw)
	if err != nil {
		t.Fatalf("first process: %v", err)
	}
	if res1.Dedup || res1.Status != "stored" {
		t.Fatalf("first = %+v, want stored dedup=false", res1)
	}
	if len(outbox.topics) != 1 || outbox.topics[0] != "telemetry/temperature" {
		t.Fatalf("outbox topics = %v, want [telemetry/temperature]", outbox.topics)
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

type recordingOutbox struct {
	topics []string
}

func (r *recordingOutbox) EmitOutbox(_ context.Context, _ string, topic string, _ any) error {
	r.topics = append(r.topics, topic)
	return nil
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
