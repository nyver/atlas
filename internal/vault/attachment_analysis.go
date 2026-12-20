package vault

import (
	"context"
	"errors"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	documents "atlas/internal/document"
	"atlas/internal/platform"
)

const maxAttachmentScanFiles = 100000

type OpenNoteBuffer struct {
	TabID        string `json:"tabId,omitempty"`
	FileID       string `json:"fileId"`
	BaseRevision string `json:"baseRevision,omitempty"`
	EditSeq      int    `json:"editSeq,omitempty"`
	Text         string `json:"text"`
}

type AttachmentUsage struct {
	Target             string   `json:"target"`
	ExpectedPath       string   `json:"expectedPath,omitempty"`
	SourcePath         string   `json:"sourcePath"`
	SourceRevision     string   `json:"sourceRevision"`
	BufferBaseRevision string   `json:"bufferBaseRevision,omitempty"`
	SourceKind         string   `json:"sourceKind"`
	Unsaved            bool     `json:"unsaved"`
	TabID              string   `json:"tabId,omitempty"`
	EditSeq            int      `json:"editSeq,omitempty"`
	Line               int      `json:"line"`
	Raw                string   `json:"raw"`
	Label              string   `json:"label,omitempty"`
	Wiki               bool     `json:"wiki"`
	Relation           string   `json:"relation"`
	State              string   `json:"state"`
	Candidates         []string `json:"candidates,omitempty"`
}

type AttachmentFile struct {
	Path      string            `json:"path"`
	Kind      string            `json:"kind"`
	Revision  string            `json:"revision"`
	Used      bool              `json:"used"`
	Unused    bool              `json:"unused"`
	Ambiguous bool              `json:"ambiguous,omitempty"`
	Usages    []AttachmentUsage `json:"usages"`
}

type MissingAttachment struct {
	ExpectedPath string            `json:"expectedPath"`
	Usages       []AttachmentUsage `json:"usages"`
}

type AttachmentSkip struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type AttachmentAnalysisResult struct {
	Generated    bool                `json:"generated"`
	Partial      bool                `json:"partial"`
	Folders      []string            `json:"folders"`
	Files        []AttachmentFile    `json:"files"`
	Missing      []MissingAttachment `json:"missing"`
	Blocked      []AttachmentUsage   `json:"blocked"`
	References   []AttachmentUsage   `json:"-"`
	Skipped      []AttachmentSkip    `json:"skipped"`
	ScannedNotes int                 `json:"scannedNotes"`
	ScannedFiles int                 `json:"scannedFiles"`
	Buffers      int                 `json:"buffers"`
}

type AttachmentScanProgress struct {
	Phase        string `json:"phase"`
	ScannedNotes int    `json:"scannedNotes"`
	ScannedFiles int    `json:"scannedFiles"`
	TotalFiles   int    `json:"totalFiles"`
	Buffers      int    `json:"buffers"`
}

type AttachmentAnalysisInput struct {
	Buffers        []OpenNoteBuffer `json:"buffers,omitempty"`
	ReferenceRoots []string         `json:"-"`
}

type scannedObject struct {
	relative string
	info     platform.Info
	note     bool
	source   bool
}

type noteSnapshot struct {
	snapshot documents.Snapshot
	unsaved  bool
	buffer   OpenNoteBuffer
	revision string
	aliases  map[string]bool
}

type attachmentLinkResolution struct {
	state      string
	path       string
	target     string
	expected   string
	candidates []string
	attachment bool
}

func isSourceFormat(relative string) bool {
	switch strings.ToLower(path.Ext(relative)) {
	case ".mmd", ".mermaid", ".puml", ".plantuml", ".base":
		return true
	}
	return false
}

func isNoteFormat(relative string) bool {
	switch strings.ToLower(path.Ext(relative)) {
	case ".md", ".markdown":
		return true
	}
	return false
}

func attachmentFileKind(relative string) string {
	switch strings.ToLower(path.Ext(relative)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg":
		return "image"
	}
	return "attachment"
}

