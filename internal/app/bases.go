package app

import (
	"context"
	"strings"
	"time"

	"atlas/internal/bases"
	"atlas/internal/gitversion"
	"atlas/internal/index"
	"atlas/internal/vault"
)

type basesOperation struct {
	file             string
	expectedRevision string
	auto             bool
}

type BasesParseRequest struct {
	Text       string            `json:"text,omitempty"`
	Definition *bases.Definition `json:"definition,omitempty"`
}

type BasesParseResponse struct {
	Definition bases.Definition   `json:"definition"`
	Text       string             `json:"text"`
	Columns    []bases.ColumnMeta `json:"columns"`
	View       bases.View         `json:"view"`
}

type BasesKeysRequest struct {
	SessionRef
	Folder string `json:"folder"`
}

type BasesPageRequest struct {
	OverviewRequest
	Query      string            `json:"query,omitempty"`
	Definition *bases.Definition `json:"definition,omitempty"`
	Cursor     string            `json:"cursor,omitempty"`
	Month      string            `json:"month,omitempty"`
}

type BasesPageResponse struct {
	View        bases.View           `json:"view"`
	Columns     []bases.ColumnMeta   `json:"columns"`
	Rows        []bases.OutputRow    `json:"rows"`
	Groups      []bases.Group        `json:"groups,omitempty"`
	Totals      []bases.TotalResult  `json:"totals,omitempty"`
	Diagnostics []bases.Diagnostic   `json:"diagnostics"`
	IssueCount  int                  `json:"issueCount"`
	TotalRows   int                  `json:"totalRows"`
	HasMore     bool                 `json:"hasMore,omitempty"`
	NextOffset  int                  `json:"nextOffset,omitempty"`
	NextCursor  string               `json:"nextCursor,omitempty"`
	Kanban      []bases.KanbanColumn `json:"kanban,omitempty"`
	Calendar    *bases.CalendarPage  `json:"calendar,omitempty"`
	Target      string               `json:"target,omitempty"`
	CursorKind  string               `json:"cursorKind,omitempty"`
	Generation  uint64               `json:"generation"`
	Partial     bool                 `json:"partial"`
}

type BasesCellRequest struct {
	SessionRef
	OperationID      string `json:"operationId"`
	Query            string `json:"query"`
	FileID           string `json:"fileId"`
	ExpectedRevision string `json:"expectedRevision"`
	Key              string `json:"key"`
	Kind             string `json:"kind"`
	Value            string `json:"value"`
	Auto             bool   `json:"auto,omitempty"`
}

func parseBasesRequest(query string, definition *bases.Definition) (*bases.Query, error) {
	if definition != nil {
		return bases.ParseDefinition(*definition)
	}
	if len(query) > bases.MaxQueryBytes {
		return nil, &bases.Error{Code: bases.CodeLimit, Message: "Запрос превышает предел 16 КиБ."}
	}
	return bases.Parse(query)
}

// ParseBases parses, validates and canonically prints a query text or a
// structured definition from the visual builder.
func (a *App) ParseBases(req BasesParseRequest) Result[BasesParseResponse] {
	var query *bases.Query
	var err error
	if req.Definition != nil {
		query, err = bases.ParseDefinition(*req.Definition)
	} else {
		if strings.TrimSpace(req.Text) == "" {
			err = &bases.Error{Code: bases.CodeSyntax, Message: "Введите запрос Atlas Bases."}
		} else {
			query, err = bases.Parse(req.Text)
		}
	}
	if err != nil {
		return result(BasesParseResponse{}, err)
	}
	text := query.Format()
	return result(BasesParseResponse{Definition: query.Def, Text: text, Columns: query.Columns(), View: query.Def.View}, nil)
}

func scopeFailure(err error) error {
	if err == nil {
		return nil
	}
	return &bases.Error{Code: bases.CodeScope, Message: "Папка FROM недоступна, исчезла или находится вне текущей базы."}
}

func validBasesMonth(value string) bool {
	if len(value) != 7 || value[4] != '-' {
		return false
	}
	for index, char := range value {
		if index == 4 {
			continue
		}
		if char < '0' || char > '9' {
			return false
		}
	}
	month := int(value[5]-'0')*10 + int(value[6]-'0')
	return month >= 1 && month <= 12
}

