package assistant

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"atlas/internal/search"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

var (
	ErrHistoryUnavailable = errors.New("assistant history unavailable")
	ErrHistorySchema      = errors.New("unsupported assistant history schema")
	ErrHistoryCorrupt     = errors.New("assistant history corrupted")
	ErrHistoryIdentity    = errors.New("assistant history belongs to another profile")
	ErrHistoryBusy        = errors.New("assistant history is already open")
	ErrHistoryConflict    = errors.New("assistant chat version conflict")
	ErrHistoryCursor      = errors.New("assistant history cursor invalid")
	ErrChatNotFound       = errors.New("assistant chat not found")
	ErrExchangeNotFound   = errors.New("assistant exchange not found")
	ErrChatBusy           = errors.New("assistant chat has an active operation")
	ErrHistoryQuery       = errors.New("assistant history query invalid")
	ErrHistoryLimit       = errors.New("assistant history limit exceeded")
)

const (
	historySchemaVersion = 1
	historyDefaultTitle  = "Новый чат"
	historyMaxTitle      = 200
	historyMaxQuestion   = 8192
)

const historySchema = `
CREATE TABLE meta (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE chats (
  id TEXT PRIMARY KEY,
  version INTEGER NOT NULL DEFAULT 1 CHECK(version >= 1),
  title TEXT NOT NULL,
  pinned INTEGER NOT NULL DEFAULT 0 CHECK(pinned IN (0,1)),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  last_ordinal INTEGER NOT NULL DEFAULT 0 CHECK(last_ordinal >= 0)
);
CREATE INDEX chats_order ON chats(pinned DESC, updated_at DESC, id ASC);
CREATE TABLE exchanges (
  chat_id TEXT NOT NULL REFERENCES chats(id) ON DELETE CASCADE,
  request_id TEXT NOT NULL UNIQUE,
  ordinal INTEGER NOT NULL CHECK(ordinal >= 1),
  question TEXT NOT NULL,
  answer TEXT NOT NULL DEFAULT '',
  mode TEXT NOT NULL,
  model TEXT NOT NULL,
  provider TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  stream_seq INTEGER NOT NULL DEFAULT 0 CHECK(stream_seq >= 0),
  status TEXT NOT NULL CHECK(status IN ('running','complete','partial','cancelled','failed','interrupted')),
  finish_reason TEXT NOT NULL DEFAULT '',
  error_code TEXT NOT NULL DEFAULT '',
  retry_after TEXT NOT NULL DEFAULT '',
  cited_json TEXT NOT NULL DEFAULT '[]',
  unknown_json TEXT NOT NULL DEFAULT '[]',
  plan_total INTEGER NOT NULL DEFAULT 0,
  plan_partial INTEGER NOT NULL DEFAULT 0,
  from_commit TEXT NOT NULL DEFAULT '',
  to_commit TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(chat_id, ordinal)
);
CREATE INDEX exchanges_request ON exchanges(request_id);
CREATE INDEX exchanges_chat_ord ON exchanges(chat_id, ordinal DESC);
CREATE TABLE exchange_sources (
  request_id TEXT NOT NULL REFERENCES exchanges(request_id) ON DELETE CASCADE,
  source_id TEXT NOT NULL,
  ordinal INTEGER NOT NULL,
  path TEXT NOT NULL,
  heading TEXT NOT NULL DEFAULT '',
  text TEXT NOT NULL,
  revision TEXT NOT NULL,
  first_line INTEGER NOT NULL,
  last_line INTEGER NOT NULL,
  column_no INTEGER NOT NULL,
  end_column INTEGER NOT NULL,
  edit_seq INTEGER NOT NULL DEFAULT 0,
  draft INTEGER NOT NULL DEFAULT 0 CHECK(draft IN (0,1)),
  PRIMARY KEY(request_id, source_id)
);
CREATE INDEX exchange_sources_ord ON exchange_sources(request_id, ordinal);
CREATE TABLE exchange_context (
  request_id TEXT NOT NULL REFERENCES exchanges(request_id) ON DELETE CASCADE,
  context_request_id TEXT NOT NULL,
  ordinal INTEGER NOT NULL,
  PRIMARY KEY(request_id, context_request_id)
);
CREATE VIRTUAL TABLE history_fts USING fts5(
  chat_id UNINDEXED,
  request_id UNINDEXED,
  kind UNINDEXED,
  text,
  tokenize='unicode61 remove_diacritics 0',
  prefix='2 3 4'
);
CREATE TABLE feedback (
  request_id TEXT NOT NULL REFERENCES exchanges(request_id) ON DELETE CASCADE,
  source_id TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL CHECK(kind IN ('answer','source')),
  active INTEGER NOT NULL CHECK(active IN (0,1)),
  updated_at INTEGER NOT NULL,
  PRIMARY KEY(request_id, source_id, kind)
);
CREATE TABLE edit_operations (
  id TEXT PRIMARY KEY,
  request_id TEXT NOT NULL REFERENCES exchanges(request_id) ON DELETE CASCADE,
  status TEXT NOT NULL CHECK(status IN ('preparing','active','uncertain','undone','partial','empty')),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  undone_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX edit_operations_request ON edit_operations(request_id);
CREATE TABLE edit_files (
  operation_id TEXT NOT NULL REFERENCES edit_operations(id) ON DELETE CASCADE,
  path TEXT NOT NULL,
  path_key TEXT NOT NULL,
  before_identity TEXT NOT NULL,
  identity TEXT NOT NULL,
  before_revision TEXT NOT NULL,
  expected_revision TEXT NOT NULL,
  actual_revision TEXT NOT NULL DEFAULT '',
  before_text TEXT NOT NULL,
  after_text TEXT NOT NULL,
  source_bytes BLOB NOT NULL,
  save_operation_id TEXT NOT NULL,
  status TEXT NOT NULL CHECK(status IN ('prepared','applied','uncertain')),
  result_error TEXT NOT NULL DEFAULT '',
  undo_status TEXT NOT NULL DEFAULT '' CHECK(undo_status IN ('','skipped','undone','uncertain')),
  undo_error TEXT NOT NULL DEFAULT '',
  PRIMARY KEY(operation_id, path_key)
);
CREATE TABLE edit_results (
  operation_id TEXT NOT NULL REFERENCES edit_operations(id) ON DELETE CASCADE,
  path TEXT NOT NULL,
  file_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  revision TEXT NOT NULL DEFAULT '',
  code TEXT NOT NULL DEFAULT '',
  message TEXT NOT NULL DEFAULT '',
  ordinal INTEGER NOT NULL,
  PRIMARY KEY(operation_id, path)
);
PRAGMA user_version=1;
`

