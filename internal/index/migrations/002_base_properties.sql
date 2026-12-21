ALTER TABLE files ADD COLUMN base_header_error INTEGER NOT NULL DEFAULT 0 CHECK(base_header_error IN (0,1));
ALTER TABLE files ADD COLUMN base_field_errors INTEGER NOT NULL DEFAULT 0 CHECK(base_field_errors >= 0);
CREATE TABLE base_properties (
  file_id INTEGER NOT NULL REFERENCES files ON DELETE CASCADE,
  key TEXT NOT NULL,
  kind TEXT NOT NULL CHECK(kind IN ('string','number','boolean','date','null','list','error')),
  value TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(file_id, key)
);
PRAGMA user_version=2;