func (w *Workspace) attachmentFolders() ([]string, error) {
	settings, err := ReadAttachmentSettings(w.DataDir)
	if err != nil {
		return nil, err
	}
	folders := make([]string, 0, len(settings.Folders)+1)
	seen := map[string]bool{}
	add := func(folder string) {
		if !AttachmentFolderValid(folder) {
			return
		}
		key := strings.ToLower(folder)
		if seen[key] {
			return
		}
		seen[key] = true
		folders = append(folders, folder)
	}
	add(Attachments)
	add(settings.Folder)
	for _, folder := range settings.Folders {
		add(folder)
	}
	return folders, nil
}

func underAttachmentFolder(relative string, folders []string) bool {
	key := strings.ToLower(relative)
	for _, folder := range folders {
		prefix := strings.ToLower(strings.TrimRight(folder, "/")) + "/"
		if strings.HasPrefix(key, prefix) {
			return true
		}
	}
	return false
}

func scanReason(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission), errors.Is(err, platform.ErrBoundary):
		if errors.Is(err, platform.ErrBoundary) {
			return "boundary"
		}
		return "access"
	case errors.Is(err, ErrExceeded):
		return "limit"
	case errors.Is(err, ErrConflict):
		return "conflict"
	case errors.Is(err, ErrUnsupported):
		return "unsupported"
	case errors.Is(err, fs.ErrNotExist):
		return "missing"
	default:
		return "unavailable"
	}
}

type AttachmentScanPlan struct {
	source         IndexSource
	folders        []string
	buffers        map[string]resolvedOpenBuffer
	referenceRoots []string
}

type resolvedOpenBuffer struct {
	path   string
	buffer OpenNoteBuffer
}

func (p AttachmentScanPlan) walkAttachmentObjects(ctx context.Context, result *AttachmentAnalysisResult, progress func(AttachmentScanProgress)) (map[string]scannedObject, error) {
	root, err := p.source.directory(".")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	objects := map[string]scannedObject{}
	var walk func(*platform.Directory, string) error
	walk = func(dir *platform.Directory, relative string) error {
		entries, err := dir.Entries()
		if err != nil {
			result.Skipped = append(result.Skipped, AttachmentSkip{Path: relative, Reason: scanReason(err)})
			result.Partial = true
			return nil
		}
		sort.Slice(entries, func(i, j int) bool {
			return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
		})
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !allowedName(entry.Name()) {
				continue
			}
			child := path.Join(relative, entry.Name())
			info, statErr := dir.Stat(entry.Name())
			if statErr != nil {
				if errors.Is(statErr, platform.ErrBoundary) {
					continue
				}
				reason := scanReason(statErr)
				if reason != "boundary" {
					result.Skipped = append(result.Skipped, AttachmentSkip{Path: child, Reason: reason})
					result.Partial = true
				}
				continue
			}
			if info.Directory {
				childDir, openErr := dir.OpenChild(entry.Name(), info.ID)
				if openErr != nil {
					if !errors.Is(openErr, platform.ErrBoundary) {
						result.Skipped = append(result.Skipped, AttachmentSkip{Path: child, Reason: scanReason(openErr)})
						result.Partial = true
					}
					continue
				}
				err = walk(childDir, child)
				childDir.Close()
				if err != nil {
					return err
				}
				continue
			}
			if len(objects) >= maxAttachmentScanFiles {
				result.Skipped = append(result.Skipped, AttachmentSkip{Path: child, Reason: "limit"})
				result.Partial = true
				continue
			}
			kind := strings.ToLower(path.Ext(child))
			obj := scannedObject{relative: child, info: info, note: kind == ".md" || kind == ".markdown", source: isSourceFormat(child)}
			objects[strings.ToLower(child)] = obj
			result.ScannedFiles++
			if progress != nil && result.ScannedFiles%100 == 0 {
				progress(AttachmentScanProgress{Phase: "walking", ScannedFiles: result.ScannedFiles, TotalFiles: result.ScannedFiles})
			}
		}
		return nil
	}
	if err := walk(root, "."); err != nil {
		return nil, err
	}
	return objects, nil
}

