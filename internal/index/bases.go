package index

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"atlas/internal/bases"
	"atlas/internal/document"
	"github.com/google/uuid"
)

// BasesPage is one page of an Atlas Bases query plus generation metadata.
type BasesPage struct {
	bases.Page
	Generation uint64 `json:"generation"`
	Partial    bool   `json:"partial"`
}

func basesCursorKey(query *bases.Query) string {
	sum := sha256.Sum256([]byte(query.Format()))
	return "bases:" + hex.EncodeToString(sum[:])
}

func (s *Service) basesCursor(token, key string) (pageCursor, error) {
	if token == "" {
		return pageCursor{key: key}, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.cursors[token]
	if !ok || stored.key != key || stored.generation != s.generation {
		return pageCursor{}, ErrCursor
	}
	return stored, nil
}

func (s *Service) nextBasesCursor(key, kind, target string, offset int) string {
	id := uuid.NewString()
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cursors) >= 1000 {
		clear(s.cursors)
	}
	s.cursors[id] = pageCursor{key: key, generation: s.generation, offset: offset, kind: kind, target: target}
	return id
}

// BasesPage reads the requested properties, evaluates the query and returns a
// single consistent page. Cursors are bound to the definition and generation.
func (s *Service) BasesPage(ctx context.Context, query *bases.Query, cursor, month string) (BasesPage, error) {
	return readIndex(s, func(store *store, generation uint64, partial bool) (BasesPage, error) {
		if store.version < currentSchemaVersion {
			return BasesPage{}, ErrUpgrade
		}
		key := basesCursorKey(query)
		stored, err := s.basesCursor(cursor, key)
		if err != nil {
			return BasesPage{}, err
		}
		options := bases.PageOptions{Month: month}
		if cursor != "" {
			options.Kind, options.Target, options.Offset = stored.kind, stored.target, stored.offset
		}
		rows, err := store.basesRows(ctx, query.Scope(), query.SourceFields())
		if err != nil {
			return BasesPage{}, err
		}
		evaluation := query.Evaluate(rows)
		page, err := query.Page(evaluation, options)
		if errors.Is(err, bases.ErrCursorExpired) {
			return BasesPage{}, ErrCursor
		}
		if err != nil {
			return BasesPage{}, err
		}
		// Fill opaque continuation tokens for the current view bucket.
		switch page.View.Type {
		case "KANBAN":
			for index := range page.Kanban {
				column := &page.Kanban[index]
				if column.HasMore {
					column.NextCursor = s.nextBasesCursor(key, "kanban", column.Key, column.NextOffset)
				}
			}
		case "CALENDAR":
			if page.Calendar != nil {
				if page.Calendar.HasMore {
					page.Calendar.NextCursor = s.nextBasesCursor(key, "month", page.Calendar.Month, page.Calendar.NextOffset)
				}
				if page.Calendar.NoDateHasMore {
					page.Calendar.NoDateNextCursor = s.nextBasesCursor(key, "nodate", "", page.Calendar.NoDateNextOffset)
				}
			}
		default:
			if page.HasMore {
				kind := "table"
				if page.View.Type == "GALLERY" {
					kind = "gallery"
				}
				page.NextCursor = s.nextBasesCursor(key, kind, "", page.NextOffset)
			}
		}
		return BasesPage{Page: page, Generation: generation, Partial: partial}, nil
	})
}

func scopeCondition(scope string, args *[]any) string {
	if scope == "" || scope == "." {
		return ""
	}
	key := document.Key(scope)
	*args = append(*args, key, key+"/", key+"0")
	return " AND (f.norm_path=? OR (f.norm_path>=? AND f.norm_path<?))"
}

