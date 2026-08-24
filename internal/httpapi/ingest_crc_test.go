package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/droplog"
	"telemetry-frame-router/internal/frame"
	"telemetry-frame-router/internal/ingest"
)

type crcTestOutbox struct{ calls int }

func (o *crcTestOutbox) EmitOutbox(context.Context, string, string, any) error {
	o.calls++
	return nil
}

type crcTestStats struct{ calls int }

func (s *crcTestStats) Upsert(context.Context, string, bool) error {
	s.calls++
	return nil
}

type crcTestBroadcaster struct{ calls int }

func (b *crcTestBroadcaster) Broadcast(context.Context, string, any) {
	b.calls++
}

func noDialPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig("postgres://test:test@127.0.0.1:1/test")
	if err != nil {
		t.Fatalf("parse pool config: %v", err)
	}
	cfg.MinConns = 0
	cfg.MaxConns = 1
	cfg.ConnConfig.DialFunc = func(context.Context, string, string) (net.Conn, error) {
		return nil, errors.New("dial disabled for test")
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestIngestFrameCRCMismatchResponseAndNoSideEffects(t *testing.T) {
	raw := frame.Build(1, "DEV00000001", 9001, 1700000000, "TEMP0001", 21.5)
	if len(raw) != frame.TotalFrameLen {
		t.Fatalf("built frame length = %d, want %d", len(raw), frame.TotalFrameLen)
	}
	parsed, err := frame.Parse(raw)
	if err != nil {
		t.Fatalf("valid frame parse: %v", err)
	}
	if parsed.DeviceNo != "DEV00000001" || parsed.FrameSeq != 9001 || parsed.PointCode != "TEMP0001" {
		t.Fatalf("parsed valid frame = %+v", parsed)
	}

	damaged := append([]byte(nil), raw...)
	damaged[len(damaged)-1] ^= 0x01
	if _, err := frame.Parse(damaged); !errors.Is(err, frame.ErrCRC) {
		t.Fatalf("damaged frame parse error = %v, want crc16 mismatch", err)
	}

	drops := droplog.NewService(noDialPool(t))
	svc := ingest.NewService(nil, nil, nil, nil, nil, drops)
	outbox := &crcTestOutbox{}
	stats := &crcTestStats{}
	broadcaster := &crcTestBroadcaster{}
	svc.SetOutbox(outbox)
	svc.SetStats(stats)
	svc.SetBroadcaster(broadcaster)
	h := NewHandlers(nil, nil, nil, nil, nil, nil, svc)

	req := httptest.NewRequest(http.MethodPost, "/ingest", bytes.NewReader(damaged))
	rec := httptest.NewRecorder()
	h.IngestFrame(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnprocessableEntity)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("content type = %q, want application/json", got)
	}
	var body errorBody
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	if body.Error.Code != "FRAME_CRC_FAIL" {
		t.Fatalf("error code = %q, want FRAME_CRC_FAIL", body.Error.Code)
	}
	if body.Error.Message != "crc16 mismatch" {
		t.Fatalf("error message = %q, want crc16 mismatch", body.Error.Message)
	}
	if outbox.calls != 0 || stats.calls != 0 || broadcaster.calls != 0 {
		t.Fatalf("side effects: outbox=%d stats=%d broadcasts=%d, want all zero", outbox.calls, stats.calls, broadcaster.calls)
	}
}
