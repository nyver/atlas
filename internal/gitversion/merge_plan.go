package gitversion

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"atlas/internal/platform"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

var (
	ErrMergeBlocked    = errors.New("merge plan is blocked")
	ErrMergeUnresolved = errors.New("merge has unresolved blocks")
	ErrBackup          = errors.New("merge backup verification failed")
	ErrMergeRecovery   = errors.New("interrupted merge requires reconciliation")
	ErrMergeUnsafe     = errors.New("merge state is uncertain")
)

const (
	maxMergeFiles      = 2000
	maxMergeTreeNodes  = 50000
	maxMergeTotalBytes = 32 << 20
)

type MergeSide struct {
	Exists bool   `json:"exists"`
	OID    string `json:"oid,omitempty"`
	Size   int64  `json:"size"`
	Binary bool   `json:"binary,omitempty"`
	Text   string `json:"text,omitempty"`
	Mode   string `json:"mode,omitempty"`
}

type MergeBlock struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // "lines" or "whole"
	Local     string `json:"local"`
	Remote    string `json:"remote"`
	Base      string `json:"base,omitempty"`
	StartLine int    `json:"startLine"`
	Choice    string `json:"choice"` // "", "local" or "remote"
}

type MergeFile struct {
	ID           string       `json:"id"`
	Path         string       `json:"path"`
	Status       string       `json:"status"`
	Kind         string       `json:"kind"` // "text" or "whole"
	Local        MergeSide    `json:"local"`
	Remote       MergeSide    `json:"remote"`
	Blocks       []MergeBlock `json:"blocks"`
	Result       string       `json:"result"`
	ResultExists bool         `json:"resultExists"`
	ResultKnown  bool         `json:"resultKnown"`
	ResultBinary bool         `json:"resultBinary,omitempty"`
	Resolved     bool         `json:"resolved"`
	Unresolved   int          `json:"unresolved"`
}

type MergePlan struct {
	ID          string      `json:"id"`
	Branch      string      `json:"branch"`
	Remote      string      `json:"remote"`
	Target      string      `json:"target"`
	LocalOID    string      `json:"localOid"`
	RemoteOID   string      `json:"remoteOid"`
	BaseOID     string      `json:"baseOid"`
	Files       []MergeFile `json:"files"`
	Unresolved  int         `json:"unresolved"`
	Generation  int         `json:"generation"`
	Blocked     bool        `json:"blocked"`
	BlockReason string      `json:"blockReason,omitempty"`
	Truncated   bool        `json:"truncated"`
	Message     string      `json:"message"`
}

type planBlob struct {
	exists bool
	mode   string
	oid    string
	raw    []byte
	text   bool
}

type mergeBlockState struct {
	MergeBlock
	localLines, remoteLines [][]byte
}

type mergeFileState struct {
	id         string
	path       string
	status     string
	kind       string
	base       planBlob
	local      planBlob
	remote     planBlob
	resultMode string
	blocks     []*mergeBlockState
	whole      bool
	hasPieces  bool
	pieces     []textPiece
	cblocks    []conflictBlock
	choices    []string
	autoResult planBlob
	resultSet  bool
	view       MergeFile
}

type mergePlan struct {
	MergePlan
	dest        destination
	rootID      string
	gitID       string
	indexTree   string
	localTree   string
	remoteTree  string
	files       []*mergeFileState
	byID        map[string]*mergeFileState
	checksums   map[string]string
	cancelled   bool
	opID        string
	resultTree  string
	resultFiles map[string]planBlob
	message     string
}

type treeEntry struct {
	mode, typ, oid, path string
}

func entryEqual(a treeEntry, aok bool, b treeEntry, bok bool) bool {
	if aok != bok {
		return false
	}
	if !aok {
		return true
	}
	return a.oid == b.oid && a.mode == b.mode
}

func blobFromEntry(ctx context.Context, r *Repository, entry treeEntry, cache map[string]planBlob) (planBlob, error) {
	if raw, ok := cache[entry.oid]; ok {
		return raw, nil
	}
	raw, err := r.run(ctx, MaxDiff, "cat-file", "blob", entry.oid)
	if err != nil {
		return planBlob{}, err
	}
	blob := planBlob{exists: true, mode: entry.mode, oid: entry.oid, raw: raw, text: displayText(raw)}
	cache[entry.oid] = blob
	return blob, nil
}

