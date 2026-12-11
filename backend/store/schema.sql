CREATE TABLE IF NOT EXISTS subscriptions (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  url TEXT NOT NULL,
  auto_update BOOLEAN NOT NULL DEFAULT TRUE,
  interval_minutes INT NOT NULL DEFAULT 1440 CHECK (interval_minutes BETWEEN 30 AND 10080),
  node_count INT NOT NULL DEFAULT 0,
  updated_ok_at TIMESTAMPTZ,
  last_error TEXT NOT NULL DEFAULT '',
  last_error_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS egresses (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  subscription_id TEXT NOT NULL REFERENCES subscriptions(id) ON DELETE RESTRICT,
  node_name TEXT NOT NULL,
  listen_port INT NOT NULL UNIQUE CHECK (listen_port BETWEEN 1 AND 65535),
  username TEXT NOT NULL,
  password TEXT NOT NULL,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  last_test JSONB,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS settings (
  key TEXT PRIMARY KEY,
  value JSONB NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS egress_usage_buckets (
  egress_id TEXT NOT NULL,
  bucket_start TIMESTAMPTZ NOT NULL,
  upload_bytes BIGINT NOT NULL DEFAULT 0,
  download_bytes BIGINT NOT NULL DEFAULT 0,
  connections BIGINT NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (egress_id, bucket_start)
);

CREATE INDEX IF NOT EXISTS idx_egress_usage_bucket_start ON egress_usage_buckets (bucket_start);
