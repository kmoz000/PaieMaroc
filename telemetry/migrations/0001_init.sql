-- Crash grouping for operator triage. Bodies live in R2 (radex-paierh-crashes).
CREATE TABLE crash_groups (
  fingerprint   TEXT PRIMARY KEY,         -- 32 hex chars, sha-256 of kind + error type + top frames
  kind          TEXT NOT NULL,            -- go_panic, go_fatal, js_error, react_render, pg_start, updater, error
  title         TEXT NOT NULL,            -- scrubbed error type / first message line, ≤ 200 chars
  first_seen    INTEGER NOT NULL,         -- ms since epoch
  last_seen     INTEGER NOT NULL,
  count         INTEGER NOT NULL DEFAULT 0,
  installs_hint INTEGER NOT NULL DEFAULT 0, -- reports from distinct installs on distinct days (approximate)
  first_version TEXT NOT NULL,
  last_version  TEXT NOT NULL,
  last_os       TEXT NOT NULL,
  status        TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'fixed', 'ignored')),
  fixed_version TEXT,                     -- last_version when marked fixed; a newer report reopens the group
  last_sample   TEXT                      -- R2 key of the latest body
);
CREATE INDEX crash_groups_last_seen ON crash_groups (status, last_seen DESC);

-- R2 keys of recent bodies per group (purged after 90 days, like the bucket lifecycle rule).
CREATE TABLE crash_samples (
  key         TEXT PRIMARY KEY,
  fingerprint TEXT NOT NULL,
  version     TEXT NOT NULL,
  os          TEXT NOT NULL,
  manual      INTEGER NOT NULL DEFAULT 0,
  received_at INTEGER NOT NULL
);
CREATE INDEX crash_samples_group ON crash_samples (fingerprint, received_at DESC);
CREATE INDEX crash_samples_age ON crash_samples (received_at);

-- Daily aggregates kept 12 months (Analytics Engine keeps 3). No install ID.
-- kind: usage (name = feature), timing (name = metric), session (name = app_start),
-- crash (name = crash kind), install (name = size bucket, e.g. employees:10-49).
CREATE TABLE daily_rollups (
  day      TEXT NOT NULL,
  kind     TEXT NOT NULL,
  name     TEXT NOT NULL,
  version  TEXT NOT NULL,
  os       TEXT NOT NULL,
  value    REAL NOT NULL DEFAULT 0,   -- counts; for timings, sum of p50 × n
  value2   REAL NOT NULL DEFAULT 0,   -- timings: sum of p95 × n
  n        INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (day, kind, name, version, os)
);

-- One accepted usage batch per install and day (salted hash, purged after 35 days).
CREATE TABLE day_batches (
  day          TEXT NOT NULL,
  install_hash TEXT NOT NULL,
  PRIMARY KEY (day, install_hash)
);