// Chat is a persisted assistant chat owned by one vault profile.
type Chat struct {
	ID          string `json:"id"`
	Version     int64  `json:"version"`
	Title       string `json:"title"`
	Pinned      bool   `json:"pinned"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
	LastOrdinal int    `json:"lastOrdinal"`
}

type ChatPage struct {
	Chats      []Chat `json:"chats"`
	NextCursor string `json:"nextCursor"`
}

type ChatSearchHit struct {
	ChatID    string `json:"chatId"`
	ChatTitle string `json:"chatTitle"`
	RequestID string `json:"requestId"`
	Ordinal   int    `json:"ordinal"`
	Kind      string `json:"kind"`
	Snippet   string `json:"snippet"`
}

type ChatSearchPage struct {
	Hits       []ChatSearchHit `json:"hits"`
	NextCursor string          `json:"nextCursor"`
}

type HistoryStatus struct {
	Available      bool   `json:"available"`
	NoticeRequired bool   `json:"noticeRequired"`
	Chats          int    `json:"chats"`
	Reason         string `json:"reason,omitempty"`
}

type FeedbackRecord struct {
	RequestID string `json:"requestId"`
	SourceID  string `json:"sourceId"`
	Kind      string `json:"kind"`
	Active    bool   `json:"active"`
}

type StoredFeedback struct {
	Answer  bool     `json:"answer"`
	Sources []string `json:"sources"`
}

type ExchangeStart struct {
	ChatID     string
	RequestID  string
	Question   string
	Mode       string
	Model      string
	Provider   string
	Sources    []Source
	Total      int
	Partial    bool
	ContextIDs []string
	FromCommit string
	ToCommit   string
}

type ExchangeStartResult struct {
	Ordinal int    `json:"ordinal"`
	Title   string `json:"title"`
}

type ExchangeFinish struct {
	RequestID    string
	Seq          uint64
	Text         string
	Status       string
	FinishReason string
	Code         string
	RetryAfter   string
	CitedIDs     []string
	UnknownIDs   []string
}

// HistoryExchange is the public, non-executable view of a stored exchange.
// It deliberately has no active plan ID, consent, or executable draft edits.
type HistoryExchange struct {
	Question          string          `json:"question"`
	Plan              Plan            `json:"plan"`
	Answer            Answer          `json:"answer"`
	ChatID            string          `json:"chatId"`
	Ordinal           int             `json:"ordinal"`
	CreatedAt         int64           `json:"createdAt,omitempty"`
	UpdatedAt         int64           `json:"updatedAt,omitempty"`
	ContextRequestIDs []string        `json:"contextRequestIds"`
	Feedback          StoredFeedback  `json:"feedback"`
	Operations        []EditOperation `json:"operations,omitempty"`
	FromCommit        string          `json:"-"`
	ToCommit          string          `json:"-"`
}

type ExchangePage struct {
	Exchanges  []HistoryExchange `json:"exchanges"`
	NextCursor string            `json:"nextCursor"`
}

type historyIdentity struct {
	vaultID      string
	rootIdentity string
}

type historyHooks struct {
	beforeMigrationCommit func() error
	openOwnerBusy         bool
	skipOwner             bool
	disableOwnerLock      bool
}

type historyOption func(*historyConfig)

type historyConfig struct {
	hooks *historyHooks
}

func withHistoryHooks(h *historyHooks) historyOption {
	return func(c *historyConfig) { c.hooks = h }
}

var openHistoryRegistry = struct {
	sync.Mutex
	paths map[string]bool
}{paths: map[string]bool{}}

type historyStore struct {
	db          *sql.DB
	path        string
	identity    historyIdentity
	clock       func() time.Time
	owner       string
	hooks       *historyHooks
	failHook    func(op string) error
	registryKey string
}

func historyRegistryKey(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		absolute = filepath.Clean(path)
	}
	return strings.ToLower(absolute)
}

func historyNow(clock func() time.Time) int64 {
	if clock == nil {
		clock = time.Now
	}
	return clock().UnixMilli()
}

func historyPath(dir string) string { return filepath.Join(dir, "assistant.sqlite") }

func historyDSN(filename string) string {
	absolute := filepath.ToSlash(filename)
	if !strings.HasPrefix(absolute, "/") {
		absolute = "/" + absolute
	}
	address := url.URL{Scheme: "file", Path: absolute}
	params := url.Values{"_pragma": {"busy_timeout(3000)", "foreign_keys(1)"}}
	address.RawQuery = params.Encode()
	return address.String()
}

func historySQLiteError(err error) error {
	if err == nil {
		return nil
	}
	var driver interface{ Code() int }
	if errors.As(err, &driver) {
		switch driver.Code() & 255 {
		case 11, 26:
			return fmt.Errorf("%w: %w", ErrHistoryCorrupt, err)
		case 5, 6:
			return fmt.Errorf("%w: storage busy", ErrHistoryBusy)
		}
	}
	return err
}

func openHistory(path string, identity historyIdentity, clock func() time.Time, options ...historyOption) (*historyStore, error) {
	cfg := historyConfig{}
	for _, option := range options {
		option(&cfg)
	}
	if identity.vaultID == "" || identity.rootIdentity == "" {
		return nil, ErrHistoryIdentity
	}
	registryKey := historyRegistryKey(path)
	openHistoryRegistry.Lock()
	if openHistoryRegistry.paths[registryKey] {
		openHistoryRegistry.Unlock()
		return nil, ErrHistoryBusy
	}
	openHistoryRegistry.paths[registryKey] = true
	openHistoryRegistry.Unlock()
	registered := true
	defer func() {
		if registered {
			openHistoryRegistry.Lock()
			delete(openHistoryRegistry.paths, registryKey)
			openHistoryRegistry.Unlock()
		}
	}()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	dsn := historyDSN(path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, historySQLiteError(err)
	}
	db.SetMaxOpenConns(1)
	open := false
	defer func() {
		if !open {
			_ = db.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Connection-level invariants are also enforced by the DSN for every future
	// connection; checking them here catches a driver regression early.
	var foreign, timeout int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreign); err != nil {
		return nil, historySQLiteError(err)
	}
	if err := db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&timeout); err != nil {
		return nil, historySQLiteError(err)
	}
	if foreign != 1 || timeout != 3000 {
		return nil, fmt.Errorf("%w: connection pragmas", ErrHistoryUnavailable)
	}
	create := false
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return nil, historySQLiteError(err)
	}
	switch version {
	case 0:
		var objects int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master").Scan(&objects); err != nil {
			return nil, historySQLiteError(err)
		}
		if objects != 0 {
			return nil, ErrHistoryCorrupt
		}
		create = true
	case historySchemaVersion:
	default:
		return nil, ErrHistorySchema
	}
	if create {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, historySQLiteError(err)
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, historySchema); err != nil {
			return nil, historySQLiteError(err)
		}
		for key, value := range map[string]string{
			"vault_id": identity.vaultID, "root_identity": identity.rootIdentity, "notice_ack": "0",
		} {
			if _, err := tx.ExecContext(ctx, "INSERT INTO meta(key,value) VALUES(?,?)", key, value); err != nil {
				return nil, historySQLiteError(err)
			}
		}
		if cfg.hooks != nil && cfg.hooks.beforeMigrationCommit != nil {
			if err := cfg.hooks.beforeMigrationCommit(); err != nil {
				return nil, err
			}
		}
		if err := tx.Commit(); err != nil {
			return nil, historySQLiteError(err)
		}
	} else {
		var vaultID, rootID string
		err := db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key='vault_id'").Scan(&vaultID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrHistoryCorrupt
			}
			return nil, historySQLiteError(err)
		}
		err = db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key='root_identity'").Scan(&rootID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrHistoryCorrupt
			}
			return nil, historySQLiteError(err)
		}
		if vaultID != identity.vaultID || rootID != identity.rootIdentity {
			return nil, ErrHistoryIdentity
		}
	}
	if err := historyIntegrity(ctx, db); err != nil {
		return nil, err
	}
	h := &historyStore{db: db, path: path, identity: identity, clock: clock, owner: uuid.NewString(), hooks: cfg.hooks, registryKey: registryKey}
	if err := h.acquireOwner(ctx); err != nil {
		return nil, err
	}
	if err := h.interruptOrphans(ctx); err != nil {
		return nil, err
	}
	// Owner metadata is only meaningful while this handle is open.
	open = true
	registered = false
	return h, nil
}

func historyIntegrity(ctx context.Context, db *sql.DB) error {
	var checked string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&checked); err != nil {
		return historySQLiteError(err)
	}
	if checked != "ok" {
		return ErrHistoryCorrupt
	}
	var bad int
	if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)").Scan(&bad); err != nil {
		return historySQLiteError(err)
	}
	if bad != 0 {
		return ErrHistoryCorrupt
	}
	if _, err := db.ExecContext(ctx, "INSERT INTO history_fts(history_fts,rank) VALUES('integrity-check',1)"); err != nil {
		return ErrHistoryCorrupt
	}
	return nil
}

func (h *historyStore) acquireOwner(ctx context.Context) error {
	if h.hooks != nil && h.hooks.skipOwner {
		return nil
	}
	if h.hooks != nil && h.hooks.openOwnerBusy {
		return ErrHistoryBusy
	}
	if h.hooks != nil && h.hooks.disableOwnerLock {
		return nil
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		return historySQLiteError(err)
	}
	defer tx.Rollback()
	var token string
	var pid int64
	var ok bool
	if err := tx.QueryRowContext(ctx, "SELECT value FROM meta WHERE key='owner_token'").Scan(&token); err == nil {
		ok = true
	} else if !errors.Is(err, sql.ErrNoRows) {
		return historySQLiteError(err)
	}
	if ok && token != "" {
		_ = tx.QueryRowContext(ctx, "SELECT CAST(value AS INTEGER) FROM meta WHERE key='owner_pid'").Scan(&pid)
		if pid > 0 && int(pid) != os.Getpid() && historyProcessAlive(int(pid)) {
			return ErrHistoryBusy
		}
		// The previous owner process is gone (or was a stale handle in this
		// process). Its unfinished streams are reconciled below.
	}
	for key, value := range map[string]string{"owner_token": h.owner, "owner_pid": fmt.Sprint(os.Getpid())} {
		if _, err := tx.ExecContext(ctx, "INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value); err != nil {
			return historySQLiteError(err)
		}
	}
	return tx.Commit()
}

func (h *historyStore) interruptOrphans(ctx context.Context) error {
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT request_id, chat_id, answer FROM exchanges WHERE status='running'")
		if err != nil {
			return err
		}
		type orphan struct{ requestID, chatID, answer string }
		var orphans []orphan
		for rows.Next() {
			var item orphan
			if err := rows.Scan(&item.requestID, &item.chatID, &item.answer); err != nil {
				rows.Close()
				return err
			}
			orphans = append(orphans, item)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		now := historyNow(h.clock)
		for _, item := range orphans {
			if _, err := tx.ExecContext(ctx, "UPDATE exchanges SET status='interrupted', updated_at=? WHERE request_id=? AND status='running'", now, item.requestID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM history_fts WHERE chat_id=? AND request_id=? AND kind='answer'", item.chatID, item.requestID); err != nil {
				return err
			}
			if item.answer != "" {
				if _, err := tx.ExecContext(ctx, "INSERT INTO history_fts(chat_id,request_id,kind,text) VALUES(?,?,?,?)", item.chatID, item.requestID, "answer", item.answer); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (h *historyStore) Close() error {
	if h == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if h.hooks == nil || !h.hooks.skipOwner {
		_, _ = h.db.ExecContext(ctx, "DELETE FROM meta WHERE key IN ('owner_token','owner_pid') AND value IN (?, ?)", h.owner, fmt.Sprint(os.Getpid()))
	}
	err := h.db.Close()
	if h.registryKey != "" {
		openHistoryRegistry.Lock()
		delete(openHistoryRegistry.paths, h.registryKey)
		openHistoryRegistry.Unlock()
		h.registryKey = ""
	}
	return err
}

func historyTransaction(ctx context.Context, db *sql.DB, run func(*sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return historySQLiteError(err)
	}
	defer tx.Rollback()
	if err := run(tx); err != nil {
		return historySQLiteError(err)
	}
	return historySQLiteError(tx.Commit())
}

func historyFail(h *historyStore, op string) error {
	if h != nil && h.failHook != nil {
		return h.failHook(op)
	}
	return nil
}

func (h *historyStore) meta(ctx context.Context, key string) (string, error) {
	var value string
	err := h.db.QueryRowContext(ctx, "SELECT value FROM meta WHERE key=?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return value, historySQLiteError(err)
}

func (h *historyStore) noticeRequired(ctx context.Context) (bool, error) {
	value, err := h.meta(ctx, "notice_ack")
	return value != "1", err
}

func (h *historyStore) acknowledgeNotice(ctx context.Context) error {
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO meta(key,value) VALUES('notice_ack','1') ON CONFLICT(key) DO UPDATE SET value='1'")
		return err
	})
}

func (h *historyStore) chatCount(ctx context.Context) (int, error) {
	var count int
	err := h.db.QueryRowContext(ctx, "SELECT count(*) FROM chats").Scan(&count)
	return count, historySQLiteError(err)
}

func deriveChatTitle(question string) string {
	title := strings.Join(strings.Fields(strings.TrimSpace(question)), " ")
	if title == "" {
		return historyDefaultTitle
	}
	runes := []rune(title)
	if len(runes) > 60 {
		title = string(runes[:60])
	}
	return title
}

func validChatTitle(title string) bool {
	return strings.TrimSpace(title) != "" && len(title) <= historyMaxTitle && !strings.ContainsAny(title, "\x00\r\n")
}

func (h *historyStore) CreateChat(ctx context.Context, title string) (Chat, error) {
	if err := historyFail(h, "create_chat"); err != nil {
		return Chat{}, err
	}
	if strings.TrimSpace(title) == "" {
		title = historyDefaultTitle
	}
	if !validChatTitle(title) {
		return Chat{}, ErrHistoryQuery
	}
	now := historyNow(h.clock)
	chat := Chat{ID: uuid.NewString(), Version: 1, Title: title, CreatedAt: now, UpdatedAt: now}
	err := historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO chats(id,version,title,pinned,created_at,updated_at,last_ordinal) VALUES(?,?,?,0,?,?,0)",
			chat.ID, chat.Version, chat.Title, chat.CreatedAt, chat.UpdatedAt); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO history_fts(chat_id,request_id,kind,text) VALUES(?,?,?,?)", chat.ID, "", "title", chat.Title)
		return err
	})
	return chat, err
}

type chatCursor struct {
	Pinned  int    `json:"p"`
	Updated int64  `json:"u"`
	ID      string `json:"i"`
}

func encodeHistoryCursor(value any) string {
	data, _ := json.Marshal(value)
	return base64.RawURLEncoding.EncodeToString(data)
}

func decodeHistoryCursor(raw string, value any) error {
	if raw == "" {
		return nil
	}
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || json.Unmarshal(data, value) != nil {
		return ErrHistoryCursor
	}
	return nil
}

func clampPage(limit int) int {
	if limit <= 0 {
		return 30
	}
	if limit > 100 {
		return 100
	}
	return limit
}

func (h *historyStore) ListChats(ctx context.Context, cursor string, limit int) (ChatPage, error) {
	var after chatCursor
	if err := decodeHistoryCursor(cursor, &after); err != nil {
		return ChatPage{}, err
	}
	if cursor != "" && after.ID == "" {
		return ChatPage{}, ErrHistoryCursor
	}
	limit = clampPage(limit)
	query := `SELECT id,version,title,pinned,created_at,updated_at,last_ordinal FROM chats`
	var args []any
	if cursor != "" {
		query += ` WHERE pinned < ? OR (pinned = ? AND updated_at < ?) OR (pinned = ? AND updated_at = ? AND id > ?)`
		args = append(args, after.Pinned, after.Pinned, after.Updated, after.Pinned, after.Updated, after.ID)
	}
	query += ` ORDER BY pinned DESC, updated_at DESC, id ASC LIMIT ?`
	args = append(args, limit+1)
	rows, err := h.db.QueryContext(ctx, query, args...)
	if err != nil {
		return ChatPage{}, historySQLiteError(err)
	}
	defer rows.Close()
	page := ChatPage{Chats: []Chat{}}
	for rows.Next() {
		var chat Chat
		var pinned int
		if err := rows.Scan(&chat.ID, &chat.Version, &chat.Title, &pinned, &chat.CreatedAt, &chat.UpdatedAt, &chat.LastOrdinal); err != nil {
			return ChatPage{}, historySQLiteError(err)
		}
		chat.Pinned = pinned != 0
		page.Chats = append(page.Chats, chat)
	}
	if err := rows.Err(); err != nil {
		return ChatPage{}, historySQLiteError(err)
	}
	if len(page.Chats) > limit {
		page.Chats = page.Chats[:limit]
		last := page.Chats[len(page.Chats)-1]
		pinned := 0
		if last.Pinned {
			pinned = 1
		}
		page.NextCursor = encodeHistoryCursor(chatCursor{Pinned: pinned, Updated: last.UpdatedAt, ID: last.ID})
	}
	return page, nil
}

func (h *historyStore) GetChat(ctx context.Context, id string) (Chat, error) {
	if !validUUID(id) {
		return Chat{}, ErrChatNotFound
	}
	var chat Chat
	var pinned int
	err := h.db.QueryRowContext(ctx, "SELECT id,version,title,pinned,created_at,updated_at,last_ordinal FROM chats WHERE id=?", id).
		Scan(&chat.ID, &chat.Version, &chat.Title, &pinned, &chat.CreatedAt, &chat.UpdatedAt, &chat.LastOrdinal)
	if errors.Is(err, sql.ErrNoRows) {
		return Chat{}, ErrChatNotFound
	}
	if err != nil {
		return Chat{}, historySQLiteError(err)
	}
	chat.Pinned = pinned != 0
	return chat, nil
}

func validUUID(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed != uuid.Nil && parsed.String() == id
}

func (h *historyStore) RenameChat(ctx context.Context, id, title string, version int64) (Chat, error) {
	title = strings.TrimSpace(title)
	if !validUUID(id) {
		return Chat{}, ErrChatNotFound
	}
	if !validChatTitle(title) {
		return Chat{}, ErrHistoryQuery
	}
	now := historyNow(h.clock)
	err := historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE chats SET title=?,version=version+1,updated_at=?
			WHERE id=? AND (version=? OR ?=0)`, title, now, id, version, version)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			var exists int
			err = tx.QueryRowContext(ctx, "SELECT count(*) FROM chats WHERE id=?", id).Scan(&exists)
			if err == nil && exists != 0 {
				return ErrHistoryConflict
			}
			return ErrChatNotFound
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM history_fts WHERE chat_id=? AND kind='title'", id); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO history_fts(chat_id,request_id,kind,text) VALUES(?,?,?,?)", id, "", "title", title)
		return err
	})
	if err != nil {
		return Chat{}, err
	}
	return h.GetChat(ctx, id)
}