func (r *Repository) listTree(ctx context.Context, commit string) (map[string]treeEntry, bool, error) {
	raw, err := r.run(ctx, 16<<20, "ls-tree", "-r", "-z", "--full-tree", commit)
	if errors.Is(err, vault.ErrExceeded) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	entries := make(map[string]treeEntry)
	for _, record := range strings.Split(string(raw), "\x00") {
		if record == "" {
			continue
		}
		header, name, ok := strings.Cut(record, "\t")
		fields := strings.Fields(header)
		if !ok || len(fields) != 3 || !oid(fields[2]) || !utf8.ValidString(name) {
			return nil, false, ErrRepository
		}
		if len(entries) >= maxMergeTreeNodes {
			return nil, true, nil
		}
		entries[name] = treeEntry{mode: fields[0], typ: fields[1], oid: fields[2], path: name}
	}
	return entries, false, nil
}

type mergeBuild struct {
	files     []*mergeFileState
	blocked   string
	truncated bool
}

func sortedAffectedPaths(base, local, remote map[string]treeEntry) []string {
	seen := make(map[string]struct{}, len(base)+len(local)+len(remote))
	for _, tree := range []map[string]treeEntry{base, local, remote} {
		for name := range tree {
			seen[name] = struct{}{}
		}
	}
	paths := make([]string, 0, len(seen))
	for name := range seen {
		b, bok := base[name]
		l, lok := local[name]
		rm, rok := remote[name]
		if entryEqual(b, bok, l, lok) && entryEqual(b, bok, rm, rok) {
			continue
		}
		paths = append(paths, name)
	}
	slices.Sort(paths)
	return paths
}

func pathProblems(paths []string, base, local, remote map[string]treeEntry) string {
	lower := make(map[string]string, len(paths))
	for _, name := range paths {
		if !safePath(name) || !vault.GitPathAllowed(name) || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
			return "Путь недопустим для безопасного слияния: " + safeLabel(name)
		}
		key := strings.ToLower(name)
		if previous, exists := lower[key]; exists && previous != name {
			return "Коллизия имён без учёта регистра: " + safeLabel(previous) + " и " + safeLabel(name)
		}
		lower[key] = name
	}
	sorted := slices.Clone(paths)
	sort.Slice(sorted, func(i, j int) bool { return strings.ToLower(sorted[i]) < strings.ToLower(sorted[j]) })
	for i := 0; i+1 < len(sorted); i++ {
		prefix := strings.ToLower(sorted[i]) + "/"
		if strings.HasPrefix(strings.ToLower(sorted[i+1]), prefix) {
			return "Конфликт файла и каталога: " + safeLabel(sorted[i]) + " и " + safeLabel(sorted[i+1])
		}
	}
	for _, name := range paths {
		for side, tree := range map[string]map[string]treeEntry{"base": base, "local": local, "remote": remote} {
			entry, ok := tree[name]
			if !ok {
				continue
			}
			_ = side
			if entry.typ != "blob" || !regularMode(entry.mode) {
				return "Неподдерживаемый тип или режим объекта: " + safeLabel(name)
			}
		}
	}
	return ""
}

func safeLabel(name string) string {
	if utf8.ValidString(name) && len(name) <= 240 && !strings.ContainsAny(name, "\r\n\x00") {
		return name
	}
	if len(name) > 240 {
		runes := []rune(strings.ToValidUTF8(name, "?"))
		if len(runes) > 80 {
			name = string(runes[:80]) + "…"
		}
		return name
	}
	return strings.ToValidUTF8(name, "?")
}

func renameAmbiguity(base, local, remote map[string]treeEntry) string {
	check := func(side, other map[string]treeEntry) string {
		for oldPath, oldEntry := range base {
			if _, ok := side[oldPath]; ok || oldEntry.typ != "blob" {
				continue
			}
			for newPath, newEntry := range side {
				if _, inBase := base[newPath]; inBase {
					continue
				}
				if newEntry.oid != oldEntry.oid {
					continue
				}
				otherOld, otherHasOld := other[oldPath]
				_, otherHasNew := other[newPath]
				if (otherHasOld && !entryEqual(oldEntry, true, otherOld, true)) || otherHasNew {
					return "Неоднозначное переименование: " + safeLabel(oldPath) + " → " + safeLabel(newPath)
				}
			}
		}
		return ""
	}
	if reason := check(local, remote); reason != "" {
		return reason
	}
	return check(remote, local)
}

