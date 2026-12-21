package index

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"

	"atlas/internal/document"
)

//go:embed migrations/001_initial.sql
var schema string

//go:embed migrations/002_base_properties.sql
var schemaV2 string

const currentSchemaVersion = 2

var (
	ErrCorrupt  = errors.New("index integrity check failed")
	ErrSchema   = errors.New("unsupported index schema")
	ErrBusy     = errors.New("index job already in progress")
	ErrDisabled = errors.New("index unavailable")
	ErrCursor   = errors.New("index cursor expired")
	ErrUpgrade  = errors.New("index upgrade in progress")
)

type store struct {
	corrupt        atomic.Bool
	writer, reader *sql.DB
	filename       string
	version        int
}

func (s *store) checked(err error) error {
	err = sqliteError(err)
	if errors.Is(err, ErrCorrupt) {
		s.corrupt.Store(true)
	}
	return err
}

func openStore(ctx context.Context, filename string) (*store, error) {
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		return nil, err
	}
	dsn := databaseURI(filename)
	writer, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	writer.SetMaxOpenConns(1)
	var reader *sql.DB
	open := false
	defer func() {
		if !open {
			_ = writer.Close()
			if reader != nil {
				_ = reader.Close()
			}
		}
	}()
	var version int
	if err := writer.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return nil, sqliteError(err)
	}
	if version < 0 || version > currentSchemaVersion {
		return nil, ErrSchema
	}
	var mode string
	if err := writer.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return nil, sqliteError(err)
	}
	if mode != "wal" {
		return nil, fmt.Errorf("%w: WAL unavailable", ErrDisabled)
	}
	if version == 0 {
		// New databases are created by applying the frozen v1 schema and the
		// v2 migration sequentially, exactly like an upgrade of an empty file.
		if err := transaction(ctx, writer, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, schema); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, schemaV2)
			return err
		}); err != nil {
			return nil, err
		}
		version = currentSchemaVersion
	}
	reader, err = sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	reader.SetMaxOpenConns(4)
	s := &store{writer: writer, reader: reader, filename: filename, version: version}
	if err := s.integrity(ctx); err != nil {
		return nil, err
	}
	open = true
	return s, nil
}

func databaseURI(filename string) string {
	absolute := filepath.ToSlash(filename)
	if !strings.HasPrefix(absolute, "/") {
		absolute = "/" + absolute
	}
	address := url.URL{Scheme: "file", Path: absolute}
	params := url.Values{"_pragma": {"busy_timeout(3000)", "foreign_keys(1)"}}
	address.RawQuery = params.Encode()
	return address.String()
}

func sqliteError(err error) error {
	var driver interface{ Code() int }
	if errors.As(err, &driver) {
		switch driver.Code() & 255 {
		case 11, 26: // SQLITE_CORRUPT, SQLITE_NOTADB
			return fmt.Errorf("%w: %w", ErrCorrupt, err)
		case 5, 6: // SQLITE_BUSY, SQLITE_LOCKED
			return fmt.Errorf("%w: %w", ErrBusy, err)
		}
	}
	return err
}

func (s *store) close() error {
	return errors.Join(s.reader.Close(), s.writer.Close())
}

func (s *store) hasFiles(ctx context.Context) (bool, error) {
	var exists int
	if err := s.reader.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM files LIMIT 1)").Scan(&exists); err != nil {
		return false, sqliteError(err)
	}
	return exists != 0, nil
}

