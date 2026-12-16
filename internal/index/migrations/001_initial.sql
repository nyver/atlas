CREATE TABLE files (
  id INTEGER PRIMARY KEY,
  path TEXT NOT NULL, path_key TEXT NOT NULL UNIQUE,
  norm_path TEXT NOT NULL, name_key TEXT NOT NULL, basename_key TEXT NOT NULL,
  kind TEXT NOT NULL, extension TEXT NOT NULL, title TEXT NOT NULL, status_key TEXT NOT NULL,
  bytes INTEGER NOT NULL CHECK(bytes >= 0), mtime_ns INTEGER NOT NULL,
  last_opened_ns INTEGER NOT NULL DEFAULT 0,
  revision TEXT NOT NULL, meta_json TEXT NOT NULL DEFAULT '{}',
  state TEXT NOT NULL CHECK(state IN ('ready','stale','error','skipped')),
  seen_generation INTEGER NOT NULL, error_code TEXT
);
CREATE INDEX files_kind ON files(kind,state);
CREATE INDEX files_norm_path ON files(norm_path);
CREATE INDEX files_basename ON files(basename_key);
CREATE TABLE aliases (
  file_id INTEGER NOT NULL REFERENCES files ON DELETE CASCADE,
  alias_key TEXT NOT NULL, PRIMARY KEY(file_id,alias_key)
);
CREATE INDEX aliases_by_key ON aliases(alias_key,file_id);
CREATE TABLE tags (
  file_id INTEGER NOT NULL REFERENCES files ON DELETE CASCADE,
  tag_key TEXT NOT NULL, PRIMARY KEY(file_id,tag_key)
);
CREATE INDEX tags_by_key ON tags(tag_key,file_id);
CREATE TABLE headings (
  file_id INTEGER NOT NULL REFERENCES files ON DELETE CASCADE,
  line INTEGER NOT NULL CHECK(line >= 1), level INTEGER NOT NULL,
  title TEXT NOT NULL, anchor_key TEXT NOT NULL,
  PRIMARY KEY(file_id,line)
);
CREATE TABLE links (
  id INTEGER PRIMARY KEY,
  from_id INTEGER NOT NULL REFERENCES files ON DELETE CASCADE,
  to_id INTEGER REFERENCES files ON DELETE SET NULL,
  raw_target TEXT NOT NULL, target_key TEXT NOT NULL, anchor TEXT NOT NULL,
  label TEXT NOT NULL, wiki INTEGER NOT NULL CHECK(wiki IN (0,1)),
  relation TEXT NOT NULL CHECK(relation IN ('wiki','markdown','embed','property')),
  line INTEGER NOT NULL CHECK(line >= 1),
  state TEXT NOT NULL CHECK(state IN ('resolved','missing','ambiguous','blocked','missing_anchor'))
);
CREATE INDEX links_back ON links(to_id,from_id);
CREATE INDEX links_from ON links(from_id);
CREATE INDEX links_target ON links(target_key);
CREATE TRIGGER mark_missing BEFORE DELETE ON files BEGIN
  UPDATE links SET state='missing', to_id=NULL WHERE to_id=old.id;
END;
CREATE TABLE chunks (
  id INTEGER PRIMARY KEY,
  file_id INTEGER NOT NULL REFERENCES files ON DELETE CASCADE,
  ordinal INTEGER NOT NULL CHECK(ordinal >= 0),
  title TEXT NOT NULL, heading TEXT NOT NULL, path TEXT NOT NULL, body TEXT NOT NULL,
  first_line INTEGER NOT NULL CHECK(first_line >= 1),
  last_line INTEGER NOT NULL CHECK(last_line >= first_line),
  chunk_hash TEXT NOT NULL, UNIQUE(file_id,ordinal)
);
CREATE VIRTUAL TABLE search_fts USING fts5(
  title,heading,path,body,content='chunks',content_rowid='id',
  tokenize='unicode61 remove_diacritics 0',prefix='2 3 4'
);
CREATE TRIGGER chunks_ai AFTER INSERT ON chunks BEGIN
  INSERT INTO search_fts(rowid,title,heading,path,body)
  VALUES(new.id,new.title,new.heading,new.path,new.body);
END;
CREATE TRIGGER chunks_ad AFTER DELETE ON chunks BEGIN
  INSERT INTO search_fts(search_fts,rowid,title,heading,path,body)
  VALUES('delete',old.id,old.title,old.heading,old.path,old.body);
END;
CREATE TRIGGER chunks_au AFTER UPDATE ON chunks BEGIN
  INSERT INTO search_fts(search_fts,rowid,title,heading,path,body)
  VALUES('delete',old.id,old.title,old.heading,old.path,old.body);
  INSERT INTO search_fts(rowid,title,heading,path,body)
  VALUES(new.id,new.title,new.heading,new.path,new.body);
END;
PRAGMA user_version=1;
