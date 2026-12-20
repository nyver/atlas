package assistant

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

type EditOperationFile struct {
	Path             string `json:"path"`
	Status           string `json:"status"`
	UndoStatus       string `json:"undoStatus"`
	Error            string `json:"error,omitempty"`
	UndoError        string `json:"undoError,omitempty"`
	BeforeRevision   string `json:"beforeRevision,omitempty"`
	ExpectedRevision string `json:"expectedRevision,omitempty"`
	ActualRevision   string `json:"actualRevision,omitempty"`
}

type EditOperation struct {
	ID        string              `json:"id"`
	RequestID string              `json:"requestId"`
	Status    string              `json:"status"`
	CreatedAt int64               `json:"createdAt"`
	UpdatedAt int64               `json:"updatedAt"`
	UndoneAt  int64               `json:"undoneAt,omitempty"`
	Files     []EditOperationFile `json:"files"`
}

type editFileRecord struct {
	OperationID      string
	Path             string
	PathKey          string
	BeforeIdentity   string
	Identity         string
	BeforeRevision   string
	ExpectedRevision string
	ActualRevision   string
	BeforeText       string
	AfterText        string
	SourceBytes      []byte
	SaveOperationID  string
	Status           string
	ResultError      string
	UndoStatus       string
	UndoError        string
}

type EditResultRecord struct {
	Path     string
	FileID   string
	Status   string
	Revision string
	Code     string
	Message  string
	Ordinal  int
}

// EditResult is the stored per-file result used when a confirmation is repeated.
type EditResult struct {
	Path     string `json:"path"`
	FileID   string `json:"fileId,omitempty"`
	Status   string `json:"status"`
	Revision string `json:"revision,omitempty"`
	Code     string `json:"code,omitempty"`
	Message  string `json:"message,omitempty"`
	Ordinal  int    `json:"ordinal,omitempty"`
}

func (h *historyStore) editOperationsForRequest(ctx context.Context, requestID string) ([]EditOperation, error) {
	rows, err := h.db.QueryContext(ctx, `SELECT id,request_id,status,created_at,updated_at,undone_at
		FROM edit_operations WHERE request_id=? AND status!='empty' ORDER BY created_at,id`, requestID)
	if err != nil {
		return nil, historySQLiteError(err)
	}
	type opRow struct {
		id, requestID, status    string
		created, updated, undone int64
	}
	var list []opRow
	for rows.Next() {
		var row opRow
		if err := rows.Scan(&row.id, &row.requestID, &row.status, &row.created, &row.updated, &row.undone); err != nil {
			rows.Close()
			return nil, historySQLiteError(err)
		}
		list = append(list, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, historySQLiteError(err)
	}
	rows.Close()
	out := make([]EditOperation, 0, len(list))
	for _, row := range list {
		op := EditOperation{ID: row.id, RequestID: row.requestID, Status: row.status,
			CreatedAt: row.created, UpdatedAt: row.updated, UndoneAt: row.undone, Files: []EditOperationFile{}}
		files, err := h.editFileRecords(ctx, row.id)
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			if file.Status == "prepared" {
				continue
			}
			op.Files = append(op.Files, EditOperationFile{Path: file.Path, Status: file.Status, UndoStatus: file.UndoStatus,
				Error: file.ResultError, UndoError: file.UndoError, BeforeRevision: file.BeforeRevision,
				ExpectedRevision: file.ExpectedRevision, ActualRevision: file.ActualRevision})
		}
		if len(op.Files) == 0 && row.status != "uncertain" {
			continue
		}
		out = append(out, op)
	}
	return out, nil
}