func (s *store) markOpened(ctx context.Context, paths map[string]int64) error {
	if len(paths) == 0 {
		return nil
	}
	return transaction(ctx, s.writer, func(tx *sql.Tx) error {
		for key, timestamp := range paths {
			if _, err := tx.ExecContext(ctx, "UPDATE files SET last_opened_ns=? WHERE path_key=? AND last_opened_ns<?",
				timestamp, key, timestamp); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *store) openedPaths(ctx context.Context) (map[string]int64, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT path_key,last_opened_ns FROM files WHERE last_opened_ns>0
		ORDER BY last_opened_ns DESC LIMIT 1000`)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	paths := map[string]int64{}
	for rows.Next() {
		var key string
		var time int64
		if err := rows.Scan(&key, &time); err != nil {
			return nil, err
		}
		paths[key] = time
	}
	return paths, rows.Err()
}

func (s *store) checkpoint(ctx context.Context) error {
	var busy, logFrames, checkpointed int
	err := s.writer.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logFrames, &checkpointed)
	if err != nil {
		return sqliteError(err)
	}
	if busy != 0 || logFrames != checkpointed {
		return ErrBusy
	}
	return nil
}

func (s *store) integrity(ctx context.Context) error {
	var checked string
	if err := s.writer.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&checked); err != nil {
		return sqliteError(err)
	}
	if checked != "ok" {
		return ErrCorrupt
	}
	var badForeignKey int
	if err := s.writer.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)").Scan(&badForeignKey); err != nil {
		return sqliteError(err)
	}
	if badForeignKey != 0 {
		return ErrCorrupt
	}
	_, err := s.writer.ExecContext(ctx, "INSERT INTO search_fts(search_fts,rank) VALUES('integrity-check',1)")
	return sqliteError(err)
}

func transaction(ctx context.Context, db *sql.DB, run func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return sqliteError(err)
	}
	defer tx.Rollback()
	if err := run(tx); err != nil {
		return sqliteError(err)
	}
	return sqliteError(tx.Commit())
}

type change struct {
	path, state, code string
	snapshot          *document.Snapshot
}

func (s *store) apply(ctx context.Context, entries []change, generation int64, resolve bool) error {
	if len(entries) == 0 {
		return nil
	}
	return transaction(ctx, s.writer, func(tx *sql.Tx) error {
		keys := map[string]struct{}{}
		for _, entry := range entries {
			if err := updateFile(ctx, tx, entry, generation, resolve, keys); err != nil {
				return err
			}
		}
		if resolve {
			return resolveKeys(ctx, tx, keys)
		}
		return nil
	})
}

func updateFile(ctx context.Context, tx *sql.Tx, entry change, generation int64, resolving bool, keys map[string]struct{}) error {
	key := fileKey(entry.path)
	if entry.snapshot != nil {
		result, err := tx.ExecContext(ctx, `UPDATE files SET seen_generation=?,mtime_ns=?
			WHERE path_key=? AND path=? AND revision=? AND state='ready'`,
			generation, entry.snapshot.Modified, key, entry.path, entry.snapshot.Revision)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil || affected != 0 {
			return err
		}
	}
	if resolving {
		keys[baseKey(entry.path)] = struct{}{}
		if err := previousKeys(ctx, tx, key, keys); err != nil {
			return err
		}
	}
	if entry.state == "delete" {
		_, err := tx.ExecContext(ctx, "DELETE FROM files WHERE path_key=?", key)
		return err
	}
	if entry.snapshot == nil {
		_, err := tx.ExecContext(ctx, `
			INSERT INTO files(path,path_key,norm_path,name_key,basename_key,kind,extension,title,status_key,
				bytes,mtime_ns,revision,state,seen_generation,error_code)
			VALUES(?,?,?,?,?,?,?,?,?,0,0,'',?,?,?)
			ON CONFLICT(path_key) DO UPDATE SET state=excluded.state,seen_generation=excluded.seen_generation,error_code=excluded.error_code`,
			entry.path, key, document.Key(entry.path), document.Key(path.Base(entry.path)), baseKey(entry.path),
			document.Kind(entry.path), extension(entry.path), path.Base(entry.path), "", entry.state, generation, entry.code)
		return err
	}
	return replaceDocument(ctx, tx, *entry.snapshot, generation, keys)
}

func replaceDocument(ctx context.Context, tx *sql.Tx, snapshot document.Snapshot, generation int64, keys map[string]struct{}) error {
	meta, err := json.Marshal(snapshot.Meta)
	if err != nil {
		return err
	}
	var id int64
	baseInvalid := 0
	if snapshot.BaseInvalid {
		baseInvalid = 1
	}
	fieldErrors := 0
	if snapshot.Kind == "md" && !snapshot.BaseInvalid {
		for _, value := range snapshot.BaseProperties {
			if value.Kind == document.PropertyError {
				fieldErrors++
			}
		}
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO files(path,path_key,norm_path,name_key,basename_key,kind,extension,title,status_key,
			bytes,mtime_ns,revision,meta_json,base_header_error,base_field_errors,state,seen_generation,error_code)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,'ready',?,NULL)
		ON CONFLICT(path_key) DO UPDATE SET path=excluded.path,norm_path=excluded.norm_path,name_key=excluded.name_key,
			basename_key=excluded.basename_key,kind=excluded.kind,extension=excluded.extension,title=excluded.title,
			status_key=excluded.status_key,bytes=excluded.bytes,mtime_ns=excluded.mtime_ns,revision=excluded.revision,
			meta_json=excluded.meta_json,base_header_error=excluded.base_header_error,
			base_field_errors=excluded.base_field_errors,state='ready',
			seen_generation=excluded.seen_generation,error_code=NULL
		RETURNING id`, snapshot.Path, fileKey(snapshot.Path), document.Key(snapshot.Path), document.Key(path.Base(snapshot.Path)),
		baseKey(snapshot.Path), snapshot.Kind, extension(snapshot.Path), snapshot.Title, document.Key(snapshot.Meta.Status),
		snapshot.Bytes, snapshot.Modified, snapshot.Revision, string(meta), baseInvalid, fieldErrors, generation).Scan(&id)
	if err != nil {
		return err
	}
	for _, query := range []string{
		"DELETE FROM chunks WHERE file_id=?",
		"DELETE FROM tags WHERE file_id=?",
		"DELETE FROM aliases WHERE file_id=?",
		"DELETE FROM headings WHERE file_id=?",
		"DELETE FROM links WHERE from_id=?",
		"DELETE FROM base_properties WHERE file_id=?",
	} {
		if _, err := tx.ExecContext(ctx, query, id); err != nil {
			return err
		}
	}
	if snapshot.Kind == "md" && !snapshot.BaseInvalid {
		for key, value := range snapshot.BaseProperties {
			stored := value.Text
			switch value.Kind {
			case document.PropertyList:
				encoded, err := json.Marshal(value.Items)
				if err != nil {
					return err
				}
				stored = string(encoded)
			case document.PropertyError:
				stored = value.Code
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO base_properties(file_id,key,kind,value) VALUES(?,?,?,?)",
				id, key, value.Kind, stored); err != nil {
				return err
			}
		}
	}
	for ordinal, chunk := range snapshot.Chunks {
		if _, err := tx.ExecContext(ctx, `INSERT INTO chunks(file_id,ordinal,title,heading,path,body,first_line,last_line,chunk_hash)
			VALUES(?,?,?,?,?,?,?,?,?)`, id, ordinal, snapshot.Title, chunk.Heading, snapshot.Path, chunk.Body, chunk.First, chunk.Last, chunk.Hash); err != nil {
			return err
		}
	}
	for _, alias := range snapshot.Meta.Aliases {
		key := document.Key(alias)
		keys[baseKey(key)] = struct{}{}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO aliases(file_id,alias_key) VALUES(?,?)", id, key); err != nil {
			return err
		}
	}
	for _, tag := range snapshot.Meta.Tags {
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO tags(file_id,tag_key) VALUES(?,?)", id, strings.TrimPrefix(document.Key(tag), "#")); err != nil {
			return err
		}
	}
	for _, heading := range snapshot.Headings {
		if _, err := tx.ExecContext(ctx, "INSERT INTO headings(file_id,line,level,title,anchor_key) VALUES(?,?,?,?,?)",
			id, heading.Line, heading.Level, heading.Title, document.Anchor(heading.Title)); err != nil {
			return err
		}
	}
	for _, link := range snapshot.Links {
		ref := targetFor(snapshot.Path, link.Raw, link.Wiki)
		keys[ref.key] = struct{}{}
		if _, err := tx.ExecContext(ctx, `INSERT INTO links(from_id,raw_target,target_key,anchor,label,wiki,relation,line,state)
			VALUES(?,?,?,?,?,?,?,?,'missing')`, id, link.Raw, ref.key, ref.anchor, link.Label, link.Wiki, link.Relation, link.Line); err != nil {
			return err
		}
	}
	return nil
}

