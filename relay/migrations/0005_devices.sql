-- Protocol v3 (V3.11): join by device ID. A device claims its member keys under a deviceId (first keys pinned,
-- a different key set waits as `pending_*` until an admin re-confirms it); room admins authorise a deviceId and
-- the room mirrors each authorisation here so the device can read its sealed invite. Rust relay only.
CREATE TABLE device_claims (
  device_id TEXT PRIMARY KEY,
  kid TEXT NOT NULL,
  sig_pub TEXT NOT NULL,
  x_pub TEXT NOT NULL,
  kem_pub TEXT NOT NULL,
  label TEXT NOT NULL,
  os TEXT NOT NULL,
  first_seen INTEGER NOT NULL,
  last_seen INTEGER NOT NULL,
  ip_hash TEXT NOT NULL,
  discoverable_until INTEGER NOT NULL DEFAULT 0,
  pending_kid TEXT NOT NULL DEFAULT '',
  pending_sig_pub TEXT NOT NULL DEFAULT '',
  pending_x_pub TEXT NOT NULL DEFAULT '',
  pending_kem_pub TEXT NOT NULL DEFAULT ''
);
CREATE INDEX device_claims_nearby ON device_claims (ip_hash, discoverable_until);

CREATE TABLE device_auths (
  room_id TEXT NOT NULL,
  device_id TEXT NOT NULL,
  kid TEXT NOT NULL,
  status TEXT NOT NULL,
  role TEXT NOT NULL,
  sites TEXT NOT NULL,
  kind TEXT NOT NULL,
  sealed TEXT NOT NULL,
  at INTEGER NOT NULL,
  PRIMARY KEY (room_id, device_id)
);
CREATE INDEX device_auths_device ON device_auths (device_id);
