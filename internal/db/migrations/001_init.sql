CREATE TABLE IF NOT EXISTS devices (
    id BIGSERIAL PRIMARY KEY,
    device_no VARCHAR(32) NOT NULL UNIQUE,
    name VARCHAR(128) NOT NULL,
    plant VARCHAR(128) NOT NULL DEFAULT '',
    status VARCHAR(16) NOT NULL DEFAULT 'registered',
    version BIGINT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS point_mappings (
    id BIGSERIAL PRIMARY KEY,
    device_no VARCHAR(32) NOT NULL REFERENCES devices(device_no) ON DELETE CASCADE,
    point_code VARCHAR(64) NOT NULL,
    point_type VARCHAR(64) NOT NULL,
    unit VARCHAR(32) NOT NULL DEFAULT '',
    alarm_high DOUBLE PRECISION,
    alarm_low DOUBLE PRECISION,
    status VARCHAR(16) NOT NULL DEFAULT 'enabled',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (device_no, point_code)
);

CREATE TABLE IF NOT EXISTS route_configs (
    id BIGSERIAL PRIMARY KEY,
    name VARCHAR(128) NOT NULL,
    topic VARCHAR(255) NOT NULL,
    match_type VARCHAR(16) NOT NULL,
    match_value VARCHAR(128) NOT NULL,
    target VARCHAR(255) NOT NULL DEFAULT '',
    status VARCHAR(16) NOT NULL DEFAULT 'enabled',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS telemetry_records (
    id BIGSERIAL PRIMARY KEY,
    device_no VARCHAR(32) NOT NULL,
    point_code VARCHAR(64) NOT NULL,
    point_type VARCHAR(64) NOT NULL DEFAULT '',
    value DOUBLE PRECISION NOT NULL,
    unit VARCHAR(32) NOT NULL DEFAULT '',
    frame_seq BIGINT NOT NULL,
    source_ts BIGINT NOT NULL,
    ingested_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    route_topic VARCHAR(255) NOT NULL DEFAULT '',
    UNIQUE (device_no, frame_seq)
);

CREATE TABLE IF NOT EXISTS dedup_keys (
    device_no VARCHAR(32) NOT NULL,
    frame_seq BIGINT NOT NULL,
    hit_count BIGINT NOT NULL DEFAULT 1,
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (device_no, frame_seq)
);

CREATE TABLE IF NOT EXISTS frame_drop_logs (
    id BIGSERIAL PRIMARY KEY,
    device_no VARCHAR(32),
    frame_seq BIGINT,
    reason VARCHAR(64) NOT NULL,
    raw_hex TEXT NOT NULL DEFAULT '',
    dropped_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS change_history (
    id BIGSERIAL PRIMARY KEY,
    entity_type VARCHAR(16) NOT NULL,
    entity_key VARCHAR(128) NOT NULL,
    operation VARCHAR(16) NOT NULL,
    before_json TEXT,
    after_json TEXT,
    operator VARCHAR(64) NOT NULL DEFAULT '',
    changed_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_records_device ON telemetry_records(device_no);
CREATE INDEX IF NOT EXISTS idx_records_ingested ON telemetry_records(ingested_at);
CREATE INDEX IF NOT EXISTS idx_drop_reason ON frame_drop_logs(reason);
CREATE INDEX IF NOT EXISTS idx_history_entity ON change_history(entity_type, entity_key);