func previousKeys(ctx context.Context, tx *sql.Tx, key string, keys map[string]struct{}) error {
	rows, err := tx.QueryContext(ctx, `SELECT a.alias_key FROM aliases a JOIN files f ON f.id=a.file_id WHERE f.path_key=?`, key)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var alias string
		if err := rows.Scan(&alias); err != nil {
			return err
		}
		keys[baseKey(alias)] = struct{}{}
	}
	return rows.Err()
}

func (s *store) finalizeScan(ctx context.Context, generation int64, incomplete []string) error {
	return transaction(ctx, s.writer, func(tx *sql.Tx) error {
		for _, relative := range incomplete {
			if err := markSubtree(ctx, tx, relative, generation); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM files WHERE seen_generation<>?", generation); err != nil {
			return err
		}
		return resolveEdges(ctx, tx, "", nil)
	})
}

func (s *store) unseen(ctx context.Context, generation int64) ([]string, error) {
	rows, err := s.reader.QueryContext(ctx, "SELECT path FROM files WHERE seen_generation<>? ORDER BY path", generation)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	var paths []string
	for rows.Next() {
		var relative string
		if err := rows.Scan(&relative); err != nil {
			return nil, err
		}
		paths = append(paths, relative)
	}
	return paths, rows.Err()
}

func markSubtree(ctx context.Context, tx *sql.Tx, relative string, generation int64) error {
	key := fileKey(relative)
	query := "UPDATE files SET state='stale',error_code='UNREADABLE',seen_generation=?"
	args := []any{generation}
	if relative != "." {
		query += " WHERE path_key=? OR (path_key>=? AND path_key<?)"
		args = append(args, key, key+"/", key+"0")
	}
	_, err := tx.ExecContext(ctx, query, args...)
	return err
}

func fileKey(value string) string   { return strings.ToLower(value) }
func extension(value string) string { return strings.TrimPrefix(strings.ToLower(path.Ext(value)), ".") }

func baseKey(value string) string {
	base := path.Base(value)
	if ext := path.Ext(base); document.Kind(base) != "" {
		base = strings.TrimSuffix(base, ext)
	}
	return document.Key(base)
}

func markers(count int) string {
	return strings.Repeat("?,", count-1) + "?"
}