func (r *Repository) checkAttributes(ctx context.Context, treeish string, paths []string) (string, error) {
	if len(paths) == 0 {
		return "", nil
	}
	var input strings.Builder
	for _, name := range paths {
		input.WriteString(name)
		input.WriteByte(0)
	}
	raw, err := r.command(ctx, false, MaxDiff, []byte(input.String()), "check-attr", "--source="+treeish,
		"--stdin", "-z", "filter", "working-tree-encoding", "eol", "text", "crlf")
	if err != nil {
		return "", err
	}
	fields := strings.Split(string(raw), "\x00")
	for i := 0; i+2 < len(fields); i += 3 {
		name, attr, value := fields[i], fields[i+1], fields[i+2]
		if value == "unspecified" || value == "unset" || value == "" {
			continue
		}
		return "Неподдерживаемый драйвер или атрибут " + attr + " для " + safeLabel(name), nil
	}
	return "", nil
}

func (r *Repository) checkWorktreeTargets(ctx context.Context, paths []string, local map[string]treeEntry) string {
	root, err := r.openRoot()
	if err != nil {
		return "Рабочая папка недоступна."
	}
	defer root.Close()
	for _, name := range paths {
		if ctx.Err() != nil {
			return ""
		}
		parent := path.Dir(name)
		base := path.Base(name)
		current := root
		var opened []*platform.Directory
		missingParent := false
		if parent != "." {
			for _, part := range strings.Split(parent, "/") {
				info, statErr := current.Stat(part)
				if errors.Is(statErr, fs.ErrNotExist) {
					missingParent = true
					break
				}
				if statErr != nil || !info.Directory {
					for _, dir := range opened {
						dir.Close()
					}
					return "Родительский путь занят файлом или недоступен: " + safeLabel(name)
				}
				child, childErr := current.OpenChild(part, info.ID)
				if childErr != nil {
					for _, dir := range opened {
						dir.Close()
					}
					return "Родительский путь недоступен: " + safeLabel(name)
				}
				opened = append(opened, child)
				current = child
			}
		}
		var exists, isDir bool
		if !missingParent {
			info, statErr := current.Stat(base)
			if statErr == nil {
				exists, isDir = true, info.Directory
			} else if !errors.Is(statErr, fs.ErrNotExist) {
				for _, dir := range opened {
					dir.Close()
				}
				return "Не удалось проверить путь в рабочей папке: " + safeLabel(name)
			}
		}
		for _, dir := range opened {
			dir.Close()
		}
		_, inHead := local[name]
		if !inHead && exists {
			if isDir {
				return "Путь занят каталогом в рабочей папке: " + safeLabel(name)
			}
			return "Путь занят неотслеживаемым объектом: " + safeLabel(name)
		}
		if inHead && !exists {
			return "Отслеживаемый файл отсутствует: " + safeLabel(name)
		}
		if inHead && isDir {
			return "Вместо файла найден каталог: " + safeLabel(name)
		}
	}
	return ""
}

func sideView(blob planBlob) MergeSide {
	if !blob.exists {
		return MergeSide{Exists: false}
	}
	side := MergeSide{Exists: true, OID: blob.oid, Size: int64(len(blob.raw)), Binary: !blob.text, Mode: blob.mode}
	if blob.text {
		side.Text = string(blob.raw)
	}
	return side
}

func (f *mergeFileState) updateView() {
	view := MergeFile{
		ID: f.id, Path: f.path, Status: f.status, Kind: f.kind,
		Local: sideView(f.local), Remote: sideView(f.remote),
		Blocks: make([]MergeBlock, 0, len(f.blocks)),
	}
	for _, block := range f.blocks {
		view.Blocks = append(view.Blocks, block.MergeBlock)
	}
	result, resolved := f.result()
	if f.whole && !resolved {
		view.ResultKnown = false
		view.ResultExists = false
		view.Result = ""
	} else {
		view.ResultKnown = resolved
		view.ResultExists = result.exists
		view.ResultBinary = result.exists && !result.text
		if result.exists && result.text {
			view.Result = string(result.raw)
		} else if result.exists && !result.text {
			view.Result = ""
		}
	}
	view.Unresolved = 0
	for _, block := range f.blocks {
		if block.Choice == "" {
			view.Unresolved++
		}
	}
	view.Resolved = view.Unresolved == 0
	f.view = view
}