func (h *historyStore) SetChatPinned(ctx context.Context, id string, pinned bool, version int64) (Chat, error) {
	if !validUUID(id) {
		return Chat{}, ErrChatNotFound
	}
	now := historyNow(h.clock)
	value := 0
	if pinned {
		value = 1
	}
	err := historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE chats SET pinned=?,version=version+1,updated_at=?
			WHERE id=? AND (version=? OR ?=0)`, value, now, id, version, version)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			var exists int
			err = tx.QueryRowContext(ctx, "SELECT count(*) FROM chats WHERE id=?", id).Scan(&exists)
			if err == nil && exists != 0 {
				return ErrHistoryConflict
			}
			return ErrChatNotFound
		}
		return nil
	})
	if err != nil {
		return Chat{}, err
	}
	return h.GetChat(ctx, id)
}

func (h *historyStore) DeleteChat(ctx context.Context, id string) error {
	if !validUUID(id) {
		return ErrChatNotFound
	}
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, "DELETE FROM chats WHERE id=?", id)
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return ErrChatNotFound
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM history_fts WHERE chat_id=?", id)
		return err
	})
}

func (h *historyStore) touchChat(ctx context.Context, tx *sql.Tx, chatID string, now int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE chats SET updated_at=? WHERE id=?", now, chatID)
	return err
}

func (h *historyStore) StartExchange(ctx context.Context, input ExchangeStart) (ExchangeStartResult, error) {
	if err := historyFail(h, "start_exchange"); err != nil {
		return ExchangeStartResult{}, err
	}
	if !validUUID(input.ChatID) || !validUUID(input.RequestID) || len(input.Question) > maxQuestion || strings.TrimSpace(input.Question) == "" {
		return ExchangeStartResult{}, ErrHistoryQuery
	}
	if len(input.Sources) > 100 || len(input.ContextIDs) > 64 {
		return ExchangeStartResult{}, ErrHistoryLimit
	}
	now := historyNow(h.clock)
	var out ExchangeStartResult
	err := historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		var title string
		var last int
		err := tx.QueryRowContext(ctx, "SELECT title,last_ordinal FROM chats WHERE id=?", input.ChatID).Scan(&title, &last)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrChatNotFound
		}
		if err != nil {
			return err
		}
		ordinal := last + 1
		titleChanged := false
		if last == 0 && (title == historyDefaultTitle || strings.TrimSpace(title) == "") {
			title = deriveChatTitle(input.Question)
			titleChanged = true
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO exchanges(chat_id,request_id,ordinal,question,answer,mode,model,provider,
			created_at,updated_at,stream_seq,status,finish_reason,error_code,retry_after,cited_json,unknown_json,plan_total,plan_partial,from_commit,to_commit)
			VALUES(?,?,?,?,'',?,?,?,?,?,0,'running','','','','[]','[]',?,?,?,?)`,
			input.ChatID, input.RequestID, ordinal, input.Question, input.Mode, input.Model, input.Provider,
			now, now, input.Total, boolInt(input.Partial), input.FromCommit, input.ToCommit); err != nil {
			return err
		}
		if titleChanged {
			if _, err := tx.ExecContext(ctx, "UPDATE chats SET title=?,last_ordinal=?,updated_at=? WHERE id=?", title, ordinal, now, input.ChatID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM history_fts WHERE chat_id=? AND kind='title'", input.ChatID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO history_fts(chat_id,request_id,kind,text) VALUES(?,?,?,?)", input.ChatID, "", "title", title); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, "UPDATE chats SET last_ordinal=?,updated_at=? WHERE id=?", ordinal, now, input.ChatID); err != nil {
				return err
			}
		}
		for index, source := range input.Sources {
			if source.ID == "" {
				source.ID = fmt.Sprintf("S%d", index+1)
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO exchange_sources(request_id,source_id,ordinal,path,heading,text,revision,
				first_line,last_line,column_no,end_column,edit_seq,draft) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				input.RequestID, source.ID, index, source.Path, source.Heading, source.Text, source.Revision,
				source.FirstLine, source.LastLine, source.Column, source.EndColumn, source.EditSeq, boolInt(source.Draft)); err != nil {
				return err
			}
		}
		for index, contextID := range input.ContextIDs {
			if !validUUID(contextID) {
				return ErrHistoryQuery
			}
			var sameChat int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM exchanges WHERE request_id=? AND chat_id=? AND status='complete'",
				contextID, input.ChatID).Scan(&sameChat); err != nil {
				return err
			}
			if sameChat == 0 {
				return ErrHistoryQuery
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO exchange_context(request_id,context_request_id,ordinal) VALUES(?,?,?)",
				input.RequestID, contextID, index); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO history_fts(chat_id,request_id,kind,text) VALUES(?,?,?,?)",
			input.ChatID, input.RequestID, "question", input.Question); err != nil {
			return err
		}
		out = ExchangeStartResult{Ordinal: ordinal, Title: title}
		return nil
	})
	return out, err
}

func boolInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func (h *historyStore) UpdateExchangeProgress(ctx context.Context, requestID string, seq uint64, text string) error {
	if !validUUID(requestID) || seq == 0 {
		return ErrHistoryQuery
	}
	if len(text) > maxAnswer {
		return ErrHistoryLimit
	}
	if err := historyFail(h, "progress"); err != nil {
		return err
	}
	now := historyNow(h.clock)
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE exchanges SET answer=?,stream_seq=?,updated_at=?
			WHERE request_id=? AND status='running' AND stream_seq<=?`, text, int64(seq), now, requestID, int64(seq))
		if err != nil {
			return err
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			var exists int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM exchanges WHERE request_id=?", requestID).Scan(&exists); err != nil {
				return err
			}
			if exists == 0 {
				return ErrExchangeNotFound
			}
			var status string
			var stored int64
			if err := tx.QueryRowContext(ctx, "SELECT status,stream_seq FROM exchanges WHERE request_id=?", requestID).Scan(&status, &stored); err != nil {
				return err
			}
			if status != "running" {
				return nil
			}
		}
		return nil
	})
}

func (h *historyStore) FinishExchange(ctx context.Context, input ExchangeFinish) error {
	if !validUUID(input.RequestID) {
		return ErrHistoryQuery
	}
	if len(input.Text) > maxAnswer {
		return ErrHistoryLimit
	}
	if err := historyFail(h, "finish"); err != nil {
		return err
	}
	cited, err := json.Marshal(nonNilStrings(input.CitedIDs))
	if err != nil {
		return err
	}
	unknown, err := json.Marshal(nonNilStrings(input.UnknownIDs))
	if err != nil {
		return err
	}
	now := historyNow(h.clock)
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		var chatID, status, storedText string
		var storedSeq int64
		err := tx.QueryRowContext(ctx, "SELECT chat_id,status,answer,stream_seq FROM exchanges WHERE request_id=?", input.RequestID).
			Scan(&chatID, &status, &storedText, &storedSeq)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrExchangeNotFound
		}
		if err != nil {
			return err
		}
		// Completion is written exactly once. A repeated final call is a no-op.
		if status != "running" {
			return nil
		}
		if int64(input.Seq) < storedSeq {
			input.Seq = uint64(storedSeq)
			if input.Text == "" {
				input.Text = storedText
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE exchanges SET answer=?,stream_seq=?,status=?,finish_reason=?,error_code=?,retry_after=?,
			cited_json=?,unknown_json=?,updated_at=? WHERE request_id=? AND status='running'`,
			input.Text, int64(input.Seq), input.Status, input.FinishReason, input.Code, input.RetryAfter,
			string(cited), string(unknown), now, input.RequestID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM history_fts WHERE chat_id=? AND request_id=? AND kind='answer'", chatID, input.RequestID); err != nil {
			return err
		}
		if input.Text != "" {
			if _, err := tx.ExecContext(ctx, "INSERT INTO history_fts(chat_id,request_id,kind,text) VALUES(?,?,?,?)", chatID, input.RequestID, "answer", input.Text); err != nil {
				return err
			}
		}
		return h.touchChat(ctx, tx, chatID, now)
	})
}

