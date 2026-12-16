-- Protocol v3 (PROTOCOL.md V3.8): public keys of the app releases the relay accepts, and the switch that makes
-- the app proof mandatory (0 = a missing proof is allowed, a present one is still verified). Read by the Rust
-- relay only; the TypeScript relay ignores both.
CREATE TABLE app_releases (
  kid TEXT PRIMARY KEY,
  version TEXT NOT NULL,
  pub TEXT NOT NULL,
  active INTEGER NOT NULL DEFAULT 1,
  added_at INTEGER NOT NULL
);

INSERT OR IGNORE INTO relay_settings (key, value) VALUES ('app_proof_required', 0);
