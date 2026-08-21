package model

import "time"

type Device struct {
	ID        int64     `json:"id"`
	DeviceNo  string    `json:"device_no"`
	Name      string    `json:"name"`
	Plant     string    `json:"plant"`
	Status    string    `json:"status"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type PointMapping struct {
	ID        int64     `json:"id"`
	DeviceNo  string    `json:"device_no"`
	PointCode string    `json:"point_code"`
	PointType string    `json:"point_type"`
	Unit      string    `json:"unit"`
	AlarmHigh *float64  `json:"alarm_high"`
	AlarmLow  *float64  `json:"alarm_low"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RoutingPoint is the compact point representation used while resolving a
// telemetry frame.
type RoutingPoint struct {
	ID        int64
	DeviceNo  string
	PointCode []byte
	PointType []byte
	Unit      []byte
	AlarmHigh *float64
	AlarmLow  *float64
}

func (p RoutingPoint) PointCodeString() string { return string(p.PointCode) }

func (p RoutingPoint) PointTypeString() string { return string(p.PointType) }

func (p RoutingPoint) UnitString() string { return string(p.Unit) }

type RouteConfig struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Topic      string    `json:"topic"`
	MatchType  string    `json:"match_type"`
	MatchValue string    `json:"match_value"`
	Target     string    `json:"target"`
	Status     string    `json:"status"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type TelemetryRecord struct {
	ID         int64     `json:"id"`
	DeviceNo   string    `json:"device_no"`
	PointCode  string    `json:"point_code"`
	PointType  string    `json:"point_type"`
	Value      float64   `json:"value"`
	Unit       string    `json:"unit"`
	FrameSeq   uint32    `json:"frame_seq"`
	SourceTs   int64     `json:"source_ts"`
	IngestedAt time.Time `json:"ingested_at"`
	RouteTopic string    `json:"route_topic"`
}

type FrameDropLog struct {
	ID        int64     `json:"id"`
	DeviceNo  *string   `json:"device_no"`
	FrameSeq  *uint32   `json:"frame_seq"`
	Reason    string    `json:"reason"`
	RawHex    string    `json:"raw_hex"`
	DroppedAt time.Time `json:"dropped_at"`
}

type ChangeHistory struct {
	ID         int64     `json:"id"`
	EntityType string    `json:"entity_type"`
	EntityKey  string    `json:"entity_key"`
	Operation  string    `json:"operation"`
	BeforeJSON *string   `json:"before_json"`
	AfterJSON  *string   `json:"after_json"`
	Operator   string    `json:"operator"`
	ChangedAt  time.Time `json:"changed_at"`
}

type Page[T any] struct {
	Items  []T   `json:"items"`
	Total  int64 `json:"total"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}

// Alert represents a threshold violation detected from a telemetry value.
type Alert struct {
	ID             int64      `json:"id"`
	DeviceNo       string     `json:"device_no"`
	PointCode      string     `json:"point_code"`
	PointType      string     `json:"point_type"`
	AlertType      string     `json:"alert_type"`
	Threshold      *float64   `json:"threshold"`
	Value          float64    `json:"value"`
	Unit           string     `json:"unit"`
	Status         string     `json:"status"`
	RouteTopic     string     `json:"route_topic"`
	TriggeredAt    time.Time  `json:"triggered_at"`
	AcknowledgedAt *time.Time `json:"acknowledged_at"`
	RecoveredAt    *time.Time `json:"recovered_at"`
	AckBy          string     `json:"ack_by"`
}

// OutboxEvent is a persisted downstream delivery intent awaiting a worker.
type OutboxEvent struct {
	ID            int64      `json:"id"`
	EventType     string     `json:"event_type"`
	Topic         string     `json:"topic"`
	Payload       string     `json:"payload"`
	Status        string     `json:"status"`
	Attempts      int        `json:"attempts"`
	NextAttemptAt time.Time  `json:"next_attempt_at"`
	LastError     string     `json:"last_error"`
	CreatedAt     time.Time  `json:"created_at"`
	DeliveredAt   *time.Time `json:"delivered_at"`
}

// DeviceStat is an aggregate of a single device's reporting behaviour.
type DeviceStat struct {
	DeviceNo     string     `json:"device_no"`
	ReportCount  int64      `json:"report_count"`
	DropCount    int64      `json:"drop_count"`
	LastSeenAt   *time.Time `json:"last_seen_at"`
	OnlineStatus string     `json:"online_status"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// ImportJob captures the outcome of a CSV batch import.
type ImportJob struct {
	ID         int64     `json:"id"`
	Kind       string    `json:"kind"`
	TotalRows  int       `json:"total_rows"`
	OKRows     int       `json:"ok_rows"`
	FailedRows int       `json:"failed_rows"`
	Errors     string    `json:"errors"`
	CreatedAt  time.Time `json:"created_at"`
}

// StatsSummary is the aggregated service-level statistics returned by /api/v1/stats.
type StatsSummary struct {
	TotalReports     int64     `json:"total_reports"`
	TotalDrops       int64     `json:"total_drops"`
	DropRate         float64   `json:"drop_rate"`
	ActiveDevices    int64     `json:"active_devices"`
	OnlineDevices    int64     `json:"online_devices"`
	ActiveAlerts     int64     `json:"active_alerts"`
	PendingOutbox    int64     `json:"pending_outbox"`
	ThroughputPerMin float64   `json:"throughput_per_min"`
	GeneratedAt      time.Time `json:"generated_at"`
}

type DeviceInput struct {
	DeviceNo string `json:"device_no"`
	Name     string `json:"name"`
	Plant    string `json:"plant"`
}

type PointInput struct {
	DeviceNo  string   `json:"device_no"`
	PointCode string   `json:"point_code"`
	PointType string   `json:"point_type"`
	Unit      string   `json:"unit"`
	AlarmHigh *float64 `json:"alarm_high"`
	AlarmLow  *float64 `json:"alarm_low"`
}

type RouteInput struct {
	Name       string `json:"name"`
	Topic      string `json:"topic"`
	MatchType  string `json:"match_type"`
	MatchValue string `json:"match_value"`
	Target     string `json:"target"`
}
