-- Room registry and operator analytics. Event logs, tokens and key wraps live
-- in each room's Durable Object (SQLite); this database mirrors metadata only.
CREATE TABLE rooms (
  id TEXT PRIMARY KEY,
  owner_kid TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL,
  epoch INTEGER NOT NULL DEFAULT 1,
  head_seq INTEGER NOT NULL DEFAULT 0,
  event_count INTEGER NOT NULL DEFAULT 0,
  event_bytes INTEGER NOT NULL DEFAULT 0,
  last_event_at INTEGER,
  rate_limit_bps INTEGER NOT NULL DEFAULT 102400,
  token_max_uses INTEGER NOT NULL DEFAULT 3,
  backup_enabled INTEGER NOT NULL DEFAULT 0,
  backup_quota_bytes INTEGER NOT NULL DEFAULT 0,
  backup_used_bytes INTEGER NOT NULL DEFAULT 0,
  suspended INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE members (
  room_id TEXT NOT NULL REFERENCES rooms(id) ON DELETE CASCADE,
  kid TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL,
  sites TEXT NOT NULL DEFAULT '*',
  status TEXT NOT NULL CHECK (status IN ('pending', 'active', 'revoked')),
  joined_at INTEGER NOT NULL,
  last_seen_at INTEGER,
  events INTEGER NOT NULL DEFAULT 0,
  bytes_in INTEGER NOT NULL DEFAULT 0,
  bytes_out INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (room_id, kid)
);

CREATE INDEX members_status ON members(status);
CREATE INDEX rooms_last_event ON rooms(last_event_at);