func (f *mergeFileState) result() (planBlob, bool) {
	if f.resultSet {
		return f.autoResult, true
	}
	if f.whole {
		if len(f.blocks) == 0 {
			return planBlob{}, false
		}
		switch f.blocks[0].Choice {
		case "local":
			return f.local, true
		case "remote":
			return f.remote, true
		default:
			return planBlob{}, false
		}
	}
	if !f.hasPieces {
		return planBlob{}, false
	}
	raw, unresolved := renderPieces(f.pieces, f.cblocks, f.choices)
	blob := planBlob{exists: true, mode: f.resultMode, raw: raw, text: true}
	return blob, unresolved == 0
}

func (r *Repository) buildMergePlan(ctx context.Context, plan *mergePlan, baseOID string) (string, bool, error) {
	baseTree, baseTruncated, err := r.listTree(ctx, baseOID)
	if err != nil {
		return "", false, err
	}
	localTree, localTruncated, err := r.listTree(ctx, plan.LocalOID)
	if err != nil {
		return "", false, err
	}
	remoteTree, remoteTruncated, err := r.listTree(ctx, plan.RemoteOID)
	if err != nil {
		return "", false, err
	}
	if baseTruncated || localTruncated || remoteTruncated {
		return "Дерево репозитория превышает допустимый лимит объектов.", true, nil
	}
	paths := sortedAffectedPaths(baseTree, localTree, remoteTree)
	if len(paths) == 0 {
		return "Расхождение не содержит изменяемых файлов.", false, nil
	}
	if reason := pathProblems(paths, baseTree, localTree, remoteTree); reason != "" {
		return reason, false, nil
	}
	if reason := renameAmbiguity(baseTree, localTree, remoteTree); reason != "" {
		return reason, false, nil
	}
	if reason, err := r.checkAttributes(ctx, plan.LocalOID, paths); err != nil {
		return "", false, err
	} else if reason != "" {
		return reason, false, nil
	}
	if reason, err := r.checkAttributes(ctx, plan.RemoteOID, paths); err != nil {
		return "", false, err
	} else if reason != "" {
		return reason, false, nil
	}
	if reason := r.checkWorktreeTargets(ctx, paths, localTree); reason != "" {
		return reason, false, nil
	}

	plan.byID = make(map[string]*mergeFileState, len(paths))
	cache := make(map[string]planBlob)
	totalBytes := 0
	truncated := false
	blockReason := ""
	for index, name := range paths {
		if err := ctx.Err(); err != nil {
			return "", false, err
		}
		if len(plan.files) >= maxMergeFiles {
			truncated = true
			blockReason = "Количество файлов расхождения превышает лимит."
			break
		}
		baseEntry, hasBase := baseTree[name]
		localEntry, hasLocal := localTree[name]
		remoteEntry, hasRemote := remoteTree[name]
		var baseBlob, localBlob, remoteBlob planBlob
		var blobErr error
		if hasBase {
			baseBlob, blobErr = blobFromEntry(ctx, r, baseEntry, cache)
		}
		if blobErr == nil && hasLocal {
			localBlob, blobErr = blobFromEntry(ctx, r, localEntry, cache)
		}
		if blobErr == nil && hasRemote {
			remoteBlob, blobErr = blobFromEntry(ctx, r, remoteEntry, cache)
		}
		if errors.Is(blobErr, vault.ErrExceeded) {
			truncated = true
			blockReason = "Файл превышает лимит содержимого: " + safeLabel(name)
			break
		}
		if blobErr != nil {
			return "", false, blobErr
		}
		totalBytes += len(baseBlob.raw) + len(localBlob.raw) + len(remoteBlob.raw)
		if totalBytes > maxMergeTotalBytes {
			truncated = true
			blockReason = "Объём содержимого для слияния превышает лимит."
			break
		}
		file := &mergeFileState{
			id: "f" + strconvItoa(index+1), path: name, base: baseBlob, local: localBlob, remote: remoteBlob,
		}
		bothSame := hasLocal && hasRemote && entryEqual(localEntry, true, remoteEntry, true)
		localIsBase := entryEqual(localEntry, hasLocal, baseEntry, hasBase) || (!hasLocal && !hasBase)
		remoteIsBase := entryEqual(remoteEntry, hasRemote, baseEntry, hasBase) || (!hasRemote && !hasBase)
		switch {
		case bothSame:
			file.status = "modified"
			if !hasBase {
				file.status = "added"
			}
			file.kind = "text"
			if !localBlob.text {
				file.kind = "whole"
			}
			file.autoResult = localBlob
			file.resultSet = true
		case localIsBase:
			file.kind = "whole"
			file.status = "modified"
			if !hasRemote {
				file.status = "deleted"
			} else if !hasLocal {
				file.status = "added"
			}
			file.autoResult = remoteBlob
			file.resultSet = true
		case remoteIsBase:
			file.kind = "whole"
			file.status = "modified"
			if !hasLocal {
				file.status = "deleted"
			} else if !hasRemote {
				file.status = "added"
			}
			file.autoResult = localBlob
			file.resultSet = true
		default:
			// Both sides changed the path differently.
			if !hasLocal || !hasRemote {
				file.kind = "whole"
				file.whole = true
				if !hasLocal {
					file.status = "delete-modify"
				} else {
					file.status = "modify-delete"
				}
				file.blocks = append(file.blocks, &mergeBlockState{MergeBlock: MergeBlock{
					ID: "b1", Kind: "whole", Local: sideText(localBlob), Remote: sideText(remoteBlob), Base: sideText(baseBlob),
				}})
			} else if hasLocal && hasRemote && localBlob.mode != remoteBlob.mode {
				return "Неподдерживаемое изменение режима файла: " + safeLabel(name), false, nil
			} else if !hasBase {
				file.kind = "whole"
				file.whole = true
				file.status = "add-add"
				file.blocks = append(file.blocks, &mergeBlockState{MergeBlock: MergeBlock{
					ID: "b1", Kind: "whole", Local: sideText(localBlob), Remote: sideText(remoteBlob),
				}})
			} else if !baseBlob.text || !localBlob.text || !remoteBlob.text {
				file.kind = "whole"
				file.whole = true
				file.status = "binary"
				file.blocks = append(file.blocks, &mergeBlockState{MergeBlock: MergeBlock{
					ID: "b1", Kind: "whole", Local: sideText(localBlob), Remote: sideText(remoteBlob),
				}})
			} else {
				file.kind = "text"
				file.status = "modified"
				file.resultMode = localBlob.mode
				pieces, blocks := mergeLines(splitLines(baseBlob.raw), splitLines(localBlob.raw), splitLines(remoteBlob.raw))
				file.hasPieces = true
				file.pieces = pieces
				file.cblocks = blocks
				file.choices = make([]string, len(blocks))
				for i, block := range blocks {
					file.blocks = append(file.blocks, &mergeBlockState{
						MergeBlock: MergeBlock{
							ID: "b" + strconvItoa(i+1), Kind: "lines",
							Local: joinLines(block.localLines), Remote: joinLines(block.remoteLines), Base: joinLines(block.baseLines),
							StartLine: block.startLine + 1,
						},
						localLines: block.localLines, remoteLines: block.remoteLines,
					})
				}
			}
		}
		file.updateView()
		plan.files = append(plan.files, file)
		plan.byID[file.id] = file
	}
	plan.Truncated = truncated
	if truncated {
		return blockReason, true, nil
	}
	if len(plan.files) == 0 {
		return "Нет файлов для слияния.", false, nil
	}
	return blockReason, false, nil
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	pos := len(digits)
	for n > 0 {
		pos--
		digits[pos] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[pos:])
}

