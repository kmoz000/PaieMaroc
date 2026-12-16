-- Protocol v2 (PROTOCOL.md V2.2, V2.6, V2.7): per-room protocol and limits,
-- installation kind of each member, owner key backups.
ALTER TABLE rooms ADD COLUMN protocol INTEGER NOT NULL DEFAULT 1;
ALTER TABLE rooms ADD COLUMN max_clones_per_site INTEGER NOT NULL DEFAULT 5;
ALTER TABLE rooms ADD COLUMN max_branch_sites INTEGER NOT NULL DEFAULT 3;
ALTER TABLE rooms ADD COLUMN max_users_per_installation INTEGER NOT NULL DEFAULT 10;

ALTER TABLE members ADD COLUMN kind TEXT NOT NULL DEFAULT 'main';

CREATE TABLE key_backups (
  room_id TEXT PRIMARY KEY,
  blob TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

INSERT OR IGNORE INTO relay_settings (key, value) VALUES
  ('default_max_clones_per_site', 5),
  ('default_max_branch_sites', 3),
  ('default_max_users_per_installation', 10);