func nonNilStrings(value []string) []string {
	if value == nil {
		return []string{}
	}
	return value
}

func historyInt(value any) int64 {
	switch typed := value.(type) {
	case int64:
		return typed
	case int:
		return int64(typed)
	case float64:
		return int64(typed)
	case string:
		var parsed int64
		_, _ = fmt.Sscan(typed, &parsed)
		return parsed
	}
	return 0
}

func (h *historyStore) GetExchange(ctx context.Context, requestID string) (HistoryExchange, error) {
	if !validUUID(requestID) {
		return HistoryExchange{}, ErrExchangeNotFound
	}
	var item HistoryExchange
	var partial int
	var seq, planTotal int64
	var status, mode, model, provider, question, answer, finishReason, code, retryAfter, citedJSON, unknownJSON string
	var chatID, fromCommit, toCommit string
	var ordinal int
	var createdAt, updatedAt int64
	err := h.db.QueryRowContext(ctx, `SELECT chat_id,request_id,ordinal,question,answer,mode,model,provider,created_at,updated_at,
		stream_seq,status,finish_reason,error_code,retry_after,cited_json,unknown_json,plan_total,plan_partial,from_commit,to_commit
		FROM exchanges WHERE request_id=?`, requestID).Scan(&chatID, &requestID, &ordinal, &question, &answer, &mode, &model, &provider,
		&createdAt, &updatedAt, &seq, &status, &finishReason, &code, &retryAfter, &citedJSON, &unknownJSON, &planTotal, &partial, &fromCommit, &toCommit)
	if errors.Is(err, sql.ErrNoRows) {
		return HistoryExchange{}, ErrExchangeNotFound
	}
	if err != nil {
		return HistoryExchange{}, historySQLiteError(err)
	}
	item.CreatedAt, item.UpdatedAt = createdAt, updatedAt
	item.FromCommit, item.ToCommit = fromCommit, toCommit
	item.ChatID, item.Ordinal, item.Question = chatID, ordinal, question
	item.Plan = Plan{Model: model, Mode: mode, ChatID: chatID, Total: int(planTotal), Partial: partial != 0}
	item.Answer = Answer{RequestID: requestID, ChatID: chatID, Ordinal: ordinal, Seq: uint64(seq), Status: status, Mode: mode,
		Text: answer, FinishReason: finishReason, Code: code, RetryAfter: retryAfter, CitedIDs: []string{}, UnknownIDs: []string{}}
	if citedJSON != "" {
		_ = json.Unmarshal([]byte(citedJSON), &item.Answer.CitedIDs)
	}
	if unknownJSON != "" {
		_ = json.Unmarshal([]byte(unknownJSON), &item.Answer.UnknownIDs)
	}
	item.Plan.Sources = []Source{}
	rows, err := h.db.QueryContext(ctx, `SELECT source_id,path,heading,text,revision,first_line,last_line,column_no,end_column,edit_seq,draft
		FROM exchange_sources WHERE request_id=? ORDER BY ordinal`, requestID)
	if err != nil {
		return HistoryExchange{}, historySQLiteError(err)
	}
	for rows.Next() {
		var source Source
		var draft int
		var first, last, column, endColumn int
		if err := rows.Scan(&source.ID, &source.Path, &source.Heading, &source.Text, &source.Revision, &first, &last, &column, &endColumn, &source.EditSeq, &draft); err != nil {
			rows.Close()
			return HistoryExchange{}, historySQLiteError(err)
		}
		source.FirstLine, source.LastLine, source.Column, source.EndColumn, source.Draft = first, last, column, endColumn, draft != 0
		item.Plan.Sources = append(item.Plan.Sources, source)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return HistoryExchange{}, historySQLiteError(err)
	}
	rows.Close()
	item.ContextRequestIDs = []string{}
	ctxRows, err := h.db.QueryContext(ctx, "SELECT context_request_id FROM exchange_context WHERE request_id=? ORDER BY ordinal", requestID)
	if err != nil {
		return HistoryExchange{}, historySQLiteError(err)
	}
	for ctxRows.Next() {
		var id string
		if err := ctxRows.Scan(&id); err != nil {
			ctxRows.Close()
			return HistoryExchange{}, historySQLiteError(err)
		}
		item.ContextRequestIDs = append(item.ContextRequestIDs, id)
	}
	if err := ctxRows.Err(); err != nil {
		ctxRows.Close()
		return HistoryExchange{}, historySQLiteError(err)
	}
	ctxRows.Close()
	item.Feedback, err = h.feedbackFor(ctx, requestID)
	if err != nil {
		return HistoryExchange{}, err
	}
	item.Operations, err = h.editOperationsForRequest(ctx, requestID)
	if err != nil {
		return HistoryExchange{}, err
	}
	return item, nil
}

