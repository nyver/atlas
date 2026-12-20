package app

import (
	"context"
	"strings"
	"time"

	"atlas/internal/index"
	"atlas/internal/vault"
)

type StartMentionsRequest struct {
	SessionRef
	FileID   string `json:"fileId"`
	Revision string `json:"revision"`
}

type MentionsStatusRequest struct {
	SessionRef
	TaskID string `json:"taskId"`
}

type MentionsPageRequest struct {
	SessionRef
	TaskID string `json:"taskId"`
	Cursor string `json:"cursor"`
}

type MentionItem struct {
	FileID   string `json:"fileId"`
	Path     string `json:"path"`
	Revision string `json:"revision"`
	Snippet  string `json:"snippet"`
	Line     int    `json:"line"`
}

type MentionSnapshotView struct {
	TaskID         string `json:"taskId"`
	State          string `json:"state"`
	Code           string `json:"code,omitempty"`
	Title          string `json:"title"`
	TargetRevision string `json:"targetRevision"`
	Processed      int    `json:"processed"`
	Total          int    `json:"total"`
	Partial        bool   `json:"partial"`
	Limited        bool   `json:"limited"`
	Generation     uint64 `json:"generation"`
}

type MentionPageResponse struct {
	MentionSnapshotView
	Items      []MentionItem `json:"items"`
	NextCursor string        `json:"nextCursor"`
}

func validRevisionHash(value string) bool {
	if !strings.HasPrefix(value, "sha256:") || len(value) != len("sha256:")+64 {
		return false
	}
	for _, r := range value[len("sha256:"):] {
		if !(r >= '0' && r <= '9') && !(r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

func mentionSnapshotView(snapshot index.MentionSnapshot) MentionSnapshotView {
	return MentionSnapshotView{
		TaskID: snapshot.TaskID, State: snapshot.State, Code: snapshot.Code, Title: snapshot.Title,
		TargetRevision: snapshot.TargetRevision, Processed: snapshot.Processed, Total: snapshot.Total,
		Partial: snapshot.Partial, Limited: snapshot.Limited, Generation: snapshot.Generation,
	}
}

func (a *App) StartMentions(req StartMentionsRequest) Result[MentionSnapshotView] {
	return within(a, req.SessionRef, func(s *active) (MentionSnapshotView, error) {
		if s.index == nil {
			return MentionSnapshotView{}, index.ErrDisabled
		}
		if req.FileID == "" || !validRevisionHash(req.Revision) {
			return MentionSnapshotView{}, vault.ErrOperation
		}
		node, err := s.vault.Registered(req.FileID)
		if err != nil {
			return MentionSnapshotView{}, err
		}
		current, err := s.vault.Lookup(node.Path)
		if err != nil {
			return MentionSnapshotView{}, err
		}
		if current.ID != req.FileID || current.Kind != "note" {
			return MentionSnapshotView{}, vault.ErrStaleNode
		}
		if err := s.vault.VerifyIndexRoot(); err != nil {
			return MentionSnapshotView{}, err
		}
		ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
		defer cancel()
		snapshot, err := s.vault.IndexSource().Read(ctx, node.Path)
		if err != nil {
			return MentionSnapshotView{}, err
		}
		if snapshot.Revision != req.Revision {
			if s.index != nil {
				s.index.Notify(node.Path)
			}
			return MentionSnapshotView{}, errChanged
		}
		task, err := s.index.StartMentions(ctx, node.Path, snapshot.Revision)
		if err != nil {
			return MentionSnapshotView{}, err
		}
		return mentionSnapshotView(task), nil
	})
}

func (a *App) MentionsStatus(req MentionsStatusRequest) Result[MentionSnapshotView] {
	return within(a, req.SessionRef, func(s *active) (MentionSnapshotView, error) {
		if s.index == nil {
			return MentionSnapshotView{}, index.ErrDisabled
		}
		if !validOpaqueID(req.TaskID) {
			return MentionSnapshotView{}, vault.ErrOperation
		}
		snapshot, err := s.index.MentionsStatus(req.TaskID)
		if err != nil {
			return MentionSnapshotView{}, err
		}
		return mentionSnapshotView(snapshot), nil
	})
}

func (a *App) MentionsPage(req MentionsPageRequest) Result[MentionPageResponse] {
	return within(a, req.SessionRef, func(s *active) (MentionPageResponse, error) {
		if s.index == nil {
			return MentionPageResponse{}, index.ErrDisabled
		}
		if !validOpaqueID(req.TaskID) || (req.Cursor != "" && !validOpaqueID(req.Cursor)) {
			return MentionPageResponse{}, vault.ErrOperation
		}
		page, err := s.index.MentionsPage(s.ctx, req.TaskID, req.Cursor)
		if err != nil {
			return MentionPageResponse{}, err
		}
		out := MentionPageResponse{MentionSnapshotView: mentionSnapshotView(page.MentionSnapshot),
			Items: make([]MentionItem, 0, len(page.Items)), NextCursor: page.NextCursor}
		for _, item := range page.Items {
			node, err := s.vault.Lookup(item.Path)
			if err != nil || node.Kind != "note" {
				s.index.Notify(item.Path)
				out.Partial = true
				continue
			}
			out.Items = append(out.Items, MentionItem{
				FileID: node.ID, Path: item.Path, Revision: item.Revision, Snippet: item.Snippet, Line: item.Line,
			})
		}
		return out, nil
	})
}

func (a *App) CancelMentions(req MentionsStatusRequest) Result[Done] {
	return within(a, req.SessionRef, func(s *active) (Done, error) {
		if s.index == nil {
			return Done{}, index.ErrDisabled
		}
		if !validOpaqueID(req.TaskID) {
			return Done{}, vault.ErrOperation
		}
		if err := s.index.CancelMentions(req.TaskID); err != nil {
			return Done{}, err
		}
		return Done{}, nil
	})
}
