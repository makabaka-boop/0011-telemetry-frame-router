package ingest

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"telemetry-frame-router/internal/alert"
	"telemetry-frame-router/internal/device"
	"telemetry-frame-router/internal/droplog"
	"telemetry-frame-router/internal/frame"
	"telemetry-frame-router/internal/idempotency"
	"telemetry-frame-router/internal/model"
	"telemetry-frame-router/internal/point"
	"telemetry-frame-router/internal/route"
)

// Errors used for API error mapping.
type Kind int

const (
	KindInvalidFrame Kind = iota
	KindCRCFail
	KindUnregistered
	KindDisabled
	KindInternal
)

type Error struct {
	Kind    Kind
	Code    string
	Message string
	Reason  string
	Cause   error
}

func (e *Error) Error() string { return e.Message }

// Unwrap exposes the wrapped cause so errors.Is / errors.As can traverse the
// underlying frame parse error (e.g. frame.ErrCRC). Without this the HTTP
// error mapper cannot distinguish a CRC failure from a generic invalid frame.
func (e *Error) Unwrap() error { return e.Cause }

type Result struct {
	Status   string `json:"status"`
	Dedup    bool   `json:"dedup"`
	HitCount int64  `json:"hit_count"`
}

// OutboxEmitter persists a downstream event without coupling to a transport.
type OutboxEmitter interface {
	EmitOutbox(ctx context.Context, eventType, topic string, payload any) error
}

// StatsRecorder records per-device aggregates after a frame is processed.
type StatsRecorder interface {
	Upsert(ctx context.Context, deviceNo string, dropped bool) error
}

// Broadcaster pushes realtime events to connected clients (WebSocket hub).
type Broadcaster interface {
	Broadcast(ctx context.Context, eventType string, payload any)
}

type Service struct {
	pool        *pgxpool.Pool
	devices     *device.Service
	points      *point.Service
	routes      *route.Service
	dedup       *idempotency.Service
	drops       *droplog.Service
	alerts      *alert.Service
	outbox      OutboxEmitter
	stats       StatsRecorder
	broadcaster Broadcaster
}

func NewService(pool *pgxpool.Pool, devices *device.Service, points *point.Service, routes *route.Service, dedup *idempotency.Service, drops *droplog.Service) *Service {
	return &Service{pool: pool, devices: devices, points: points, routes: routes, dedup: dedup, drops: drops}
}

// SetAlert wires the threshold alert engine into the ingest pipeline.
func (s *Service) SetAlert(a *alert.Service) { s.alerts = a }

// SetOutbox wires the outbox publisher used for downstream delivery.
func (s *Service) SetOutbox(o OutboxEmitter) { s.outbox = o }

// SetStats wires the per-device aggregate recorder.
func (s *Service) SetStats(st StatsRecorder) { s.stats = st }

// SetBroadcaster wires the realtime push hub.
func (s *Service) SetBroadcaster(b Broadcaster) { s.broadcaster = b }

