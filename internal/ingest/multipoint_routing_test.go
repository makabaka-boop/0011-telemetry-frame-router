package ingest

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/device"
	"telemetry-frame-router/internal/droplog"
	"telemetry-frame-router/internal/frame"
	"telemetry-frame-router/internal/idempotency"
	"telemetry-frame-router/internal/model"
	"telemetry-frame-router/internal/outbox"
	"telemetry-frame-router/internal/point"
	"telemetry-frame-router/internal/route"
)

const (
	testDeviceNo = "DEV00000001"
	testTopic    = "telemetry/temp"
)

func TestProcessMultiPointDevicePreservesFirstMappingAndRoutesFrame(t *testing.T) {
	ctx := context.Background()
	database, pool := newMultiPointTestPool(t, ctx)

	devices := device.NewService(pool)
	points := point.NewService(pool)
	routes := route.NewService(pool)
	svc := NewService(
		pool,
		devices,
		points,
		routes,
		idempotency.NewService(pool),
		droplog.NewService(pool),
	)
	svc.SetOutbox(outbox.NewService(pool))

	if _, err := devices.Create(ctx, model.DeviceInput{DeviceNo: testDeviceNo, Name: "device", Plant: "plant"}); err != nil {
		t.Fatalf("register device: %v", err)
	}
	for _, input := range []model.PointInput{
		{DeviceNo: testDeviceNo, PointCode: "TEMP0001", PointType: "temp_type", Unit: "C"},
		{DeviceNo: testDeviceNo, PointCode: "HUMI0001", PointType: "humi_type", Unit: "%"},
	} {
		if _, err := points.Create(ctx, input); err != nil {
			t.Fatalf("create point %s: %v", input.PointCode, err)
		}
	}
	if _, err := routes.Create(ctx, model.RouteInput{
		Name:       "temperature route",
		Topic:      testTopic,
		MatchType:  "point_type",
		MatchValue: "temp_type",
	}); err != nil {
		t.Fatalf("create route: %v", err)
	}

	mappings, err := points.GetByDevice(ctx, testDeviceNo)
	if err != nil {
		t.Fatalf("get mappings: %v", err)
	}
	if len(mappings) != 2 {
		t.Fatalf("mapping count = %d, want 2", len(mappings))
	}
	if got := mappings[0].PointCodeString(); got != "TEMP0001" {
		t.Errorf("first mapping point_code = %q, want TEMP0001", got)
	}
	if got := mappings[0].PointTypeString(); got != "temp_type" {
		t.Errorf("first mapping point_type = %q, want temp_type", got)
	}
	if got := mappings[0].UnitString(); got != "C" {
		t.Errorf("first mapping unit = %q, want C", got)
	}
	if got := mappings[1].PointCodeString(); got != "HUMI0001" {
		t.Errorf("second mapping point_code = %q, want HUMI0001", got)
	}
	if got := mappings[1].PointTypeString(); got != "humi_type" {
		t.Errorf("second mapping point_type = %q, want humi_type", got)
	}
	if got := mappings[1].UnitString(); got != "%" {
		t.Errorf("second mapping unit = %q, want %%", got)
	}

	result, err := svc.Process(ctx, frame.Build(1, testDeviceNo, 7, 1000, "TEMP0001", 21.5))
	if err != nil {
		t.Fatalf("process TEMP0001 frame: %v", err)
	}
	if result.Status != "stored" || result.Dedup || result.HitCount != 1 {
		t.Errorf("ingest result = %+v, want status=stored dedup=false hit_count=1", result)
	}

	var pointType, unit, routeTopic string
	if err := pool.QueryRow(ctx,
		`SELECT point_type, unit, route_topic FROM telemetry_records WHERE device_no=$1 AND frame_seq=$2`,
		testDeviceNo, int64(7),
	).Scan(&pointType, &unit, &routeTopic); err != nil {
		t.Fatalf("read stored telemetry: %v", err)
	}
	if pointType != "temp_type" {
		t.Errorf("stored point_type = %q, want temp_type", pointType)
	}
	if unit != "C" {
		t.Errorf("stored unit = %q, want C", unit)
	}
	if routeTopic != testTopic {
		t.Errorf("stored route_topic = %q, want %s", routeTopic, testTopic)
	}

	var eventCount int64
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM outbox_events WHERE event_type='telemetry' AND topic=$1`, testTopic).Scan(&eventCount); err != nil {
		t.Fatalf("count downstream outbox events: %v", err)
	}
	if eventCount != 1 {
		t.Errorf("matching downstream outbox event count = %d, want 1", eventCount)
	}

	if unexpected := database.unexpectedQueries(); len(unexpected) != 0 {
		t.Fatalf("unexpected database queries: %s", strings.Join(unexpected, " | "))
	}
}

type multiPointTestDB struct {
	mu         sync.Mutex
	device     bool
	tempPoint  bool
	humiPoint  bool
	route      bool
	dedup      bool
	record     []string
	outbox     [][]string
	unexpected []string
}

func newMultiPointTestPool(t *testing.T, ctx context.Context) (*multiPointTestDB, *pgxpool.Pool) {
	t.Helper()
	database := &multiPointTestDB{}
	config, err := pgxpool.ParseConfig("postgres://tester@127.0.0.1/telemetry?sslmode=disable")
	if err != nil {
		t.Fatalf("parse test pool config: %v", err)
	}
	config.MaxConns = 4
	config.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	config.ConnConfig.DialFunc = func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go database.serve(server)
		return client, nil
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatalf("create test pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return database, pool
}

func (d *multiPointTestDB) serve(conn net.Conn) {
	defer conn.Close()
	backend := pgproto3.NewBackend(conn, conn)
	if _, err := backend.ReceiveStartupMessage(); err != nil {
		return
	}
	backend.Send(&pgproto3.AuthenticationOk{})
	backend.Send(&pgproto3.ParameterStatus{Name: "server_version", Value: "16.0"})
	backend.Send(&pgproto3.ParameterStatus{Name: "client_encoding", Value: "UTF8"})
	backend.Send(&pgproto3.ParameterStatus{Name: "standard_conforming_strings", Value: "on"})
	backend.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})
	if backend.Flush() != nil {
		return
	}

	txStatus := byte('I')
	for {
		message, err := backend.Receive()
		if err != nil {
			if err == io.EOF {
				return
			}
			return
		}
		switch message := message.(type) {
		case *pgproto3.Query:
			response, err := d.query(message.String)
			if err != nil {
				backend.Send(&pgproto3.ErrorResponse{Severity: "ERROR", Code: "XX000", Message: err.Error()})
			} else {
				if response.fields != nil {
					backend.Send(&pgproto3.RowDescription{Fields: response.fields})
				}
				for _, row := range response.rows {
					backend.Send(&pgproto3.DataRow{Values: row})
				}
				backend.Send(&pgproto3.CommandComplete{CommandTag: []byte(response.tag)})
			}
			normalized := strings.ToUpper(normalizeSQL(message.String))
			switch normalized {
			case "BEGIN":
				txStatus = 'T'
			case "COMMIT", "ROLLBACK":
				txStatus = 'I'
			}
			backend.Send(&pgproto3.ReadyForQuery{TxStatus: txStatus})
			if backend.Flush() != nil {
				return
			}
		case *pgproto3.Terminate:
			return
		default:
			return
		}
	}
}

type testQueryResponse struct {
	fields []pgproto3.FieldDescription
	rows   [][][]byte
	tag    string
}

func (d *multiPointTestDB) query(query string) (testQueryResponse, error) {
	q := normalizeSQL(query)
	d.mu.Lock()
	defer d.mu.Unlock()

	switch {
	case strings.EqualFold(q, "BEGIN"), strings.EqualFold(q, "COMMIT"), strings.EqualFold(q, "ROLLBACK"):
		return commandResponse(strings.ToUpper(q)), nil
	case strings.Contains(q, "SELECT id, device_no, name, plant, status, version, created_at, updated_at FROM devices WHERE device_no="):
		if !d.device {
			return rowsResponse(deviceFields(), nil), nil
		}
		return rowsResponse(deviceFields(), []string{"1", testDeviceNo, "device", "plant", "registered", "1", testTime, testTime}), nil
	case strings.Contains(q, "INSERT INTO devices") && strings.Contains(q, "RETURNING id, device_no"):
		d.device = true
		return rowsResponse(deviceFields(), []string{"1", testDeviceNo, "device", "plant", "registered", "1", testTime, testTime}), nil
	case strings.Contains(q, "INSERT INTO point_mappings") && strings.Contains(q, "RETURNING id, device_no"):
		if strings.Contains(q, "'TEMP0001'") {
			d.tempPoint = true
			return rowsResponse(pointFields(), []string{"1", testDeviceNo, "TEMP0001", "temp_type", "C", nullValue, nullValue, "enabled", testTime, testTime}), nil
		}
		d.humiPoint = true
		return rowsResponse(pointFields(), []string{"2", testDeviceNo, "HUMI0001", "humi_type", "%", nullValue, nullValue, "enabled", testTime, testTime}), nil
	case strings.Contains(q, "SELECT id, device_no, point_code, point_type, unit, alarm_high, alarm_low, status, created_at, updated_at FROM point_mappings"):
		response := rowsResponse(pointFields(), nil)
		if d.tempPoint {
			response.rows = append(response.rows, textRow([]string{"1", testDeviceNo, "TEMP0001", "temp_type", "C", nullValue, nullValue, "enabled", testTime, testTime}))
		}
		if d.humiPoint {
			response.rows = append(response.rows, textRow([]string{"2", testDeviceNo, "HUMI0001", "humi_type", "%", nullValue, nullValue, "enabled", testTime, testTime}))
		}
		response.tag = fmt.Sprintf("SELECT %d", len(response.rows))
		return response, nil
	case strings.Contains(q, "INSERT INTO route_configs") && strings.Contains(q, "RETURNING id, name"):
		d.route = true
		return rowsResponse(routeFields(), []string{"1", "temperature route", testTopic, "point_type", "temp_type", "", "enabled", testTime, testTime}), nil
	case strings.Contains(q, "SELECT topic FROM route_configs"):
		if d.route && strings.Contains(q, "'point_type'") && strings.Contains(q, "'temp_type'") {
			return rowsResponse(fields(field("topic", 1043)), []string{testTopic}), nil
		}
		return rowsResponse(fields(field("topic", 1043)), nil), nil
	case strings.Contains(q, "INSERT INTO dedup_keys"):
		if d.dedup {
			return testQueryResponse{tag: "INSERT 0 0"}, nil
		}
		d.dedup = true
		return testQueryResponse{tag: "INSERT 0 1"}, nil
	case strings.Contains(q, "INSERT INTO telemetry_records"):
		values, err := sqlValues(q)
		if err != nil {
			return testQueryResponse{}, err
		}
		d.record = values
		return testQueryResponse{tag: "INSERT 0 1"}, nil
	case strings.Contains(q, "SELECT point_type, unit, route_topic FROM telemetry_records"):
		responseFields := fields(field("point_type", 1043), field("unit", 1043), field("route_topic", 1043))
		if len(d.record) < 8 {
			return rowsResponse(responseFields, nil), nil
		}
		return rowsResponse(responseFields, []string{d.record[2], d.record[4], d.record[7]}), nil
	case strings.Contains(q, "INSERT INTO outbox_events"):
		values, err := sqlValues(q)
		if err != nil {
			return testQueryResponse{}, err
		}
		d.outbox = append(d.outbox, values)
		return testQueryResponse{tag: "INSERT 0 1"}, nil
	case strings.Contains(q, "SELECT count(*) FROM outbox_events"):
		count := 0
		for _, event := range d.outbox {
			if len(event) >= 2 && event[0] == "telemetry" && event[1] == testTopic {
				count++
			}
		}
		return rowsResponse(fields(field("count", 20)), []string{fmt.Sprint(count)}), nil
	case strings.Contains(q, "INSERT INTO change_history"):
		return testQueryResponse{tag: "INSERT 0 1"}, nil
	default:
		d.unexpected = append(d.unexpected, q)
		return testQueryResponse{}, fmt.Errorf("unexpected query: %s", q)
	}
}

const (
	testTime  = "2026-08-21 00:00:00+00"
	nullValue = "\x00NULL\x00"
)

func deviceFields() []pgproto3.FieldDescription {
	return fields(field("id", 20), field("device_no", 1043), field("name", 1043), field("plant", 1043), field("status", 1043), field("version", 20), field("created_at", 1184), field("updated_at", 1184))
}

func pointFields() []pgproto3.FieldDescription {
	return fields(field("id", 20), field("device_no", 1043), field("point_code", 1043), field("point_type", 1043), field("unit", 1043), field("alarm_high", 701), field("alarm_low", 701), field("status", 1043), field("created_at", 1184), field("updated_at", 1184))
}

func routeFields() []pgproto3.FieldDescription {
	return fields(field("id", 20), field("name", 1043), field("topic", 1043), field("match_type", 1043), field("match_value", 1043), field("target", 1043), field("status", 1043), field("created_at", 1184), field("updated_at", 1184))
}

func field(name string, oid uint32) pgproto3.FieldDescription {
	return pgproto3.FieldDescription{Name: []byte(name), DataTypeOID: oid, DataTypeSize: -1, TypeModifier: -1}
}

func fields(values ...pgproto3.FieldDescription) []pgproto3.FieldDescription { return values }

func rowsResponse(responseFields []pgproto3.FieldDescription, row []string) testQueryResponse {
	response := testQueryResponse{fields: responseFields, tag: "SELECT 0"}
	if row != nil {
		response.rows = [][][]byte{textRow(row)}
		response.tag = "SELECT 1"
	}
	return response
}

func textRow(values []string) [][]byte {
	row := make([][]byte, len(values))
	for i, value := range values {
		if value != nullValue {
			row[i] = []byte(value)
		}
	}
	return row
}

func commandResponse(command string) testQueryResponse {
	return testQueryResponse{tag: command}
}

func normalizeSQL(query string) string { return strings.Join(strings.Fields(query), " ") }

func sqlValues(query string) ([]string, error) {
	upper := strings.ToUpper(query)
	valuesAt := strings.Index(upper, "VALUES")
	if valuesAt < 0 {
		return nil, fmt.Errorf("VALUES not found in %q", query)
	}
	start := strings.IndexByte(query[valuesAt:], '(')
	if start < 0 {
		return nil, fmt.Errorf("opening parenthesis not found in %q", query)
	}
	start += valuesAt
	var values []string
	partStart := start + 1
	quoted := false
	for i := partStart; i < len(query); i++ {
		switch query[i] {
		case '\'':
			if quoted && i+1 < len(query) && query[i+1] == '\'' {
				i++
				continue
			}
			quoted = !quoted
		case ',':
			if !quoted {
				values = append(values, decodeSQLValue(query[partStart:i]))
				partStart = i + 1
			}
		case ')':
			if !quoted {
				values = append(values, decodeSQLValue(query[partStart:i]))
				return values, nil
			}
		}
	}
	return nil, fmt.Errorf("closing parenthesis not found in %q", query)
}

func decodeSQLValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return strings.ReplaceAll(value[1:len(value)-1], "''", "'")
	}
	return value
}

func (d *multiPointTestDB) unexpectedQueries() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.unexpected...)
}
