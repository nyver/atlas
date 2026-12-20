package vault

import (
	"net/url"
	"path"
	"strings"

	"atlas/internal/platform"
)

// LocalLinkTarget is the shared, decoded form of a Markdown or wiki link.
// Paths are relative to the vault root and already validated against the
// current source document.
type LocalLinkTarget struct {
	// RawTarget is the decoded destination without its fragment.
	RawTarget string
	// Anchor is the decoded fragment after '#'.
	Anchor string
	// Paths lists candidate targets relative to the vault root. Wiki links
	// may search first next to the source and then from the vault root.
	Paths []string
	// WikiBasenameFallback marks extensionless single-segment wiki links that
	// may also match a note base name or alias.
	WikiBasenameFallback bool
	Blocked              bool
}

// ParseLocalLink decodes a link destination once, splitting the fragment
// before decoding. It rejects absolute URLs, drive paths, traversal of allowed
// names and percent-encoded path separators that would escape the segment
// rules.
func ParseLocalLink(raw string) (target, anchor string, blocked bool) {
	trimmed := strings.TrimSpace(raw)
	targetPart, anchorPart, _ := strings.Cut(trimmed, "#")
	decodedTarget, err := url.PathUnescape(targetPart)
	decodedAnchor, anchorErr := url.PathUnescape(anchorPart)
	if err != nil || anchorErr != nil || strings.HasPrefix(decodedTarget, "/") ||
		strings.ContainsAny(decodedTarget, "\\:\x00?") {
		return "", "", true
	}
	if decodedTarget != "" {
		for _, part := range strings.Split(decodedTarget, "/") {
			if part == "" || (part != "." && part != ".." && !allowedName(part)) {
				return "", "", true
			}
		}
	}
	return decodedTarget, decodedAnchor, false
}

// ResolveLocalTarget returns every candidate path for a link in sourcePath.
// The result is independent of the filesystem and full-text index.
func ResolveLocalTarget(sourcePath, raw string, wiki bool) LocalLinkTarget {
	target, anchor, blocked := ParseLocalLink(raw)
	if blocked {
		return LocalLinkTarget{Anchor: anchor, Blocked: true}
	}
	if target == "" {
		return LocalLinkTarget{Anchor: anchor, Paths: []string{sourcePath}}
	}
	adjacent := path.Join(path.Dir(sourcePath), target)
	if !IndexPathAllowed(adjacent) {
		return LocalLinkTarget{RawTarget: target, Anchor: anchor, Blocked: true}
	}
	paths := []string{adjacent}
	if wiki {
		fromRoot := path.Clean(target)
		if fromRoot != adjacent && !strings.HasPrefix(target, "..") && IndexPathAllowed(fromRoot) {
			paths = append(paths, fromRoot)
		}
	}
	result := LocalLinkTarget{RawTarget: target, Anchor: anchor, Paths: paths}
	result.WikiBasenameFallback = wiki && !strings.Contains(target, "/") && path.Ext(target) == ""
	return result
}

// ResolveTarget resolves a local target from a note or diagram source. Wiki
// links try the adjacent path first and then the vault root, matching the
// index resolution rules.
func (w *Workspace) ResolveTarget(fromID, target string, wiki bool) (Node, error) {
	from, err := w.node(fromID)
	if err != nil || (from.Kind != "note" && from.Kind != "source") {
		return Node{}, ErrStaleNode
	}
	parsed := ResolveLocalTarget(from.Path, target, wiki)
	if parsed.Blocked {
		return Node{}, platform.ErrBoundary
	}
	if parsed.RawTarget == "" && parsed.Anchor == "" && target != "" {
		return Node{}, platform.ErrBoundary
	}
	if parsed.RawTarget == "" {
		return from, nil
	}
	var lastErr error
	for _, candidate := range parsed.Paths {
		node, lookupErr := w.lookup(candidate)
		if lookupErr == nil {
			return node, nil
		}
		lastErr = lookupErr
	}
	return Node{}, lastErr
}