func validateOpenBuffers(w *Workspace, buffers []OpenNoteBuffer) (map[string]resolvedOpenBuffer, error) {
	valid := map[string]resolvedOpenBuffer{}
	if len(buffers) > 200 {
		return nil, ErrExceeded
	}
	for _, buffer := range buffers {
		node, err := w.node(buffer.FileID)
		if err != nil || node.Kind != "note" {
			return nil, ErrOperation
		}
		if buffer.BaseRevision != "" && !validRevision(buffer.BaseRevision) {
			return nil, ErrOperation
		}
		if len(buffer.Text) > MaxText || !utf8.ValidString(buffer.Text) {
			return nil, ErrExceeded
		}
		key := strings.ToLower(node.Path)
		if _, duplicate := valid[key]; duplicate {
			return nil, ErrOperation
		}
		valid[key] = resolvedOpenBuffer{path: node.Path, buffer: buffer}
	}
	return valid, nil
}

// PrepareAttachmentScan validates open buffers against the session registry and
// captures the configuration needed for an independent background traversal.
// It must be called while the Workspace is serialized by its owner.
func (w *Workspace) PrepareAttachmentScan(input AttachmentAnalysisInput) (AttachmentScanPlan, error) {
	folders, err := w.attachmentFolders()
	if err != nil {
		return AttachmentScanPlan{}, err
	}
	buffers, err := validateOpenBuffers(w, input.Buffers)
	if err != nil {
		return AttachmentScanPlan{}, err
	}
	return AttachmentScanPlan{source: w.IndexSource(), folders: folders, buffers: buffers,
		referenceRoots: append([]string(nil), input.ReferenceRoots...)}, nil
}

// AnalyzeAttachments performs one cancellable, verified traversal of the vault
// and resolves all local links in saved Markdown notes and supplied open note
// buffers without consulting the full-text index.
func (w *Workspace) AnalyzeAttachments(ctx context.Context, input AttachmentAnalysisInput, progress func(AttachmentScanProgress)) (AttachmentAnalysisResult, error) {
	plan, err := w.PrepareAttachmentScan(input)
	if err != nil {
		return AttachmentAnalysisResult{}, err
	}
	return plan.Run(ctx, progress)
}

