package app

import (
	"errors"
	"strings"
	"unicode/utf8"

	documents "atlas/internal/document"
	"atlas/internal/index"
	"atlas/internal/platform"
	"atlas/internal/vault"
)

const maxLinkPreviewRunes = 1000

type LinkPreviewRequest struct {
	SessionRef
	FromID  string                 `json:"fromId"`
	Target  string                 `json:"target"`
	Wiki    bool                   `json:"wiki,omitempty"`
	Buffers []vault.OpenNoteBuffer `json:"buffers,omitempty"`
}

type LinkPreviewCandidate struct {
	Path     string `json:"path"`
	Line     int    `json:"line,omitempty"`
	Revision string `json:"revision,omitempty"`
}

type LinkPreview struct {
	State       string                 `json:"state"` // resolved, missing, missing_anchor, ambiguous, blocked, unsupported
	Path        string                 `json:"path,omitempty"`
	Heading     string                 `json:"heading,omitempty"`
	HeadingLine int                    `json:"headingLine,omitempty"`
	Text        string                 `json:"text,omitempty"`
	Revision    string                 `json:"revision,omitempty"`
	Modified    bool                   `json:"modified,omitempty"`
	Truncated   bool                   `json:"truncated,omitempty"`
	Candidates  []LinkPreviewCandidate `json:"candidates,omitempty"`
}

func (a *App) PreviewLink(req LinkPreviewRequest) Result[LinkPreview] {
	return within(a, req.SessionRef, func(s *active) (LinkPreview, error) {
		if len(req.Target) > 4096 || len(req.Buffers) > 200 {
			return LinkPreview{}, vault.ErrExceeded
		}
		from, err := s.vault.Registered(req.FromID)
		if err != nil || (from.Kind != "note" && from.Kind != "source") {
			return LinkPreview{}, vault.ErrOperation
		}
		parsed := vault.ResolveLocalTarget(from.Path, req.Target, req.Wiki)
		if parsed.Blocked {
			return LinkPreview{State: "blocked"}, nil
		}
		node, state, candidates := s.resolvePreviewTarget(from, req.Target, req.Wiki)
		switch state {
		case "ambiguous":
			return LinkPreview{State: "ambiguous", Candidates: candidates}, nil
		case "missing":
			return LinkPreview{State: "missing"}, nil
		case "blocked":
			return LinkPreview{State: "blocked"}, nil
		case "resolved":
		default:
			return LinkPreview{State: state}, nil
		}
		if node.Kind != "note" {
			return LinkPreview{State: "unsupported", Path: node.Path}, nil
		}
		doc, err := s.vault.Read(node.ID)
		if err != nil {
			if errors.Is(err, platform.ErrBoundary) {
				return LinkPreview{State: "blocked"}, nil
			}
			if errors.Is(err, vault.ErrStaleNode) {
				return LinkPreview{State: "missing"}, nil
			}
			return LinkPreview{}, err
		}
		text := doc.Text
		revision := doc.Revision
		modified := false
		for _, buffer := range req.Buffers {
			if len(buffer.Text) > vault.MaxText || !utf8.ValidString(buffer.Text) {
				return LinkPreview{}, vault.ErrExceeded
			}
			if buffer.FileID != node.ID {
				continue
			}
			if buffer.Text != doc.Text || (buffer.BaseRevision != "" && buffer.BaseRevision != doc.Revision) {
				modified = true
			}
			text = buffer.Text
			if buffer.BaseRevision != "" {
				revision = buffer.BaseRevision
			}
			break
		}
		preview, err := previewText(node, text, parsed.Anchor)
		if err != nil {
			return LinkPreview{}, err
		}
		if preview.State != "" && preview.State != "resolved" {
			preview.Path = node.Path
			preview.Revision = revision
			preview.Modified = modified
			return preview, nil
		}
		preview.State = "resolved"
		preview.Path = node.Path
		preview.Revision = revision
		preview.Modified = modified
		return preview, nil
	})
}