func (store *store) basesRows(ctx context.Context, scope string, keys []string) ([]bases.Row, error) {
	var args []any
	scopeSQL := scopeCondition(scope, &args)
	statement := `SELECT f.path,f.title,f.revision,f.base_header_error,f.base_field_errors,coalesce(bp.key,''),coalesce(bp.kind,''),coalesce(bp.value,'')
		FROM files f`
	if len(keys) > 0 {
		placeholders := markers(len(keys))
		statement += ` LEFT JOIN base_properties bp ON bp.file_id=f.id AND bp.key IN (` + placeholders + `)`
		queryArgs := make([]any, 0, len(keys)+len(args))
		for _, key := range keys {
			queryArgs = append(queryArgs, key)
		}
		queryArgs = append(queryArgs, args...)
		args = queryArgs
	} else {
		statement += ` LEFT JOIN base_properties bp ON 0`
	}
	statement += ` WHERE f.kind='md' AND f.state='ready'` + scopeSQL + `
		ORDER BY f.path,f.id,bp.key`
	rows, err := store.reader.QueryContext(ctx, statement, args...)
	if err != nil {
		return nil, sqliteError(err)
	}
	defer rows.Close()
	result := []bases.Row{}
	dataBytes := 0
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var path, title, revision, propertyKey, kind, value string
		var headerErr, fieldErrors int
		if err := rows.Scan(&path, &title, &revision, &headerErr, &fieldErrors, &propertyKey, &kind, &value); err != nil {
			return nil, sqliteError(err)
		}
		dataBytes += len(path) + len(title) + len(revision) + len(propertyKey) + len(value)
		if dataBytes > bases.MaxDataBytes {
			return nil, &bases.Error{Code: bases.CodeLimit, Message: "Выборка превышает предел 32 МиБ данных. Сузьте область FROM или условия WHERE."}
		}
		if len(result) == 0 || result[len(result)-1].Path != path {
			result = append(result, bases.Row{Path: path, Title: title, Revision: revision, HeaderErr: headerErr != 0,
				FieldErrors: fieldErrors, Values: make(map[string]bases.Value)})
		}
		if propertyKey == "" {
			continue
		}
		current := &result[len(result)-1]
		current.Values[propertyKey] = storedPropertyValue(kind, value)
	}
	if err := rows.Err(); err != nil {
		return nil, sqliteError(err)
	}
	if err := rows.Close(); err != nil {
		return nil, sqliteError(err)
	}
	return result, nil
}

func storedPropertyValue(kind, value string) bases.Value {
	switch kind {
	case document.PropertyList:
		var items []document.PropertyItem
		if err := json.Unmarshal([]byte(value), &items); err != nil {
			return bases.ErrorValue(document.PropertyErrorType, bases.ErrorMessage(document.PropertyErrorType))
		}
		values := make([]bases.Value, 0, len(items))
		for _, item := range items {
			values = append(values, bases.Value{Kind: item.Kind, Text: item.Text})
		}
		return bases.ListValue(values)
	case document.PropertyError:
		if value == "" {
			value = document.PropertyErrorType
		}
		return bases.ErrorValue(value, bases.ErrorMessage(value))
	case document.PropertyNull, "":
		return bases.NullValue()
	default:
		return bases.Value{Kind: kind, Text: value}
	}
}

// BasesKeys lists distinct property keys observed in Markdown files inside the
// folder scope (or the whole vault when scope is ".").
func (s *Service) BasesKeys(ctx context.Context, scope string) ([]string, error) {
	return readIndex(s, func(store *store, _ uint64, _ bool) ([]string, error) {
		if store.version < currentSchemaVersion {
			return nil, ErrUpgrade
		}
		var args []any
		scopeSQL := scopeCondition(scope, &args)
		rows, err := store.reader.QueryContext(ctx, `SELECT DISTINCT bp.key FROM base_properties bp
			JOIN files f ON f.id=bp.file_id
			WHERE f.kind='md' AND f.state='ready'`+scopeSQL+` ORDER BY bp.key`, args...)
		if err != nil {
			return nil, sqliteError(err)
		}
		defer rows.Close()
		keys := []string{}
		for rows.Next() {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			var key string
			if err := rows.Scan(&key); err != nil {
				return nil, sqliteError(err)
			}
			keys = append(keys, key)
			if len(keys) > 10000 {
				return nil, &bases.Error{Code: bases.CodeLimit, Message: "Слишком много разных ключей в выбранной папке."}
			}
		}
		if err := rows.Err(); err != nil {
			return nil, sqliteError(err)
		}
		return keys, nil
	})
}