func sideText(blob planBlob) string {
	if !blob.exists || !blob.text {
		return ""
	}
	return string(blob.raw)
}

func joinLines(lines [][]byte) string {
	return string(bytes.Join(lines, nil))
}

func (p *mergePlan) dto() MergePlan {
	out := p.MergePlan
	out.Files = make([]MergeFile, 0, len(p.files))
	out.Unresolved = 0
	for _, file := range p.files {
		file.updateView()
		out.Files = append(out.Files, file.view)
		out.Unresolved += file.view.Unresolved
	}
	p.MergePlan = out
	return out
}

func (r *Repository) PrepareMerge(ctx context.Context, check DraftCheck) (MergePlan, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return MergePlan{}, err
	}
	settings, err := r.Settings()
	if err != nil || !settings.Remote {
		if err == nil {
			err = ErrRemote
		}
		return MergePlan{}, err
	}
	if check == nil {
		check = func([]string) error { return nil }
	}
	state, err := r.readStatus(ctx)
	if err != nil {
		return MergePlan{}, err
	}
	if state.Branch == "" {
		return MergePlan{}, ErrDetached
	}
	if state.Head == "" || state.Upstream == "" {
		return MergePlan{}, ErrUpstream
	}
	if state.Busy || len(state.Changes) != 0 {
		return MergePlan{}, ErrDirty
	}
	if err := check(nil); err != nil {
		return MergePlan{}, err
	}
	if state.Ahead <= 0 || state.Behind <= 0 {
		return MergePlan{}, ErrStale
	}
	target, err := r.destination(ctx, state, "pull")
	if err != nil {
		return MergePlan{}, err
	}
	if target.oid == "" {
		return MergePlan{}, ErrUpstream
	}
	indexTree, err := r.tree(ctx)
	if err != nil {
		return MergePlan{}, err
	}
	plan := &mergePlan{
		MergePlan: MergePlan{
			ID: uuid.NewString(), Branch: state.Branch, Remote: target.remote, Target: target.ref,
			LocalOID: state.Head, RemoteOID: target.oid, Files: []MergeFile{},
			Message: mergeMessage(state.Branch, target.remote, target.tracking),
		},
		dest: target, indexTree: indexTree, rootID: r.rootID, gitID: settings.gitID,
		byID: map[string]*mergeFileState{}, checksums: map[string]string{},
	}
	rawBase, baseErr := r.run(ctx, 16<<10, "merge-base", "--all", state.Head, target.oid)
	bases := strings.Fields(string(rawBase))
	if baseErr != nil || len(bases) != 1 || !oid(bases[0]) {
		plan.Blocked = true
		plan.BlockReason = "Не удалось определить единственного общего предка для слияния."
		r.merge = plan
		return plan.dto(), nil
	}
	plan.BaseOID = bases[0]
	reason, truncated, err := r.buildMergePlan(ctx, plan, plan.BaseOID)
	if err != nil {
		return MergePlan{}, err
	}
	if reason != "" {
		plan.Blocked = true
		plan.BlockReason = reason
	}
	plan.Truncated = plan.Truncated || truncated
	if !plan.Blocked {
		paths := make([]string, 0, len(plan.files))
		for _, file := range plan.files {
			paths = append(paths, file.path)
		}
		checksums, err := r.fingerprint(ctx, paths)
		if err != nil {
			return MergePlan{}, err
		}
		plan.checksums = checksums
	}
	r.merge = plan
	return plan.dto(), nil
}

func (r *Repository) SelectMergeBlock(ctx context.Context, planID, fileID, blockID, side string) (MergePlan, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return MergePlan{}, err
	}
	plan := r.merge
	if plan == nil || plan.ID != planID || plan.cancelled {
		return MergePlan{}, ErrStale
	}
	if side != "local" && side != "remote" {
		return MergePlan{}, vault.ErrOperation
	}
	file := plan.byID[fileID]
	if file == nil {
		return MergePlan{}, ErrStale
	}
	var target *mergeBlockState
	for _, block := range file.blocks {
		if block.ID == blockID {
			target = block
			break
		}
	}
	if target == nil {
		return MergePlan{}, ErrStale
	}
	if target.Choice != side {
		target.Choice = side
		if !file.whole {
			for i, block := range file.blocks {
				if block == target {
					if i < len(file.choices) {
						file.choices[i] = side
					}
					break
				}
			}
		}
		plan.Generation++
	}
	return plan.dto(), nil
}

func (r *Repository) CancelMerge(planID string) error {
	if r.merge == nil || r.merge.ID != planID {
		return ErrStale
	}
	r.merge.cancelled = true
	r.merge = nil
	return nil
}