func (h *historyStore) ListExchanges(ctx context.Context, chatID, cursor string, limit int) (ExchangePage, error) {
	if !validUUID(chatID) {
		return ExchangePage{}, ErrChatNotFound
	}
	if _, err := h.GetChat(ctx, chatID); err != nil {
		return ExchangePage{}, err
	}
	after := ""
	if cursor != "" {
		var wrapper struct {
			C int `json:"c"`
		}
		if err := decodeHistoryCursor(cursor, &wrapper); err != nil || wrapper.C < 0 {
			return ExchangePage{}, ErrHistoryCursor
		}
		after = fmt.Sprint(wrapper.C)
	}
	limit = clampPage(limit)
	query := `SELECT chat_id,request_id,ordinal,question,answer,mode,model,provider,created_at,updated_at,
		stream_seq,status,finish_reason,error_code,retry_after,cited_json,unknown_json,plan_total,plan_partial,from_commit,to_commit
		FROM exchanges WHERE chat_id=?`
	args := []any{chatID}
	if after != "" {
		query += " AND ordinal < ?"
		args = append(args, after)
	}
	query += " ORDER BY ordinal DESC LIMIT ?"
	args = append(args, limit+1)
	rows, err := h.db.QueryContext(ctx, query, args...)
	if err != nil {
		return ExchangePage{}, historySQLiteError(err)
	}
	var ids []string
	var ordinals []int
	for rows.Next() {
		var chat, requestID, question, answer, mode, model, provider, status, finishReason, code, retryAfter, citedJSON, unknownJSON, fromCommit, toCommit string
		var ordinal int
		var createdAt, updatedAt, seq, planTotal int64
		var partial int
		if err := rows.Scan(&chat, &requestID, &ordinal, &question, &answer, &mode, &model, &provider, &createdAt, &updatedAt,
			&seq, &status, &finishReason, &code, &retryAfter, &citedJSON, &unknownJSON, &planTotal, &partial, &fromCommit, &toCommit); err != nil {
			rows.Close()
			return ExchangePage{}, historySQLiteError(err)
		}
		ids = append(ids, requestID)
		ordinals = append(ordinals, ordinal)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return ExchangePage{}, historySQLiteError(err)
	}
	rows.Close()
	more := len(ids) > limit
	if more {
		ids = ids[:limit]
		ordinals = ordinals[:limit]
	}
	page := ExchangePage{Exchanges: []HistoryExchange{}}
	for i := len(ids) - 1; i >= 0; i-- {
		item, err := h.GetExchange(ctx, ids[i])
		if err != nil {
			return ExchangePage{}, err
		}
		page.Exchanges = append(page.Exchanges, item)
	}
	if more && len(ordinals) > 0 {
		page.NextCursor = encodeHistoryCursor(struct {
			C int `json:"c"`
		}{ordinals[len(ordinals)-1]})
	}
	return page, nil
}