// Process ingests a raw binary frame and runs the full validation, registration,
// idempotency, parsing, routing and persistence pipeline.
func (s *Service) Process(ctx context.Context, raw []byte) (*Result, error) {
	// 2) parse & validate header/length/crc/device-no
	f, err := frame.Parse(raw)
	if err != nil {
		return nil, s.frameError(ctx, raw, err)
	}

	// 4) registration check
	dev, err := s.devices.Get(ctx, f.DeviceNo)
	if err == device.ErrNotFound {
		_ = s.drops.Add(ctx, droplog.Entry{DeviceNo: &f.DeviceNo, FrameSeq: &f.FrameSeq, Reason: "unregistered_device", RawHex: summarize(raw)})
		if s.stats != nil {
			_ = s.stats.Upsert(ctx, f.DeviceNo, true)
		}
		return nil, &Error{Kind: KindUnregistered, Code: "DEVICE_NOT_REGISTERED", Message: "device not registered", Reason: "unregistered_device"}
	}
	if err != nil {
		return nil, &Error{Kind: KindInternal, Code: "INTERNAL", Message: "internal error"}
	}
	if dev.Status == "disabled" {
		_ = s.drops.Add(ctx, droplog.Entry{DeviceNo: &f.DeviceNo, FrameSeq: &f.FrameSeq, Reason: "device_disabled", RawHex: summarize(raw)})
		if s.stats != nil {
			_ = s.stats.Upsert(ctx, f.DeviceNo, true)
		}
		return nil, &Error{Kind: KindDisabled, Code: "DEVICE_DISABLED", Message: "device disabled", Reason: "device_disabled"}
	}

	// 5) idempotency
	first, hitCount, err := s.dedup.Register(ctx, f.DeviceNo, f.FrameSeq)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Code: "INTERNAL", Message: "internal error"}
	}
	if !first {
		return &Result{Status: "duplicate", Dedup: true, HitCount: hitCount}, nil
	}

	// resolve point type / unit / thresholds
	pointType := ""
	unit := ""
	var alarmHigh, alarmLow *float64
	mappings, err := s.points.GetByDevice(ctx, f.DeviceNo)
	if err != nil {
		_ = s.drops.Add(ctx, droplog.Entry{DeviceNo: &f.DeviceNo, FrameSeq: &f.FrameSeq, Reason: "point_lookup_failed", RawHex: summarize(raw)})
		return nil, &Error{Kind: KindInternal, Code: "INTERNAL", Message: "internal error"}
	}
	for _, m := range mappings {
		if strings.TrimSpace(m.PointCode) == strings.TrimSpace(f.PointCode) {
			pointType = m.PointType
			unit = m.Unit
			alarmHigh = m.AlarmHigh
			alarmLow = m.AlarmLow
			break
		}
	}

	// 6) routing
	topic, err := s.routes.Match(ctx, f.DeviceNo, pointType)
	if err != nil {
		return nil, &Error{Kind: KindInternal, Code: "INTERNAL", Message: "internal error"}
	}

	// persist telemetry record (first occurrence only)
	rec := model.TelemetryRecord{
		DeviceNo:   f.DeviceNo,
		PointCode:  f.PointCode,
		PointType:  pointType,
		Value:      f.Value,
		Unit:       unit,
		FrameSeq:   f.FrameSeq,
		SourceTs:   f.SourceTs,
		IngestedAt: time.Now().UTC(),
		RouteTopic: topic,
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO telemetry_records (device_no, point_code, point_type, value, unit, frame_seq, source_ts, route_topic)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		 ON CONFLICT (device_no, frame_seq) DO NOTHING`,
		rec.DeviceNo, rec.PointCode, rec.PointType, rec.Value, rec.Unit, int64(rec.FrameSeq), rec.SourceTs, rec.RouteTopic); err != nil {
		return nil, &Error{Kind: KindInternal, Code: "INTERNAL", Message: "internal error"}
	}

	// downstream delivery via outbox for the routed topic
	if s.outbox != nil && topic != "" {
		_ = s.outbox.EmitOutbox(ctx, "telemetry", topic, rec)
	}

	// per-device aggregate statistics
	if s.stats != nil {
		_ = s.stats.Upsert(ctx, f.DeviceNo, false)
	}

	// threshold alert evaluation
	if s.alerts != nil {
		_, _ = s.alerts.Evaluate(ctx, alert.Evaluation{
			DeviceNo:  f.DeviceNo,
			PointCode: f.PointCode,
			PointType: pointType,
			Value:     f.Value,
			Unit:      unit,
			AlarmHigh: alarmHigh,
			AlarmLow:  alarmLow,
			Topic:     topic,
		})
	}

	// realtime push to connected clients
	if s.broadcaster != nil {
		s.broadcaster.Broadcast(ctx, "record", rec)
	}

	return &Result{Status: "stored", Dedup: false, HitCount: 1}, nil
}

func (s *Service) frameError(ctx context.Context, raw []byte, parseErr error) *Error {
	reason := mapFrameErrReason(parseErr)
	code, message := mapFrameErr(parseErr)
	deviceNo, frameSeq := frameDeviceSeq(raw)
	_ = s.drops.Add(ctx, droplog.Entry{
		DeviceNo: deviceNo,
		FrameSeq: frameSeq,
		Reason:   reason,
		RawHex:   summarize(raw),
	})
	return &Error{
		Kind:    kindFor(parseErr),
		Code:    code,
		Message: message,
		Reason:  reason,
		Cause:   parseErr,
	}
}

func mapFrameErrReason(err error) string {
	switch {
	case errors.Is(err, frame.ErrBadHeader):
		return "invalid_frame_header"
	case errors.Is(err, frame.ErrBadLength):
		return "invalid_frame_length"
	case errors.Is(err, frame.ErrBadDeviceNo):
		return "invalid_device_no"
	case errors.Is(err, frame.ErrCRC):
		return "crc_fail"
	case errors.Is(err, frame.ErrTooShort):
		return "frame_too_short"
	default:
		return "invalid_frame"
	}
}

func mapFrameErr(err error) (code, msg string) {
	switch {
	case errors.Is(err, frame.ErrCRC):
		return "FRAME_CRC_FAIL", "crc16 mismatch"
	case errors.Is(err, frame.ErrBadDeviceNo):
		return "INVALID_FRAME", "invalid device number format"
	default:
		return "INVALID_FRAME", "invalid frame"
	}
}

func kindFor(err error) Kind {
	if errors.Is(err, frame.ErrCRC) {
		return KindCRCFail
	}
	return KindInvalidFrame
}

func summarize(raw []byte) string {
	s := hex.EncodeToString(raw)
	if len(s) > 64 {
		s = s[:64] + "..."
	}
	return s
}

func frameDeviceSeq(raw []byte) (*string, *uint32) {
	if len(raw) < 21 {
		return nil, nil
	}
	dev := string(raw[5:17])
	seq := uint32(0)
	seq = uint32(raw[17])<<24 | uint32(raw[18])<<16 | uint32(raw[19])<<8 | uint32(raw[20])
	return &dev, &seq
}
