package exporter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"

	"atlas/internal/document"
	"atlas/internal/platform"
	"atlas/internal/vault"
)

type scanProblem struct {
	Path   string
	Reason string
}

type vaultFile struct {
	Path     string
	Kind     string // note, source, image, other
	Identity string
	Revision string
	Size     int64
	Modified int64
	Private  bool
	Readable bool
	Parsed   document.Snapshot
}

type snapshot struct {
	root, rootIdentity string
	priv               vault.PrivacyState
	files              map[string]*vaultFile // lower path key
	dirs               map[string]string     // lower relative path -> identity
	list               []*vaultFile          // sorted by path
	problems           []scanProblem
	byNorm             map[string][]*vaultFile
	byBase             map[string][]*vaultFile
	byAlias            map[string][]*vaultFile
	fingerprint        string
}

func lowerPath(value string) string { return strings.ToLower(value) }

func fileKind(relative string) string {
	switch document.Kind(relative) {
	case "md":
		return "note"
	case "mermaid", "plantuml":
		return "source"
	case "image":
		return "image"
	default:
		return "other"
	}
}

func baseKey(relative string) string {
	base := path.Base(relative)
	if ext := path.Ext(base); document.Kind(base) != "" {
		base = strings.TrimSuffix(base, ext)
	}
	return document.Key(base)
}

func revisionOf(data []byte) string {
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}

type snapshotScan struct {
	opts     Options
	rootDir  *platform.Directory
	priv     vault.PrivacyState
	files    map[string]*vaultFile
	dirs     map[string]string
	problems []scanProblem
	byNorm   map[string][]*vaultFile
	byBase   map[string][]*vaultFile
	byAlias  map[string][]*vaultFile
}

func scanVault(ctx context.Context, opts Options) (*snapshot, error) {
	priv, err := vault.ReadPrivacyAt(opts.Root, opts.ProfileDir)
	if errors.Is(err, vault.ErrPrivacy) {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	rootDir, err := platform.OpenDirectory(opts.Root)
	if err != nil {
		return nil, err
	}
	defer rootDir.Close()
	if !rootDir.Info.Directory || (opts.RootIdentity != "" && rootDir.Info.ID != opts.RootIdentity) {
		return nil, platform.ErrBoundary
	}
	scan := &snapshotScan{opts: opts, rootDir: rootDir, priv: priv, files: map[string]*vaultFile{},
		dirs: map[string]string{"": rootDir.Info.ID}, byNorm: map[string][]*vaultFile{},
		byBase: map[string][]*vaultFile{}, byAlias: map[string][]*vaultFile{}}
	if err := scan.walk(ctx, rootDir, ""); err != nil {
		return nil, err
	}
	snap := &snapshot{
		root: opts.Root, rootIdentity: rootDir.Info.ID, priv: priv, files: scan.files, dirs: scan.dirs,
		problems: scan.problems, byNorm: scan.byNorm, byBase: scan.byBase, byAlias: scan.byAlias,
	}
	for _, file := range scan.files {
		snap.list = append(snap.list, file)
	}
	sort.Slice(snap.list, func(i, j int) bool {
		left, right := strings.ToLower(snap.list[i].Path), strings.ToLower(snap.list[j].Path)
		if left == right {
			return snap.list[i].Path < snap.list[j].Path
		}
		return left < right
	})
	for key := range snap.byNorm {
		sortFiles(snap.byNorm[key])
	}
	for key := range snap.byBase {
		sortFiles(snap.byBase[key])
	}
	for key := range snap.byAlias {
		sortFiles(snap.byAlias[key])
	}
	snap.fingerprint = snap.computeFingerprint()
	return snap, nil
}

func sortFiles(files []*vaultFile) {
	sort.Slice(files, func(i, j int) bool { return strings.ToLower(files[i].Path) < strings.ToLower(files[j].Path) })
}

func (s *snapshotScan) addProblem(relative, reason string) {
	s.problems = append(s.problems, scanProblem{Path: relative, Reason: reason})
}

func (s *snapshotScan) walk(ctx context.Context, dir *platform.Directory, relative string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := dir.Entries()
	if err != nil {
		s.addProblem(relative, "cannot list directory")
		return nil
	}
	sort.Slice(entries, func(i, j int) bool {
		left, right := strings.ToLower(entries[i].Name()), strings.ToLower(entries[j].Name())
		if left == right {
			return entries[i].Name() < entries[j].Name()
		}
		return left < right
	})
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		child := name
		if relative != "" {
			child = relative + "/" + name
		}
		if !vault.IndexPathAllowed(child) {
			continue
		}
		if s.opts.ScanHook != nil {
			if hookErr := s.opts.ScanHook(child); hookErr != nil {
				s.addProblem(child, "access denied")
				continue
			}
		}
		info, err := dir.Stat(name)
		if errors.Is(err, platform.ErrBoundary) || errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			s.addProblem(child, "cannot inspect object")
			continue
		}
		private := s.priv.Covers(child)
		if info.Directory {
			s.dirs[lowerPath(child)] = info.ID
			next, err := dir.OpenChild(name, info.ID)
			if err != nil {
				if !errors.Is(err, platform.ErrBoundary) && !errors.Is(err, fs.ErrNotExist) {
					s.addProblem(child, "cannot open directory")
				}
				continue
			}
			walkErr := s.walk(ctx, next, child)
			next.Close()
			if walkErr != nil {
				return walkErr
			}
			continue
		}
		file := &vaultFile{Path: child, Kind: fileKind(child), Identity: info.ID, Size: info.Size,
			Modified: info.Modified, Private: private}
		if info.Links != 1 {
			if !private {
				s.addProblem(child, "linked object cannot be read")
			}
			file.Readable = false
		} else if file.Kind == "note" && !private {
			raw, readable := s.readNote(dir, name, info, child)
			if readable {
				file.Readable = true
				file.Revision = revisionOf(raw)
				file.Parsed = document.Parse(child, "md", raw)
			}
		} else if file.Kind == "note" {
			// Private notes are candidates by path and base name only; their
			// bodies, aliases and headings are never read.
			file.Readable = false
		} else {
			file.Readable = true
		}
		key := lowerPath(child)
		s.files[key] = file
		s.byNorm[document.Key(child)] = append(s.byNorm[document.Key(child)], file)
		if file.Kind == "note" {
			s.byBase[baseKey(child)] = append(s.byBase[baseKey(child)], file)
			if file.Readable && file.Kind == "note" {
				for _, alias := range file.Parsed.Meta.Aliases {
					aliasKey := document.Key(alias)
					if aliasKey != "" {
						s.byAlias[aliasKey] = append(s.byAlias[aliasKey], file)
					}
				}
			}
		}
	}
	return nil
}