func (h *historyStore) AllExchanges(ctx context.Context, chatID string) ([]HistoryExchange, error) {
	var all []HistoryExchange
	cursor := ""
	for {
		page, err := h.ListExchanges(ctx, chatID, cursor, 100)
		if err != nil {
			return nil, err
		}
		if len(page.Exchanges) == 0 {
			break
		}
		// ListExchanges returns pages newest-first; prepend older pages.
		all = append(append([]HistoryExchange{}, page.Exchanges...), all...)
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	return all, nil
}

var historyQueryToken = regexp.MustCompile(`"[^"\n]+"|[\pL\pN\pM]+`)

func historyMatch(query string) (string, error) {
	tokens := historyQueryToken.FindAllString(query, -1)
	var terms []string
	for _, token := range tokens {
		literal := strings.Trim(token, "\"")
		literal = strings.Join(strings.Fields(literal), " ")
		if literal == "" {
			continue
		}
		terms = append(terms, search.QuoteFTS(literal))
		if len(terms) == 12 {
			break
		}
	}
	if len(terms) == 0 || len(query) > 512 {
		return "", ErrHistoryQuery
	}
	return strings.Join(terms, " AND "), nil
}

type searchCursor struct {
	Chat string `json:"c"`
	Req  string `json:"r"`
	Kind string `json:"k"`
}

func (h *historyStore) SearchChats(ctx context.Context, query, cursor string, limit int) (ChatSearchPage, error) {
	match, err := historyMatch(query)
	if err != nil {
		return ChatSearchPage{}, err
	}
	var after searchCursor
	if err := decodeHistoryCursor(cursor, &after); err != nil || (cursor != "" && after.Chat == "") {
		return ChatSearchPage{}, ErrHistoryCursor
	}
	limit = clampPage(limit)
	sqlText := `SELECT f.chat_id, COALESCE(c.title,''), COALESCE(f.request_id,''), COALESCE(e.ordinal,0), f.kind,
		snippet(history_fts, 3, '«', '»', '…', 16)
		FROM history_fts f
		LEFT JOIN chats c ON c.id=f.chat_id
		LEFT JOIN exchanges e ON e.request_id=f.request_id
		WHERE history_fts MATCH ?`
	args := []any{match}
	if cursor != "" {
		sqlText += ` AND (f.chat_id > ? OR (f.chat_id = ? AND COALESCE(f.request_id,'') > ?) OR (f.chat_id = ? AND COALESCE(f.request_id,'') = ? AND f.kind > ?))`
		args = append(args, after.Chat, after.Chat, after.Req, after.Chat, after.Req, after.Kind)
	}
	sqlText += ` ORDER BY f.chat_id ASC, COALESCE(f.request_id,'') ASC, f.kind ASC LIMIT ?`
	args = append(args, limit+1)
	rows, err := h.db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "fts5") || strings.Contains(strings.ToLower(err.Error()), "syntax") {
			return ChatSearchPage{}, ErrHistoryQuery
		}
		return ChatSearchPage{}, historySQLiteError(err)
	}
	defer rows.Close()
	page := ChatSearchPage{Hits: []ChatSearchHit{}}
	for rows.Next() {
		var hit ChatSearchHit
		if err := rows.Scan(&hit.ChatID, &hit.ChatTitle, &hit.RequestID, &hit.Ordinal, &hit.Kind, &hit.Snippet); err != nil {
			return ChatSearchPage{}, historySQLiteError(err)
		}
		page.Hits = append(page.Hits, hit)
	}
	if err := rows.Err(); err != nil {
		return ChatSearchPage{}, historySQLiteError(err)
	}
	if len(page.Hits) > limit {
		page.Hits = page.Hits[:limit]
		last := page.Hits[len(page.Hits)-1]
		page.NextCursor = encodeHistoryCursor(searchCursor{Chat: last.ChatID, Req: last.RequestID, Kind: last.Kind})
	}
	return page, nil
}