func (s *active) resolvePreviewTarget(from vault.Node, target string, wiki bool) (vault.Node, string, []LinkPreviewCandidate) {
	if s.index != nil {
		resolved, err := s.index.Resolve(s.ctx, from.Path, target, wiki)
		if err == nil && (wiki || resolved.State != "missing") {
			switch resolved.State {
			case "ambiguous":
				candidates := make([]LinkPreviewCandidate, 0, len(resolved.Candidates))
				for _, candidate := range resolved.Candidates {
					candidates = append(candidates, LinkPreviewCandidate{
						Path: candidate.Path, Line: candidate.Line, Revision: candidate.Revision,
					})
				}
				return vault.Node{}, "ambiguous", candidates
			case "blocked":
				return vault.Node{}, "blocked", nil
			case "missing", "missing_anchor":
				// Fall through to the vault resolver so a present document with
				// a missing heading is reported as missing_anchor.
			default:
				if len(resolved.Candidates) > 0 {
					if node, lookupErr := s.vault.Lookup(resolved.Candidates[0].Path); lookupErr == nil {
						return node, "resolved", nil
					}
				}
			}
		} else if err != nil && !errors.Is(err, index.ErrDisabled) && !errors.Is(err, vault.ErrOperation) {
			return vault.Node{}, "missing", nil
		}
	}
	parsed := vault.ResolveLocalTarget(from.Path, target, wiki)
	if parsed.Blocked {
		return vault.Node{}, "blocked", nil
	}
	if parsed.RawTarget == "" {
		return from, "resolved", nil
	}
	for _, candidate := range parsed.Paths {
		for _, path := range []string{candidate, candidate + ".md", candidate + ".markdown"} {
			if node, err := s.vault.Lookup(path); err == nil && (node.Kind == "note" || node.Kind == "source") {
				return node, "resolved", nil
			}
		}
	}
	return vault.Node{}, "missing", nil
}

func previewText(node vault.Node, text, anchor string) (LinkPreview, error) {
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(normalized, "\n")
	preview := LinkPreview{}
	start, end := 0, len(lines)
	if anchor != "" {
		snapshot := documents.Parse(node.Path, "md", []byte(normalized))
		matches := make([]documents.Heading, 0, 1)
		for _, heading := range snapshot.Headings {
			if documents.Anchor(heading.Title) == anchor || strings.EqualFold(strings.TrimSpace(heading.Title), strings.TrimSpace(anchor)) {
				matches = append(matches, heading)
			}
		}
		if len(matches) == 0 {
			return LinkPreview{State: "missing_anchor"}, nil
		}
		if len(matches) > 1 {
			candidates := make([]LinkPreviewCandidate, 0, len(matches))
			for _, heading := range matches {
				candidates = append(candidates, LinkPreviewCandidate{Path: node.Path, Line: heading.Line})
			}
			return LinkPreview{State: "ambiguous", Candidates: candidates}, nil
		}
		heading := matches[0]
		found := heading.Line - 1
		level := heading.Level
		preview.Heading = heading.Title
		preview.HeadingLine = heading.Line
		if found < 0 || found >= len(lines) {
			return LinkPreview{State: "missing_anchor"}, nil
		}
		start = found
		for _, heading := range snapshot.Headings {
			if heading.Line-1 > start && heading.Level <= level {
				end = heading.Line - 1
				break
			}
		}
	} else if start < len(lines)-1 && strings.TrimSpace(lines[0]) == "---" {
		for index := 1; index < len(lines); index++ {
			if strings.TrimSpace(lines[index]) == "---" {
				start = index + 1
				break
			}
		}
	}
	if start < 0 {
		start = 0
	}
	if end > len(lines) {
		end = len(lines)
	}
	body := strings.TrimSpace(strings.Join(lines[start:end], "\n"))
	if utf8.RuneCountInString(body) > maxLinkPreviewRunes {
		runes := []rune(body)
		body = string(runes[:maxLinkPreviewRunes])
		preview.Truncated = true
	}
	preview.Text = body
	return preview, nil
}