func (s *snapshotScan) readNote(dir *platform.Directory, name string, info platform.Info, relative string) ([]byte, bool) {
	file, meta, err := dir.OpenFile(name)
	if err != nil {
		s.addProblem(relative, "cannot read note")
		return nil, false
	}
	defer file.Close()
	if meta.ID != info.ID || meta.Directory || meta.Links != 1 {
		s.addProblem(relative, "note changed during scan")
		return nil, false
	}
	if meta.Size > vault.MaxText {
		s.addProblem(relative, "note exceeds size limit")
		return nil, false
	}
	data, err := io.ReadAll(io.LimitReader(file, vault.MaxText+1))
	if err != nil || len(data) > vault.MaxText {
		s.addProblem(relative, "cannot read note")
		return nil, false
	}
	current, err := dir.Stat(name)
	if err != nil || current.ID != info.ID || current.Size != info.Size {
		s.addProblem(relative, "note changed during scan")
		return nil, false
	}
	return data, true
}

type fingerprintRecord struct {
	Path     string
	Kind     string
	Identity string
	Private  bool
	Size     int64
	Modified int64
	Revision string
	Title    string
	Aliases  []string
	Headings []string
}

func (s *snapshot) computeFingerprint() string {
	files := make([]fingerprintRecord, 0, len(s.list))
	for _, file := range s.list {
		record := fingerprintRecord{Path: lowerPath(file.Path), Kind: file.Kind, Identity: file.Identity,
			Private: file.Private, Size: file.Size, Modified: file.Modified, Revision: file.Revision}
		if file.Readable && file.Kind == "note" {
			record.Title = file.Parsed.Title
			record.Aliases = slices.Clone(file.Parsed.Meta.Aliases)
			for _, heading := range file.Parsed.Headings {
				record.Headings = append(record.Headings, heading.Title)
			}
		}
		files = append(files, record)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	dirs := make([][2]string, 0, len(s.dirs))
	for relative, identity := range s.dirs {
		dirs = append(dirs, [2]string{relative, identity})
	}
	sort.Slice(dirs, func(i, j int) bool { return dirs[i][0] < dirs[j][0] })
	payload := struct {
		Root, RootIdentity string
		Privacy            string
		Files              []fingerprintRecord
		Dirs               [][2]string
	}{s.root, s.rootIdentity, s.priv.Fingerprint(), files, dirs}
	data, _ := json.Marshal(payload)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

type Resolution struct {
	State      string
	Candidates []Candidate
}

type Candidate struct {
	Path     string
	Line     int
	Heading  string
	AnchorID string
	Private  bool
	Readable bool
}

func (s *snapshot) candidatesForPath(relative string) []*vaultFile {
	if found := s.byNorm[document.Key(relative)]; len(found) > 0 {
		return found
	}
	if path.Ext(relative) == "" {
		key := document.Key(relative)
		var found []*vaultFile
		for _, candidate := range []string{key + ".md", key + ".markdown"} {
			found = append(found, s.byNorm[candidate]...)
		}
		if len(found) > 0 {
			sortFiles(found)
			return found
		}
	}
	return nil
}

// Resolve applies the existing vault/index link rules (path candidates,
// extensionless Markdown fallback, wiki basename and alias fallback, heading
// anchor matching) against the complete scanned tree before privacy or
// selection filters are applied.
func (s *snapshot) Resolve(sourcePath, raw string, wiki bool) Resolution {
	parsed := vault.ResolveLocalTarget(sourcePath, raw, wiki)
	result := Resolution{State: "missing", Candidates: []Candidate{}}
	if parsed.Blocked {
		result.State = "blocked"
		return result
	}
	paths := parsed.Paths
	if parsed.RawTarget == "" {
		paths = []string{sourcePath}
	}
	var matched []*vaultFile
	for _, relative := range paths {
		if found := s.candidatesForPath(relative); len(found) > 0 {
			matched = found
			break
		}
	}
	if len(matched) == 0 && parsed.WikiBasenameFallback {
		key := baseKey(parsed.RawTarget)
		name := document.Key(parsed.RawTarget)
		seen := map[string]bool{}
		for _, file := range s.byBase[key] {
			if file.Kind == "note" && !seen[lowerPath(file.Path)] {
				seen[lowerPath(file.Path)] = true
				matched = append(matched, file)
			}
		}
		for _, file := range s.byAlias[name] {
			if file.Kind == "note" && !seen[lowerPath(file.Path)] {
				seen[lowerPath(file.Path)] = true
				matched = append(matched, file)
			}
		}
		sortFiles(matched)
	}
	switch len(matched) {
	case 0:
		return result
	case 1:
		result.State = "resolved"
	default:
		result.State = "ambiguous"
	}
	for _, file := range matched {
		result.Candidates = append(result.Candidates, Candidate{Path: file.Path, Private: file.Private, Readable: file.Readable})
	}
	if result.State != "resolved" || parsed.Anchor == "" {
		return result
	}
	candidate := matched[0]
	if candidate.Private || candidate.Kind != "note" || !candidate.Readable {
		return result
	}
	anchorKey := document.Anchor(parsed.Anchor)
	var options []Candidate
	for _, heading := range candidate.Parsed.Headings {
		if document.Anchor(heading.Title) == anchorKey {
			options = append(options, Candidate{Path: candidate.Path, Line: heading.Line, Heading: heading.Title,
				AnchorID: headingAnchorID(candidate, heading), Readable: true})
		}
	}
	if len(options) == 0 {
		result.State = "missing_anchor"
		result.Candidates = result.Candidates[:0]
		return result
	}
	if len(options) > 1 {
		result.State = "ambiguous"
		result.Candidates = options
		return result
	}
	result.Candidates = options
	return result
}

func headingIDs(headings []document.Heading) map[int]string {
	result := make(map[int]string, len(headings))
	used := map[string]int{}
	for _, heading := range headings {
		base := document.Anchor(heading.Title)
		if base == "" {
			base = "section"
		}
		id := base
		used[base]++
		if used[base] > 1 {
			for n := used[base]; ; n++ {
				candidateID := base + "-" + itoa(n)
				if _, exists := used[candidateID]; !exists {
					used[base] = n
					id = candidateID
					used[candidateID] = 1
					break
				}
			}
		}
		result[heading.Line] = id
	}
	return result
}

func headingAnchorID(file *vaultFile, target document.Heading) string {
	if id := headingIDs(file.Parsed.Headings)[target.Line]; id != "" {
		return id
	}
	return document.Anchor(target.Title)
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits [20]byte
	at := len(digits)
	for value > 0 {
		at--
		digits[at] = byte('0' + value%10)
		value /= 10
	}
	return string(digits[at:])
}

func (s *snapshot) openDir(relative string) (*platform.Directory, error) {
	root, err := platform.OpenDirectory(s.root)
	if err != nil {
		return nil, err
	}
	if root.Info.ID != s.rootIdentity {
		root.Close()
		return nil, platform.ErrBoundary
	}
	if relative == "" {
		return root, nil
	}
	if !vault.IndexPathAllowed(relative) {
		root.Close()
		return nil, platform.ErrBoundary
	}
	current := root
	partial := ""
	for _, segment := range strings.Split(relative, "/") {
		if partial == "" {
			partial = segment
		} else {
			partial += "/" + segment
		}
		expected := s.dirs[lowerPath(partial)]
		next, err := current.OpenChild(segment, expected)
		if err != nil {
			current.Close()
			return nil, err
		}
		current.Close()
		current = next
	}
	return current, nil
}

// readFile reads a relative file through pinned directory handles and verifies
// its identity and size against the snapshot. It never follows reparse points.
func (s *snapshot) readFile(ctx context.Context, relative string, maxBytes int64) ([]byte, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if !vault.IndexPathAllowed(relative) {
		return nil, "", platform.ErrBoundary
	}
	fileMeta, ok := s.files[lowerPath(relative)]
	if !ok {
		return nil, "", fs.ErrNotExist
	}
	parent := path.Dir(relative)
	if parent == "." {
		parent = ""
	}
	dir, err := s.openDir(parent)
	if err != nil {
		return nil, "", err
	}
	defer dir.Close()
	file, meta, err := dir.OpenFile(path.Base(relative))
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	if meta.Directory || meta.Links != 1 || meta.ID != fileMeta.Identity {
		return nil, "", platform.ErrBoundary
	}
	if meta.Size != fileMeta.Size || meta.Modified != fileMeta.Modified {
		return nil, "", ErrPlanStale
	}
	if meta.Size > maxBytes {
		return nil, "", vault.ErrExceeded
	}
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > maxBytes || int64(len(data)) != meta.Size {
		return nil, "", vault.ErrConflict
	}
	after, err := dir.Stat(path.Base(relative))
	if err != nil || after.ID != meta.ID || after.Size != meta.Size || after.Directory {
		return nil, "", vault.ErrConflict
	}
	rev := revisionOf(data)
	if fileMeta.Revision != "" && rev != fileMeta.Revision {
		return nil, "", ErrPlanStale
	}
	return data, rev, nil
}

type fileReadError struct {
	Path string
	Err  error
}

func (s *snapshot) checkIncomplete() error {
	if len(s.problems) == 0 {
		return nil
	}
	slices.SortFunc(s.problems, func(a, b scanProblem) int {
		if c := strings.Compare(a.Path, b.Path); c != 0 {
			return c
		}
		return strings.Compare(a.Reason, b.Reason)
	})
	first := s.problems[0]
	return errors.Join(ErrScanIncomplete, &scanIncompleteError{Problem: first})
}

type scanIncompleteError struct{ Problem scanProblem }

func (e *scanIncompleteError) Error() string {
	return "cannot verify " + e.Problem.Path + ": " + e.Problem.Reason
}

// listSelectionNodes returns every directory and Markdown note for the UI
// selection tree, in stable path order, without exposing note content.
func (s *snapshot) selectionNodes() []SelectionNode {
	nodes := make([]SelectionNode, 0, len(s.dirs)+len(s.list))
	dirList := make([]string, 0, len(s.dirs))
	for relative := range s.dirs {
		if relative != "" {
			dirList = append(dirList, relative)
		}
	}
	sort.Strings(dirList)
	for _, relative := range dirList {
		name := path.Base(relative)
		nodes = append(nodes, SelectionNode{Path: relative, Name: name, Kind: "directory", Private: s.priv.Covers(relative)})
	}
	for _, file := range s.list {
		if file.Kind != "note" {
			continue
		}
		nodes = append(nodes, SelectionNode{Path: file.Path, Name: path.Base(file.Path), Kind: "note", Private: file.Private})
	}
	return nodes
}

func (s *snapshot) noteSummary(file *vaultFile) DocumentSummary {
	return DocumentSummary{Path: file.Path, Title: file.Parsed.Title, Revision: file.Revision}
}