func (h *historyStore) rebuildFTS(ctx context.Context) error {
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM history_fts"); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT id,title FROM chats")
		if err != nil {
			return err
		}
		type chatRow struct{ id, title string }
		var chats []chatRow
		for rows.Next() {
			var row chatRow
			if err := rows.Scan(&row.id, &row.title); err != nil {
				rows.Close()
				return err
			}
			chats = append(chats, row)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, chat := range chats {
			if _, err := tx.ExecContext(ctx, "INSERT INTO history_fts(chat_id,request_id,kind,text) VALUES(?,?,?,?)", chat.id, "", "title", chat.title); err != nil {
				return err
			}
			exRows, err := tx.QueryContext(ctx, "SELECT request_id,question,answer FROM exchanges WHERE chat_id=? ORDER BY ordinal", chat.id)
			if err != nil {
				return err
			}
			type exRow struct{ id, question, answer string }
			var exchanges []exRow
			for exRows.Next() {
				var row exRow
				if err := exRows.Scan(&row.id, &row.question, &row.answer); err != nil {
					exRows.Close()
					return err
				}
				exchanges = append(exchanges, row)
			}
			if err := exRows.Err(); err != nil {
				exRows.Close()
				return err
			}
			exRows.Close()
			for _, ex := range exchanges {
				if _, err := tx.ExecContext(ctx, "INSERT INTO history_fts(chat_id,request_id,kind,text) VALUES(?,?,?,?)", chat.id, ex.id, "question", ex.question); err != nil {
					return err
				}
				if ex.answer != "" {
					if _, err := tx.ExecContext(ctx, "INSERT INTO history_fts(chat_id,request_id,kind,text) VALUES(?,?,?,?)", chat.id, ex.id, "answer", ex.answer); err != nil {
						return err
					}
				}
			}
		}
		return nil
	})
}

func (h *historyStore) feedbackFor(ctx context.Context, requestID string) (StoredFeedback, error) {
	out := StoredFeedback{Sources: []string{}}
	rows, err := h.db.QueryContext(ctx, "SELECT source_id,kind FROM feedback WHERE request_id=? AND active=1 ORDER BY kind,source_id", requestID)
	if err != nil {
		return out, historySQLiteError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var sourceID, kind string
		if err := rows.Scan(&sourceID, &kind); err != nil {
			return out, historySQLiteError(err)
		}
		if kind == "answer" {
			out.Answer = true
		} else {
			out.Sources = append(out.Sources, sourceID)
		}
	}
	return out, rows.Err()
}

func (h *historyStore) SetFeedback(ctx context.Context, input FeedbackRecord) error {
	if !validUUID(input.RequestID) || (input.Kind != "answer" && input.Kind != "source") {
		return ErrHistoryQuery
	}
	if input.Kind == "answer" && input.SourceID != "" || input.Kind == "source" && strings.TrimSpace(input.SourceID) == "" {
		return ErrHistoryQuery
	}
	now := historyNow(h.clock)
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM exchanges WHERE request_id=?", input.RequestID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrExchangeNotFound
		}
		if input.Kind == "source" {
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM exchange_sources WHERE request_id=? AND source_id=?", input.RequestID, input.SourceID).Scan(&exists); err != nil {
				return err
			}
			if exists == 0 {
				return ErrExchangeNotFound
			}
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO feedback(request_id,source_id,kind,active,updated_at) VALUES(?,?,?,?,?)
			ON CONFLICT(request_id,source_id,kind) DO UPDATE SET active=excluded.active,updated_at=excluded.updated_at`,
			input.RequestID, input.SourceID, input.Kind, boolInt(input.Active), now)
		return err
	})
}

func (h *historyStore) getExchangeForUpdate(ctx context.Context, requestID string) (HistoryExchange, error) {
	return h.GetExchange(ctx, requestID)
}

// historyFiles describes the SQLite family for cleanup previews and tests.
func historySidecarFiles(dir string) []string {
	base := historyPath(dir)
	return []string{base, base + "-wal", base + "-shm", base + "-journal"}
}

func historyExists(dir string) bool {
	for _, name := range historySidecarFiles(dir) {
		if info, err := os.Stat(name); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

var _ = fs.ErrNotExist
var _ = time.Now
