package index

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"

	"atlas/internal/platform"
	"atlas/internal/vault"
)

type DiagnosticIssue struct {
	Path   string `json:"path,omitempty"`
	Reason string `json:"reason"`
}

type Diagnostics struct {
	Indexed     int               `json:"indexed"`
	Stale       int               `json:"stale"`
	Skipped     int               `json:"skipped"`
	Failed      int               `json:"failed"`
	Pending     int               `json:"pending"`
	LastSuccess string            `json:"lastSuccess"`
	Bytes       int64             `json:"bytes"`
	Issues      []DiagnosticIssue `json:"issues"`
	Code        string            `json:"code"`
}

func (s *Service) Diagnostics(ctx context.Context) (Diagnostics, error) {
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	s.mu.Lock()
	info := Diagnostics{Pending: len(s.pending), Code: s.status.Code, Issues: []DiagnosticIssue{}}
	if s.current != nil {
		info.Pending++
	}
	if s.overflow {
		info.Pending++
	}
	if !s.lastSuccess.IsZero() {
		info.LastSuccess = s.lastSuccess.UTC().Format("2006-01-02T15:04:05Z")
	}
	s.mu.Unlock()
	if s.active == nil {
		return info, nil
	}
	if s.active.corrupt.Load() {
		info.Code = "INDEX_CORRUPT"
		return info, nil
	}
	db := s.active.reader
	err := db.QueryRowContext(ctx, `SELECT coalesce(sum(state='ready'),0), coalesce(sum(state='stale'),0),
		coalesce(sum(state='skipped'),0), coalesce(sum(state='error'),0) FROM files`).
		Scan(&info.Indexed, &info.Stale, &info.Skipped, &info.Failed)
	if err != nil {
		return info, sqliteError(err)
	}
	rows, err := db.QueryContext(ctx, `SELECT path, coalesce(error_code,'') FROM files
		WHERE state!='ready' ORDER BY path_key LIMIT 100`)
	if err != nil {
		return info, sqliteError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var issue DiagnosticIssue
		if err := rows.Scan(&issue.Path, &issue.Reason); err != nil {
			return info, sqliteError(err)
		}
		if !vault.IndexPathAllowed(issue.Path) {
			issue.Path = ""
		}
		if issue.Reason != "UNSUPPORTED" && issue.Reason != "UNREADABLE" {
			issue.Reason = "UNAVAILABLE"
		}
		info.Issues = append(info.Issues, issue)
	}
	if err := rows.Err(); err != nil {
		return info, sqliteError(err)
	}
	dir, err := platform.OpenDirectory(s.home)
	if err != nil {
		return info, err
	}
	defer dir.Close()
	entries, err := dir.Entries()
	if err != nil {
		return info, err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !safeDatabase(name) && !safeDatabase(stripJournalSuffix(name)) {
			continue
		}
		file, object, err := dir.OpenFile(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return info, err
		}
		data, err := file.Stat()
		if err := errors.Join(err, file.Close()); err != nil {
			return info, err
		}
		if object.Links == 1 {
			info.Bytes += data.Size()
		}
	}
	return info, nil
}

func stripJournalSuffix(name string) string {
	extension := filepath.Ext(name)
	if extension == ".sqlite-wal" || extension == ".sqlite-shm" {
		return name[:len(name)-4]
	}
	return ""
}