// Run scans an already prepared plan without touching mutable Workspace state.
func (p AttachmentScanPlan) Run(ctx context.Context, progress func(AttachmentScanProgress)) (AttachmentAnalysisResult, error) {
	if err := ctx.Err(); err != nil {
		return AttachmentAnalysisResult{}, err
	}
	folders := p.folders
	buffers := p.buffers
	result := AttachmentAnalysisResult{Folders: folders, Files: []AttachmentFile{}, Missing: []MissingAttachment{},
		Blocked: []AttachmentUsage{}, References: []AttachmentUsage{}, Skipped: []AttachmentSkip{}}
	referenceRoots := p.referenceRoots
	matchesReferenceRoot := func(candidate string) bool {
		if len(referenceRoots) == 0 {
			return true
		}
		key := strings.ToLower(path.Clean(candidate))
		for _, root := range referenceRoots {
			prefix := strings.ToLower(strings.TrimRight(path.Clean(root), "/"))
			if key == prefix || strings.HasPrefix(key, prefix+"/") {
				return true
			}
		}
		return false
	}
	referenceKeys := map[string]bool{}
	objects, err := p.walkAttachmentObjects(ctx, &result, func(value AttachmentScanProgress) {
		if progress != nil {
			progress(value)
		}
	})
	if err != nil {
		return AttachmentAnalysisResult{}, err
	}
	source := p.source
	notesByPath := map[string][]noteSnapshot{}
	notesByBase := map[string][]string{}
	aliases := map[string][]string{}
	notePaths := make([]string, 0)
	for key, object := range objects {
		if object.note {
			notePaths = append(notePaths, object.relative)
			_ = key
		}
	}
	sort.Slice(notePaths, func(i, j int) bool { return strings.ToLower(notePaths[i]) < strings.ToLower(notePaths[j]) })
	for _, relative := range notePaths {
		if err := ctx.Err(); err != nil {
			return AttachmentAnalysisResult{}, err
		}
		snapshot, readErr := source.Read(ctx, relative)
		if readErr != nil {
			reason := scanReason(readErr)
			if reason != "unsupported" || !errors.Is(readErr, ErrUnsupported) {
				result.Skipped = append(result.Skipped, AttachmentSkip{Path: relative, Reason: reason})
			}
			if !errors.Is(readErr, platform.ErrBoundary) {
				result.Partial = true
			}
			// Even an unreadable note may have an open modified buffer with
			// links; the buffer is processed below.
		} else {
			entry := noteSnapshot{snapshot: snapshot, revision: snapshot.Revision}
			notesByPath[strings.ToLower(relative)] = append(notesByPath[strings.ToLower(relative)], entry)
			base := baseNameKey(relative)
			notesByBase[base] = appendUnique(notesByBase[base], relative)
			for _, alias := range snapshot.Meta.Aliases {
				key := documents.Key(alias)
				if key != "" {
					aliases[key] = appendUnique(aliases[key], relative)
				}
			}
			result.ScannedNotes++
		}
		if key := strings.ToLower(relative); buffers[key].buffer.FileID != "" {
			resolved := buffers[key]
			buffer := resolved.buffer
			bufferPath := resolved.path
			doc := documents.Parse(bufferPath, "md", []byte(buffer.Text))
			entry := noteSnapshot{snapshot: doc, unsaved: true, buffer: buffer, revision: revision([]byte(buffer.Text))}
			notesByPath[key] = append(notesByPath[key], entry)
			base := baseNameKey(bufferPath)
			notesByBase[base] = appendUnique(notesByBase[base], bufferPath)
			for _, alias := range doc.Meta.Aliases {
				aliasKey := documents.Key(alias)
				if aliasKey != "" {
					aliases[aliasKey] = appendUnique(aliases[aliasKey], bufferPath)
				}
			}
			result.Buffers++
		}
		if progress != nil {
			progress(AttachmentScanProgress{Phase: "reading", ScannedNotes: result.ScannedNotes,
				ScannedFiles: result.ScannedFiles, TotalFiles: result.ScannedFiles, Buffers: result.Buffers})
		}
	}
	// Buffers for notes not encountered on disk (missing files) still carry the
	// verified path captured while the session registry was serialized.
	for key, resolved := range buffers {
		if _, seen := notesByPath[key]; seen {
			continue
		}
		buffer := resolved.buffer
		bufferPath := resolved.path
		doc := documents.Parse(bufferPath, "md", []byte(buffer.Text))
		entry := noteSnapshot{snapshot: doc, unsaved: true, buffer: buffer, revision: revision([]byte(buffer.Text))}
		notesByPath[key] = append(notesByPath[key], entry)
		base := baseNameKey(bufferPath)
		notesByBase[base] = appendUnique(notesByBase[base], bufferPath)
		for _, alias := range doc.Meta.Aliases {
			aliasKey := documents.Key(alias)
			if aliasKey != "" {
				aliases[aliasKey] = appendUnique(aliases[aliasKey], bufferPath)
			}
		}
		result.Buffers++
	}

	resolve := func(sourcePath string, link documents.Link) attachmentLinkResolution {
		parsed := ResolveLocalTarget(sourcePath, link.Raw, link.Wiki)
		out := attachmentLinkResolution{}
		if parsed.Blocked {
			out.state = "blocked"
			return out
		}
		if parsed.RawTarget == "" {
			out.state = "ignored"
			return out
		}
		var matches []string
		for _, candidate := range parsed.Paths {
			if object, ok := objects[strings.ToLower(candidate)]; ok {
				matches = append(matches, object.relative)
				break
			}
			if path.Ext(candidate) == "" {
				for _, suffix := range []string{".md", ".markdown"} {
					if object, ok := objects[strings.ToLower(candidate+suffix)]; ok {
						matches = append(matches, object.relative)
					}
				}
				if len(matches) != 0 {
					break
				}
			}
		}
		if len(matches) == 0 && parsed.WikiBasenameFallback {
			nameKey := documents.Key(parsed.RawTarget)
			candidates := append([]string(nil), notesByBase[nameKey]...)
			for _, aliasPath := range aliases[nameKey] {
				candidates = appendUnique(candidates, aliasPath)
			}
			if len(candidates) != 0 {
				matches = candidates
			}
		}
		if len(matches) == 0 {
			// Only explicit file-like targets or targets inside attachment
			// folders are reported as missing attachments; missing wiki notes
			// are outside this report.
			expected := path.Join(path.Dir(sourcePath), parsed.RawTarget)
			if len(parsed.Paths) != 0 {
				expected = parsed.Paths[0]
			}
			noteOrSource := isNoteFormat(parsed.RawTarget) || isSourceFormat(parsed.RawTarget)
			attachmentTarget := !noteOrSource &&
				(strings.ToLower(path.Ext(parsed.RawTarget)) != "" || underAttachmentFolder(expected, folders))
			if !attachmentTarget {
				out.state = "ignored"
				return out
			}
			out.state = "missing"
			out.expected = expected
			out.target = parsed.RawTarget
			return out
		}
		sort.Strings(matches)
		if len(matches) > 1 {
			out.state = "ambiguous"
			out.candidates = matches
			return out
		}
		out.state = "resolved"
		out.path = matches[0]
		out.attachment = !isNoteFormat(out.path) && !isSourceFormat(out.path)
		return out
	}

	fileEntries := map[string]*AttachmentFile{}
	for _, relative := range notePaths {
		key := strings.ToLower(relative)
		if object, ok := objects[key]; ok && underAttachmentFolder(object.relative, folders) {
			// Notes inside attachment folders are still notes and never
			// offered as unused attachments.
			_ = object
		}
	}
	for _, object := range objects {
		if !underAttachmentFolder(object.relative, folders) || object.note || object.source {
			continue
		}
		fileEntries[strings.ToLower(object.relative)] = &AttachmentFile{
			Path: object.relative, Kind: attachmentFileKind(object.relative), Usages: []AttachmentUsage{},
			Revision: revision([]byte(object.info.ID + ":" + strconv.FormatInt(object.info.Size, 10))),
		}
	}
	missingByPath := map[string]*MissingAttachment{}
	usageKeys := map[string]bool{}
	addUsage := func(resolution attachmentLinkResolution, sourcePath string, entry noteSnapshot, link documents.Link) {
		if resolution.state == "ignored" {
			return
		}
		usage := AttachmentUsage{
			SourcePath: sourcePath, SourceRevision: entry.revision, SourceKind: "saved",
			Line: link.Line, Raw: link.Raw, Label: link.Label, Wiki: link.Wiki, Relation: link.Relation,
			State: resolution.state,
		}
		if entry.unsaved {
			usage.Unsaved = true
			usage.SourceKind = "buffer"
			usage.BufferBaseRevision = entry.buffer.BaseRevision
			usage.TabID = entry.buffer.TabID
			usage.EditSeq = entry.buffer.EditSeq
		}
		if resolution.state == "blocked" {
			usage.Target = link.Raw
			key := strings.Join([]string{"blocked", strings.ToLower(sourcePath), strconv.Itoa(link.Line), link.Raw,
				strconv.FormatBool(link.Wiki)}, "\x01")
			if usageKeys[key] {
				if entry.unsaved {
					for index := range result.Blocked {
						if strings.EqualFold(result.Blocked[index].SourcePath, sourcePath) &&
							result.Blocked[index].Line == link.Line && result.Blocked[index].Raw == link.Raw {
							result.Blocked[index].Unsaved = true
							result.Blocked[index].SourceKind = "buffer"
							result.Blocked[index].SourceRevision = entry.revision
							result.Blocked[index].TabID = entry.buffer.TabID
							result.Blocked[index].EditSeq = entry.buffer.EditSeq
						}
					}
				}
				return
			}
			usageKeys[key] = true
			result.Blocked = append(result.Blocked, usage)
			return
		}
		addReference := func(targetPath, state string, candidates []string) {
			if state != "resolved" && state != "ambiguous" {
				return
			}
			if !matchesReferenceRoot(targetPath) {
				return
			}
			ref := usage
			ref.Target = targetPath
			ref.State = state
			if state == "ambiguous" {
				ref.Candidates = append([]string(nil), candidates...)
			} else {
				ref.Candidates = nil
			}
			key := strings.Join([]string{"reference", state, strings.ToLower(targetPath), strings.ToLower(sourcePath),
				strconv.Itoa(link.Line), link.Raw, strconv.FormatBool(link.Wiki), link.Relation}, "\x01")
			if referenceKeys[key] {
				if entry.unsaved {
					for index := range result.References {
						existing := &result.References[index]
						if existing.State == state && strings.EqualFold(existing.Target, targetPath) &&
							strings.EqualFold(existing.SourcePath, sourcePath) && existing.Line == link.Line &&
							existing.Raw == link.Raw {
							existing.Unsaved = true
							existing.SourceKind = "buffer"
							existing.SourceRevision = entry.revision
							existing.TabID = entry.buffer.TabID
							existing.EditSeq = entry.buffer.EditSeq
						}
					}
				}
				return
			}
			referenceKeys[key] = true
			result.References = append(result.References, ref)
		}
		switch resolution.state {
		case "missing":
			usage.Target = resolution.target
			usage.ExpectedPath = resolution.expected
		case "ambiguous":
			usage.Candidates = append([]string(nil), resolution.candidates...)
			for _, candidate := range resolution.candidates {
				addReference(candidate, "ambiguous", resolution.candidates)
			}
		default:
			usage.Target = resolution.path
			addReference(resolution.path, "resolved", nil)
		}
		dedupeTarget := resolution.path
		if resolution.state == "missing" {
			dedupeTarget = resolution.expected
		} else if resolution.state == "ambiguous" {
			dedupeTarget = strings.Join(resolution.candidates, "\x00")
		}
		key := strings.Join([]string{resolution.state, strings.ToLower(dedupeTarget), strings.ToLower(sourcePath),
			strconv.Itoa(link.Line), link.Raw, strconv.FormatBool(link.Wiki), link.Relation}, "\x01")
		if usageKeys[key] {
			// The same place already came from the other version of this note.
			// Mark it unsaved when a dirty buffer also contains it.
			if entry.unsaved {
				switch resolution.state {
				case "missing":
					if missing, ok := missingByPath[strings.ToLower(resolution.expected)]; ok {
						for index := range missing.Usages {
							if missing.Usages[index].SourcePath == sourcePath && missing.Usages[index].Line == link.Line &&
								missing.Usages[index].Raw == link.Raw {
								missing.Usages[index].Unsaved = true
								missing.Usages[index].SourceKind = "buffer"
								missing.Usages[index].SourceRevision = entry.revision
								missing.Usages[index].TabID = entry.buffer.TabID
								missing.Usages[index].EditSeq = entry.buffer.EditSeq
							}
						}
					}
				case "resolved":
					if file, ok := fileEntries[strings.ToLower(resolution.path)]; ok {
						for index := range file.Usages {
							if file.Usages[index].SourcePath == sourcePath && file.Usages[index].Line == link.Line &&
								file.Usages[index].Raw == link.Raw {
								file.Usages[index].Unsaved = true
								file.Usages[index].SourceKind = "buffer"
								file.Usages[index].SourceRevision = entry.revision
								file.Usages[index].TabID = entry.buffer.TabID
								file.Usages[index].EditSeq = entry.buffer.EditSeq
							}
						}
					}
				}
			}
			return
		}
		usageKeys[key] = true
		switch resolution.state {
		case "missing":
			key := strings.ToLower(resolution.expected)
			missing := missingByPath[key]
			if missing == nil {
				missing = &MissingAttachment{ExpectedPath: resolution.expected, Usages: []AttachmentUsage{}}
				missingByPath[key] = missing
			}
			missing.Usages = append(missing.Usages, usage)
		case "ambiguous":
			for _, candidate := range resolution.candidates {
				if object, ok := objects[strings.ToLower(candidate)]; ok && !object.note && !object.source {
					file := fileEntries[strings.ToLower(candidate)]
					if file == nil {
						file = &AttachmentFile{Path: object.relative, Kind: attachmentFileKind(object.relative), Usages: []AttachmentUsage{},
							Revision: revision([]byte(object.info.ID + ":" + strconv.FormatInt(object.info.Size, 10)))}
						fileEntries[strings.ToLower(candidate)] = file
					}
					file.Ambiguous = true
					file.Usages = append(file.Usages, usage)
				}
			}
		case "resolved":
			object, ok := objects[strings.ToLower(resolution.path)]
			if !ok || object.note || object.source {
				return
			}
			file := fileEntries[strings.ToLower(object.relative)]
			if file == nil {
				file = &AttachmentFile{Path: object.relative, Kind: attachmentFileKind(object.relative), Usages: []AttachmentUsage{},
					Revision: revision([]byte(object.info.ID + ":" + strconv.FormatInt(object.info.Size, 10)))}
				fileEntries[strings.ToLower(object.relative)] = file
			}
			file.Used = true
			file.Usages = append(file.Usages, usage)
		}
	}
	for key, entries := range notesByPath {
		for _, entry := range entries {
			for _, link := range entry.snapshot.Links {
				if err := ctx.Err(); err != nil {
					return AttachmentAnalysisResult{}, err
				}
				resolution := resolve(entry.snapshot.Path, link)
				addUsage(resolution, entry.snapshot.Path, entry, link)
			}
		}
		_ = key
	}
	for _, file := range fileEntries {
		if !file.Used {
			for _, usage := range file.Usages {
				if usage.State == "resolved" {
					file.Used = true
					break
				}
			}
		}
		file.Unused = !file.Used && !file.Ambiguous && !result.Partial
		sort.SliceStable(file.Usages, func(i, j int) bool {
			a, b := file.Usages[i], file.Usages[j]
			if !strings.EqualFold(a.SourcePath, b.SourcePath) {
				return strings.ToLower(a.SourcePath) < strings.ToLower(b.SourcePath)
			}
			if a.Line != b.Line {
				return a.Line < b.Line
			}
			return a.Unsaved && !b.Unsaved
		})
		result.Files = append(result.Files, *file)
	}
	sort.Slice(result.Files, func(i, j int) bool {
		return strings.ToLower(result.Files[i].Path) < strings.ToLower(result.Files[j].Path)
	})
	for _, missing := range missingByPath {
		sort.SliceStable(missing.Usages, func(i, j int) bool {
			a, b := missing.Usages[i], missing.Usages[j]
			if !strings.EqualFold(a.SourcePath, b.SourcePath) {
				return strings.ToLower(a.SourcePath) < strings.ToLower(b.SourcePath)
			}
			return a.Line < b.Line
		})
		result.Missing = append(result.Missing, *missing)
	}
	sort.Slice(result.Missing, func(i, j int) bool {
		return strings.ToLower(result.Missing[i].ExpectedPath) < strings.ToLower(result.Missing[j].ExpectedPath)
	})
	sort.Slice(result.Skipped, func(i, j int) bool {
		if result.Skipped[i].Path != result.Skipped[j].Path {
			return result.Skipped[i].Path < result.Skipped[j].Path
		}
		return result.Skipped[i].Reason < result.Skipped[j].Reason
	})
	result.Generated = true
	if progress != nil {
		progress(AttachmentScanProgress{Phase: "done", ScannedNotes: result.ScannedNotes,
			ScannedFiles: result.ScannedFiles, TotalFiles: result.ScannedFiles, Buffers: result.Buffers})
	}
	sort.SliceStable(result.Blocked, func(i, j int) bool {
		a, b := result.Blocked[i], result.Blocked[j]
		if !strings.EqualFold(a.SourcePath, b.SourcePath) {
			return strings.ToLower(a.SourcePath) < strings.ToLower(b.SourcePath)
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Raw < b.Raw
	})
	return result, nil
}
