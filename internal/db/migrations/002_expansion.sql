CREATE TABLE IF NOT EXISTS alerts (
    id BIGSERIAL PRIMARY KEY,
    device_no VARCHAR(32) NOT NULL,
    point_code VARCHAR(64) NOT NULL,
    point_type VARCHAR(64) NOT NULL DEFAULT '',
    alert_type VARCHAR(16) NOT NULL,
    threshold DOUBLE PRECISION,
    value DOUBLE PRECISION NOT NULL,
    unit VARCHAR(32) NOT NULL DEFAULT '',
    status VARCHAR(16) NOT NULL DEFAULT 'active',
    route_topic VARCHAR(255) NOT NULL DEFAULT '',
    triggered_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    acknowledged_at TIMESTAMPTZ,
    recovered_at TIMESTAMPTZ,
    ack_by VARCHAR(64) NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_alerts_device ON alerts(device_no);
CREATE INDEX IF NOT EXISTS idx_alerts_status ON alerts(status);

CREATE TABLE IF NOT EXISTS outbox_events (
    id BIGSERIAL PRIMARY KEY,
    event_type VARCHAR(32) NOT NULL,
    topic VARCHAR(255) NOT NULL,
    payload JSONB NOT NULL,
    status VARCHAR(16) NOT NULL DEFAULT 'pending',
    attempts INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_error TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    delivered_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_outbox_status ON outbox_events(status, next_attempt_at);

CREATE TABLE IF NOT EXISTS device_stats (
    device_no VARCHAR(32) NOT NULL PRIMARY KEY,
    report_count BIGINT NOT NULL DEFAULT 0,
    drop_count BIGINT NOT NULL DEFAULT 0,
    last_seen_at TIMESTAMPTZ,
    online_status VARCHAR(16) NOT NULL DEFAULT 'offline',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS import_jobs (
    id BIGSERIAL PRIMARY KEY,
    kind VARCHAR(16) NOT NULL,
    total_rows INTEGER NOT NULL DEFAULT 0,
    ok_rows INTEGER NOT NULL DEFAULT 0,
    failed_rows INTEGER NOT NULL DEFAULT 0,
    errors JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