func (h *historyStore) editFileRecords(ctx context.Context, operationID string) ([]editFileRecord, error) {
	rows, err := h.db.QueryContext(ctx, `SELECT operation_id,path,path_key,before_identity,identity,before_revision,expected_revision,
		actual_revision,before_text,after_text,source_bytes,save_operation_id,status,result_error,undo_status,undo_error
		FROM edit_files WHERE operation_id=? ORDER BY path_key`, operationID)
	if err != nil {
		return nil, historySQLiteError(err)
	}
	defer rows.Close()
	var out []editFileRecord
	for rows.Next() {
		var row editFileRecord
		if err := rows.Scan(&row.OperationID, &row.Path, &row.PathKey, &row.BeforeIdentity, &row.Identity,
			&row.BeforeRevision, &row.ExpectedRevision, &row.ActualRevision, &row.BeforeText, &row.AfterText,
			&row.SourceBytes, &row.SaveOperationID, &row.Status, &row.ResultError, &row.UndoStatus, &row.UndoError); err != nil {
			return nil, historySQLiteError(err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func (h *historyStore) getEditOperation(ctx context.Context, operationID string) (EditOperation, []editFileRecord, error) {
	if !validUUID(operationID) {
		return EditOperation{}, nil, ErrEditNotFound
	}
	var op EditOperation
	var files []EditOperationFile
	err := h.db.QueryRowContext(ctx, `SELECT id,request_id,status,created_at,updated_at,undone_at FROM edit_operations WHERE id=?`, operationID).
		Scan(&op.ID, &op.RequestID, &op.Status, &op.CreatedAt, &op.UpdatedAt, &op.UndoneAt)
	if errors.Is(err, sql.ErrNoRows) {
		return EditOperation{}, nil, ErrEditNotFound
	}
	if err != nil {
		return EditOperation{}, nil, historySQLiteError(err)
	}
	records, err := h.editFileRecords(ctx, operationID)
	if err != nil {
		return EditOperation{}, nil, err
	}
	for _, row := range records {
		if row.Status == "prepared" {
			continue
		}
		files = append(files, EditOperationFile{Path: row.Path, Status: row.Status, UndoStatus: row.UndoStatus,
			Error: row.ResultError, UndoError: row.UndoError, BeforeRevision: row.BeforeRevision,
			ExpectedRevision: row.ExpectedRevision, ActualRevision: row.ActualRevision})
	}
	op.Files = files
	return op, records, nil
}

func (h *historyStore) createEditAttempt(ctx context.Context, id, requestID string) (bool, string, error) {
	if !validUUID(id) || !validUUID(requestID) {
		return false, "", ErrHistoryQuery
	}
	if err := historyFail(h, "create_edit"); err != nil {
		return false, "", err
	}
	now := historyNow(h.clock)
	created := false
	status := ""
	err := historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		var existingRequest, existingStatus string
		err := tx.QueryRowContext(ctx, "SELECT request_id,status FROM edit_operations WHERE id=?", id).Scan(&existingRequest, &existingStatus)
		if err == nil {
			if existingRequest != requestID {
				return ErrHistoryConflict
			}
			status = existingStatus
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM exchanges WHERE request_id=?", requestID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrExchangeNotFound
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO edit_operations(id,request_id,status,created_at,updated_at,undone_at)
			VALUES(?,?,'preparing',?,?,0)`, id, requestID, now, now); err != nil {
			return err
		}
		created, status = true, "preparing"
		return nil
	})
	return created, status, err
}

func (h *historyStore) addEditResult(ctx context.Context, id string, result EditResultRecord) error {
	now := historyNow(h.clock)
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO edit_results(operation_id,path,file_id,status,revision,code,message,ordinal)
			VALUES(?,?,?,?,?,?,?,?)
			ON CONFLICT(operation_id,path) DO UPDATE SET file_id=excluded.file_id,status=excluded.status,revision=excluded.revision,
			code=excluded.code,message=excluded.message,ordinal=excluded.ordinal`,
			id, result.Path, result.FileID, result.Status, result.Revision, result.Code, result.Message, result.Ordinal); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE edit_operations SET updated_at=? WHERE id=?", now, id)
		return err
	})
}

func (h *historyStore) editResults(ctx context.Context, id string) ([]EditResult, error) {
	rows, err := h.db.QueryContext(ctx, `SELECT path,file_id,status,revision,code,message,ordinal FROM edit_results
		WHERE operation_id=? ORDER BY ordinal,path`, id)
	if err != nil {
		return nil, historySQLiteError(err)
	}
	defer rows.Close()
	out := []EditResult{}
	for rows.Next() {
		var item EditResult
		if err := rows.Scan(&item.Path, &item.FileID, &item.Status, &item.Revision, &item.Code, &item.Message, &item.Ordinal); err != nil {
			return nil, historySQLiteError(err)
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (h *historyStore) putEditPrepared(ctx context.Context, record editFileRecord) error {
	if err := historyFail(h, "edit_intent"); err != nil {
		return err
	}
	now := historyNow(h.clock)
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO edit_files(operation_id,path,path_key,before_identity,identity,before_revision,
			expected_revision,actual_revision,before_text,after_text,source_bytes,save_operation_id,status,result_error,undo_status,undo_error)
			VALUES(?,?,?,?,?,?,?,'',?,?,?,?,'prepared','','','')`,
			record.OperationID, record.Path, record.PathKey, record.BeforeIdentity, record.BeforeIdentity,
			record.BeforeRevision, record.ExpectedRevision, record.BeforeText, record.AfterText, record.SourceBytes, record.SaveOperationID); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE edit_operations SET updated_at=? WHERE id=?", now, record.OperationID)
		return err
	})
}

func (h *historyStore) markEditApplied(ctx context.Context, operationID, pathKey, identity, revision string) error {
	now := historyNow(h.clock)
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE edit_files SET status='applied',identity=?,actual_revision=?,result_error='',
			undo_status='',undo_error='' WHERE operation_id=? AND path_key=? AND status IN ('prepared','uncertain')`,
			identity, revision, operationID, pathKey)
		if err != nil {
			return err
		}
		if affected, err := result.RowsAffected(); err != nil || affected == 0 {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE edit_operations SET updated_at=? WHERE id=?", now, operationID)
		return err
	})
}

func (h *historyStore) markEditUncertain(ctx context.Context, operationID, pathKey, reason string) error {
	now := historyNow(h.clock)
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE edit_files SET status='uncertain',result_error=? WHERE operation_id=? AND path_key=?`,
			reason, operationID, pathKey); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE edit_operations SET status='uncertain',updated_at=? WHERE id=?", now, operationID)
		return err
	})
}

func (h *historyStore) removePreparedEdit(ctx context.Context, operationID, pathKey string) error {
	now := historyNow(h.clock)
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM edit_files WHERE operation_id=? AND path_key=? AND status='prepared'", operationID, pathKey); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE edit_operations SET updated_at=? WHERE id=?", now, operationID)
		return err
	})
}

func (h *historyStore) reconcileEditFileDisk(ctx context.Context, operationID, pathKey, identity, revision, outcome, reason string) error {
	now := historyNow(h.clock)
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		switch outcome {
		case "applied":
			if _, err := tx.ExecContext(ctx, `UPDATE edit_files SET status='applied',identity=?,actual_revision=?,result_error=''
				WHERE operation_id=? AND path_key=?`, identity, revision, operationID, pathKey); err != nil {
				return err
			}
		case "prepared":
			if _, err := tx.ExecContext(ctx, "DELETE FROM edit_files WHERE operation_id=? AND path_key=?", operationID, pathKey); err != nil {
				return err
			}
		default:
			if _, err := tx.ExecContext(ctx, "UPDATE edit_files SET status='uncertain',result_error=? WHERE operation_id=? AND path_key=?",
				reason, operationID, pathKey); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, "UPDATE edit_operations SET status='uncertain',updated_at=? WHERE id=?", now, operationID)
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE edit_operations SET updated_at=? WHERE id=?", now, operationID)
		return err
	})
}

func (h *historyStore) finalizeEditAttempt(ctx context.Context, operationID string) (string, error) {
	now := historyNow(h.clock)
	status := ""
	err := historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT status FROM edit_files WHERE operation_id=?", operationID)
		if err != nil {
			return err
		}
		var applied, uncertain, prepared int
		for rows.Next() {
			var fileStatus string
			if err := rows.Scan(&fileStatus); err != nil {
				rows.Close()
				return err
			}
			switch fileStatus {
			case "applied":
				applied++
			case "uncertain":
				uncertain++
			case "prepared":
				prepared++
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		switch {
		case uncertain > 0 || prepared > 0:
			status = "uncertain"
		case applied > 0:
			status = "active"
		default:
			status = "empty"
		}
		_, err = tx.ExecContext(ctx, "UPDATE edit_operations SET status=?,updated_at=? WHERE id=?", status, now, operationID)
		return err
	})
	return status, err
}

func (h *historyStore) pendingEditAttempts(ctx context.Context) ([]string, error) {
	rows, err := h.db.QueryContext(ctx, `SELECT DISTINCT o.id FROM edit_operations o
		LEFT JOIN edit_files f ON f.operation_id=o.id
		WHERE o.status='preparing' OR f.status='prepared' OR f.status='uncertain'
		ORDER BY o.created_at,o.id`)
	if err != nil {
		return nil, historySQLiteError(err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, historySQLiteError(err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (h *historyStore) recordEditUndo(ctx context.Context, operationID, pathKey, status, reason string) error {
	now := historyNow(h.clock)
	return historyTransaction(ctx, h.db, func(tx *sql.Tx) error {
		if status == "undone" {
			if _, err := tx.ExecContext(ctx, `UPDATE edit_files SET undo_status='undone',undo_error='',result_error=''
				WHERE operation_id=? AND path_key=?`, operationID, pathKey); err != nil {
				return err
			}
		} else {
			if _, err := tx.ExecContext(ctx, `UPDATE edit_files SET undo_status=?,undo_error=? WHERE operation_id=? AND path_key=?`,
				status, reason, operationID, pathKey); err != nil {
				return err
			}
		}
		return h.updateOperationUndoStatus(ctx, tx, operationID, now)
	})
}

func (h *historyStore) updateOperationUndoStatus(ctx context.Context, tx *sql.Tx, operationID string, now int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT status,undo_status FROM edit_files WHERE operation_id=?`, operationID)
	if err != nil {
		return err
	}
	var applied, undone, skipped, uncertain int
	for rows.Next() {
		var status, undo string
		if err := rows.Scan(&status, &undo); err != nil {
			rows.Close()
			return err
		}
		if status == "uncertain" || status == "prepared" || undo == "uncertain" {
			uncertain++
			continue
		}
		if status == "applied" {
			applied++
			switch undo {
			case "undone":
				undone++
			case "skipped":
				skipped++
			}
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	status := "active"
	switch {
	case uncertain > 0:
		status = "uncertain"
	case applied == 0:
		status = "empty"
	case undone == applied:
		status = "undone"
	case undone > 0:
		status = "partial"
	case skipped > 0:
		status = "active"
	}
	if status == "undone" {
		_, err = tx.ExecContext(ctx, "UPDATE edit_operations SET status=?,updated_at=?,undone_at=? WHERE id=?", status, now, now, operationID)
	} else {
		_, err = tx.ExecContext(ctx, "UPDATE edit_operations SET status=?,updated_at=? WHERE id=?", status, now, operationID)
	}
	return err
}

func (h *historyStore) hasIncompleteEditForChat(ctx context.Context, chatID string) (bool, error) {
	var count int
	err := h.db.QueryRowContext(ctx, `SELECT count(*) FROM edit_operations o
		JOIN exchanges e ON e.request_id=o.request_id
		LEFT JOIN edit_files f ON f.operation_id=o.id
		WHERE e.chat_id=? AND (o.status IN ('preparing','uncertain') OR f.status IN ('prepared','uncertain') OR f.undo_status='uncertain')`, chatID).Scan(&count)
	return count != 0, historySQLiteError(err)
}

func (h *historyStore) editOperationJSON(ctx context.Context, operationID string) (string, error) {
	op, _, err := h.getEditOperation(ctx, operationID)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(op)
	return string(data), err
}