// BasesKeys lists property keys available in the selected folder for the
// builder. A brand-new key can still be typed into the form.
func (a *App) BasesKeys(req BasesKeysRequest) Result[[]string] {
	return within(a, req.SessionRef, func(s *active) ([]string, error) {
		folder := req.Folder
		if folder == "" {
			folder = "."
		}
		if err := bases.ValidateScope(folder); err != nil {
			return []string{}, err
		}
		if s.index == nil {
			return []string{}, index.ErrDisabled
		}
		if err := s.vault.VerifyDirectory(folder); err != nil {
			return []string{}, scopeFailure(err)
		}
		ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
		defer cancel()
		keys, err := s.index.BasesKeys(ctx, folder)
		if err != nil {
			return []string{}, err
		}
		return keys, nil
	})
}

// BasesPage returns one typed page of a query. It uses the bounded overview
// read queue, supports cancellation by RequestID and registers verified source
// identities for every returned row.
func (a *App) BasesPage(req BasesPageRequest) Result[BasesPageResponse] {
	return runOverview(a, req.OverviewRequest, func(ctx context.Context, s *active) (BasesPageResponse, error) {
		if s.index == nil {
			return BasesPageResponse{}, index.ErrDisabled
		}
		query, err := parseBasesRequest(req.Query, req.Definition)
		if err != nil {
			return BasesPageResponse{}, err
		}
		if req.Cursor != "" && !validOpaqueID(req.Cursor) {
			return BasesPageResponse{}, vault.ErrOperation
		}
		if req.Month != "" && !validBasesMonth(req.Month) {
			return BasesPageResponse{}, &bases.Error{Code: bases.CodeValue, Message: "Месяц календаря указывается в формате YYYY-MM."}
		}
		if _, err := overviewVault(ctx, a, s, func(w *vault.Workspace) (struct{}, error) {
			if err := w.VerifyIndexRoot(); err != nil {
				return struct{}{}, err
			}
			if err := w.VerifyDirectory(query.Scope()); err != nil {
				return struct{}{}, scopeFailure(err)
			}
			return struct{}{}, nil
		}); err != nil {
			return BasesPageResponse{}, err
		}
		page, err := s.index.BasesPage(ctx, query, req.Cursor, req.Month)
		if err != nil {
			return BasesPageResponse{}, err
		}
		partial := page.Partial
		partial = registerBasesRows(ctx, a, s, page.Rows, partial)
		for index := range page.Groups {
			partial = registerBasesRows(ctx, a, s, page.Groups[index].Rows, partial)
		}
		for index := range page.Kanban {
			partial = registerBasesRows(ctx, a, s, page.Kanban[index].Rows, partial)
		}
		if page.Calendar != nil {
			for index := range page.Calendar.Days {
				partial = registerBasesRows(ctx, a, s, page.Calendar.Days[index].Rows, partial)
			}
			for index := range page.Calendar.NoDate {
				row := []bases.OutputRow{page.Calendar.NoDate[index].Row}
				partial = registerBasesRows(ctx, a, s, row, partial)
				page.Calendar.NoDate[index].Row = row[0]
			}
		}
		response := BasesPageResponse{
			View: page.View, Columns: page.Columns, Rows: page.Rows, Groups: page.Groups, Totals: page.Totals,
			Diagnostics: page.Diagnostics, IssueCount: page.IssueCount, TotalRows: page.TotalRows,
			HasMore: page.HasMore, NextOffset: page.NextOffset, NextCursor: page.NextCursor,
			Kanban: page.Kanban, Calendar: page.Calendar, Target: page.Target, CursorKind: page.CursorKind,
			Generation: page.Generation, Partial: partial,
		}
		if response.Columns == nil {
			response.Columns = []bases.ColumnMeta{}
		}
		if response.Rows == nil {
			response.Rows = []bases.OutputRow{}
		}
		if response.Diagnostics == nil {
			response.Diagnostics = []bases.Diagnostic{}
		}
		if response.Totals == nil {
			response.Totals = []bases.TotalResult{}
		}
		return response, nil
	})
}

func registerBasesRows(ctx context.Context, a *App, s *active, rows []bases.OutputRow, partial bool) bool {
	if len(rows) == 0 {
		return partial
	}
	missing, err := overviewVault(ctx, a, s, func(w *vault.Workspace) (bool, error) {
		missingAny := false
		for index := range rows {
			if err := ctx.Err(); err != nil {
				return true, err
			}
			node, lookupErr := w.Lookup(rows[index].Path)
			if lookupErr != nil || node.Kind != "note" {
				s.index.Notify(rows[index].Path)
				missingAny = true
				rows[index].FileID = ""
				continue
			}
			rows[index].FileID = node.ID
		}
		return missingAny, nil
	})
	if err != nil || missing {
		return true
	}
	return partial
}

