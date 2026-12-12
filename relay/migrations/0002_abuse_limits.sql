-- Abuse limits: per-IP counters (salted IP hashes only, never raw IPs) and
-- operator-editable global settings.
CREATE TABLE ip_counters (
  bucket TEXT NOT NULL,
  ip_hash TEXT NOT NULL,
  window INTEGER NOT NULL,
  count INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (bucket, ip_hash, window)
);

CREATE TABLE relay_settings (
  key TEXT PRIMARY KEY,
  value INTEGER NOT NULL
);

INSERT INTO relay_settings (key, value) VALUES
  ('registrations_open', 1),
  ('max_rooms', 10000),
  ('register_per_ip_day', 5),
  ('join_per_ip_hour', 60);