// SaveBasesCell explicitly writes one scalar top-level YAML property from a
// table cell through the normal revision check, recovery journal, index
// notification and optional auto-commit pipeline.
func (a *App) SaveBasesCell(req BasesCellRequest) Result[SaveReceipt] {
	if !validOpaqueID(req.OperationID) || req.ExpectedRevision == "" || req.FileID == "" ||
		req.Key == "" || req.Kind == "" {
		return result(SaveReceipt{}, vault.ErrOperation)
	}
	query, err := bases.Parse(req.Query)
	if err != nil {
		return result(SaveReceipt{}, err)
	}
	if !query.HasDirectColumn(req.Key) {
		return result(SaveReceipt{}, &bases.Error{Code: bases.CodeValue,
			Message: "Свойство не является доступной для правки колонкой этого запроса."})
	}
	input := vault.PropertySaveInput{
		FileID: req.FileID, ExpectedRevision: req.ExpectedRevision, Key: req.Key,
		Kind: req.Kind, Value: req.Value, OperationID: req.OperationID,
	}
	wait, cancel := context.WithTimeout(a.ctx, autoCommitTimeout+5*time.Second)
	defer cancel()
	for {
		a.mu.Lock()
		s := a.current
		if s == nil || s.id != req.SessionID || s.ctx.Err() != nil {
			a.mu.Unlock()
			return result(SaveReceipt{}, errClosed)
		}
		if receipt, replay, replayErr := s.vault.ReplayProperty(input); replay {
			if replayErr == nil && receipt.Revision != "" && receipt.Revision != req.ExpectedRevision {
				a.ensureBasesAutoCommit(s, req.OperationID, receipt.Revision)
			}
			out := s.saveReceipt(receipt, req.OperationID)
			a.mu.Unlock()
			return result(out, replayErr)
		}
		s.clearFinishedAutoCommit()
		if err := s.allowVaultWrite(); err != nil {
			a.mu.Unlock()
			return result(SaveReceipt{}, err)
		}
		file, _ := s.vault.GitFilePath(req.FileID)
		if task := s.gitTask; task != nil && task.autoPath != "" &&
			(strings.EqualFold(task.autoPath, file) || task.autoPaths[strings.ToLower(file)]) {
			a.mu.Unlock()
			select {
			case <-task.done:
				continue
			case <-wait.Done():
				return result(SaveReceipt{}, gitversion.ErrTimeout)
			}
		}
		if s.basesOps == nil {
			s.basesOps = make(map[string]basesOperation)
		}
		if len(s.basesOps) >= 1000 {
			for id := range s.basesOps {
				if !s.vault.HasOperation(id) {
					delete(s.basesOps, id)
				}
			}
		}
		s.basesOps[req.OperationID] = basesOperation{file: file, expectedRevision: req.ExpectedRevision, auto: req.Auto}
		delete(s.autoCommits, req.OperationID)
		receipt, err := s.vault.SaveProperty(s.ctx, input)
		savedAt := time.Now()
		if err == nil {
			s.invalidateAttachmentScanLocked()
			if node, lookup := s.vault.Registered(receipt.FileID); lookup == nil && s.index != nil && s.index.Notify(node.Path) {
				receipt.IndexState = "queued"
			}
			if receipt.Revision != req.ExpectedRevision {
				a.startAutoCommit(s, req.OperationID, file, receipt.Revision, savedAt, req.Auto)
			}
		}
		out := s.saveReceipt(receipt, req.OperationID)
		a.mu.Unlock()
		return result(out, err)
	}
}

// ensureBasesAutoCommit starts auto-commit at most once after a lost response
// is reconciled, using the operation's recorded file and auto flag.
func (a *App) ensureBasesAutoCommit(s *active, operationID, revision string) {
	info, ok := s.basesOps[operationID]
	if !ok {
		return
	}
	if _, exists := s.autoCommits[operationID]; exists {
		return
	}
	a.startAutoCommit(s, operationID, info.file, revision, time.Now(), info.auto)
}
