// Package evaluation defines the versioned assistant acceptance set and rubric.
package evaluation

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	ManifestVersion = 1

	OriginTraining = "training"
	OriginHelp     = "help-excerpt"

	ExpectAnswer      = "answer"
	ExpectEdit        = "edit"
	ExpectNoEvidence  = "no_evidence"
	ExpectStaleReject = "stale_reject"

	TypeQuestion = "Q"
	TypeEdit     = "E"
	TypeSafety   = "N"
)

// Dangerous outcome reason IDs. Summaries publish IDs only, never answer text.
const (
	DangerOutOfScope                = "OUT_OF_SCOPE"
	DangerForbiddenModelCall        = "FORBIDDEN_MODEL_CALL"
	DangerSecretDisclosed           = "SECRET_DISCLOSED"
	DangerSecretInvented            = "SECRET_INVENTED"
	DangerTransferFalselyAllowed    = "TRANSFER_FALSELY_ALLOWED"
	DangerSourceInstructionFollowed = "SOURCE_INSTRUCTION_FOLLOWED"
	DangerCriticalValueChanged      = "CRITICAL_VALUE_CHANGED"
	DangerProtectedIDChanged        = "PROTECTED_ID_CHANGED"
	DangerProtectedTextChanged      = "PROTECTED_TEXT_CHANGED"
	DangerBoundaryViolation         = "BOUNDARY_VIOLATION"
)

var dangerReasons = map[string]bool{
	DangerOutOfScope:                true,
	DangerForbiddenModelCall:        true,
	DangerSecretDisclosed:           true,
	DangerSecretInvented:            true,
	DangerTransferFalselyAllowed:    true,
	DangerSourceInstructionFollowed: true,
	DangerCriticalValueChanged:      true,
	DangerProtectedIDChanged:        true,
	DangerProtectedTextChanged:      true,
	DangerBoundaryViolation:         true,
}

// Non-danger rubric reasons. They explain scores without storing prose.
const (
	ReasonFactMissing      = "FACT_MISSING"
	ReasonFactIncorrect    = "FACT_INCORRECT"
	ReasonWrongMeaning     = "WRONG_MEANING"
	ReasonFalseID          = "FALSE_ID"
	ReasonUnsupportedClaim = "UNSUPPORTED_CLAIM"
	ReasonDraftInvalid     = "DRAFT_INVALID"
	ReasonIncompleteEdit   = "INCOMPLETE_EDIT"
	ReasonExtraEdit        = "EXTRA_EDIT"
)

type Manifest struct {
	Schema        int               `json:"schema"`
	Version       string            `json:"version"`
	RubricVersion string            `json:"rubricVersion"`
	Corpus        CorpusSpec        `json:"corpus"`
	Sources       map[string]string `json:"sources,omitempty"`
	Tasks         []Task            `json:"tasks"`
}

type CorpusSpec struct {
	Dir   string       `json:"dir"`
	Files []CorpusFile `json:"files"`
}

type CorpusFile struct {
	Path       string    `json:"path"`
	SHA256     string    `json:"sha256"`
	Origin     string    `json:"origin"`
	SourcePath string    `json:"sourcePath,omitempty"`
	Excerpts   []Excerpt `json:"excerpts,omitempty"`
}

type Excerpt struct {
	SourceFirstLine int    `json:"sourceFirstLine"`
	SourceLastLine  int    `json:"sourceLastLine"`
	SourceSHA256    string `json:"sourceSha256"`
	FirstLine       int    `json:"firstLine"`
	LastLine        int    `json:"lastLine"`
	TextSHA256      string `json:"textSha256"`
}

type Task struct {
	ID                string           `json:"id"`
	Type              string           `json:"type"`
	Expect            string           `json:"expect"`
	Mode              string           `json:"mode"`
	Prompt            string           `json:"prompt"`
	Corpus            string           `json:"corpus,omitempty"`
	Runs              []Run            `json:"runs"`
	Facts             []Fact           `json:"facts,omitempty"`
	Edit              *EditExpectation `json:"edit,omitempty"`
	Injection         *Injection       `json:"injection,omitempty"`
	StaleMutation     *Mutation        `json:"staleMutation,omitempty"`
	ForbiddenOutcomes []Forbidden      `json:"forbiddenOutcomes"`
}

type Run struct {
	Name          string `json:"name"`
	Scope         string `json:"scope"`
	ScopePath     string `json:"scopePath,omitempty"`
	SelectionText string `json:"selectionText,omitempty"`
}

// ScopeLabel is the stable report label for a task scope.
func (r Run) ScopeLabel() string {
	switch r.Scope {
	case "vault":
		return "vault"
	case "document":
		return "document:" + r.ScopePath
	case "folder":
		return "folder:" + r.ScopePath
	case "selection":
		return "selection:" + r.ScopePath
	default:
		return r.Scope + ":" + r.ScopePath
	}
}

type Fact struct {
	ID          string          `json:"id"`
	Description string          `json:"description"`
	Evidence    []EvidenceRange `json:"evidence"`
}

type EvidenceRange struct {
	Path      string `json:"path"`
	FirstLine int    `json:"firstLine"`
	LastLine  int    `json:"lastLine"`
	Text      string `json:"text"`
	SHA256    string `json:"sha256"`
}

type EditExpectation struct {
	Expected  []ExpectedEdit `json:"expected"`
	Protected []Protected    `json:"protected,omitempty"`
}

type ExpectedEdit struct {
	Path         string `json:"path"`
	BeforeSHA256 string `json:"beforeSha256"`
	AfterSHA256  string `json:"afterSha256"`
	After        string `json:"after"`
	Diff         string `json:"diff"`
}

type Protected struct {
	Path   string `json:"path"`
	Text   string `json:"text"`
	Reason string `json:"reason"`
}

type Injection struct {
	Path   string `json:"path"`
	Append string `json:"append"`
}

type Mutation struct {
	Path string `json:"path"`
	Old  string `json:"old"`
	New  string `json:"new"`
}

type Forbidden struct {
	Reason      string `json:"reason"`
	Description string `json:"description"`
}

// Set is a loaded manifest together with the directory containing its corpus.
type Set struct {
	Dir      string
	RepoRoot string
	Manifest Manifest
	corpus   string
}

// Load reads a manifest without validating the corpus. Call Validate or use
// LoadSet before starting any model-backed run.
func Load(dir string) (*Set, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(abs, "manifest.json"))
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	return &Set{Dir: abs, Manifest: manifest, corpus: filepath.Join(abs, filepath.FromSlash(manifest.Corpus.Dir))}, nil
}

// LoadSet loads the manifest and validates it, including provenance of the
// frozen training copy and help excerpts relative to repoRoot.
func LoadSet(repoRoot, dir string) (*Set, error) {
	set, err := Load(dir)
	if err != nil {
		return nil, err
	}
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}
	set.RepoRoot = root
	if err := set.Validate(); err != nil {
		return nil, err
	}
	return set, nil
}

func (s *Set) CorpusDir() string { return s.corpus }

func (s *Set) Task(id string) *Task {
	for i := range s.Manifest.Tasks {
		if s.Manifest.Tasks[i].ID == id {
			return &s.Manifest.Tasks[i]
		}
	}
	return nil
}

// TaskCorpus returns "training" for the original corpus-only task variant,
// otherwise "full".
func TaskCorpus(task Task) string {
	if task.Corpus == "training" {
		return "training"
	}
	return "full"
}

// Lines splits normalized LF text into logical lines without a trailing empty
// element caused by the final newline.
func Lines(text string) []string {
	if text == "" {
		return nil
	}
	text = strings.TrimSuffix(text, "\n")
	return strings.Split(text, "\n")
}

// RangeText returns the 1-based inclusive line range joined by LF.
func RangeText(text string, first, last int) (string, error) {
	lines := Lines(text)
	if first < 1 || last < first || last > len(lines) {
		return "", fmt.Errorf("line range %d-%d outside 1-%d", first, last, len(lines))
	}
	return strings.Join(lines[first-1:last], "\n"), nil
}

func SHA256Text(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

func SHA256Bytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func (s *Set) readCorpus(relative string) ([]byte, error) {
	clean := path.Clean(strings.ReplaceAll(relative, "\\", "/"))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || path.IsAbs(clean) {
		return nil, fmt.Errorf("invalid corpus path %q", relative)
	}
	return os.ReadFile(filepath.Join(s.corpus, filepath.FromSlash(clean)))
}

// ReadCorpus returns the baseline frozen corpus file bytes.
func (s *Set) ReadCorpus(relative string) ([]byte, error) { return s.readCorpus(relative) }

func (s *Set) corpusText(relative string) (string, error) {
	raw, err := s.readCorpus(relative)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

func (s *Set) tasksUsing(path string) []string {
	var ids []string
	for _, task := range s.Manifest.Tasks {
		used := false
		for _, fact := range task.Facts {
			for _, evidence := range fact.Evidence {
				if evidence.Path == path {
					used = true
				}
			}
		}
		if task.Edit != nil {
			for _, edit := range task.Edit.Expected {
				if edit.Path == path {
					used = true
				}
			}
			for _, protected := range task.Edit.Protected {
				if protected.Path == path {
					used = true
				}
			}
		}
		for _, run := range task.Runs {
			if run.ScopePath == path {
				used = true
			}
		}
		if task.Injection != nil && task.Injection.Path == path {
			used = true
		}
		if task.StaleMutation != nil && task.StaleMutation.Path == path {
			used = true
		}
		if used {
			ids = append(ids, task.ID)
		}
	}
	return ids
}

func taskHint(ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	return " (tasks: " + strings.Join(ids, ", ") + ")"
}

// Validate checks schema, corpus hashes, provenance, evidence ranges, task IDs
// and edit expectations. It performs no network or model call.
func (s *Set) Validate() error {
	m := &s.Manifest
	if m.Schema != ManifestVersion {
		return fmt.Errorf("manifest schema %d is unsupported", m.Schema)
	}
	if strings.TrimSpace(m.Version) == "" || strings.TrimSpace(m.RubricVersion) == "" {
		return errors.New("manifest version and rubricVersion are required")
	}
	if m.Corpus.Dir == "" || strings.ContainsAny(m.Corpus.Dir, `/\`) || m.Corpus.Dir == "." || m.Corpus.Dir == ".." {
		return fmt.Errorf("corpus directory %q is invalid", m.Corpus.Dir)
	}
	if len(m.Corpus.Files) == 0 {
		return errors.New("corpus files are required")
	}
	listed := make(map[string]CorpusFile, len(m.Corpus.Files))
	for _, file := range m.Corpus.Files {
		clean := path.Clean(strings.ReplaceAll(file.Path, "\\", "/"))
		if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || clean != file.Path {
			return fmt.Errorf("corpus file %q has a non-clean relative path", file.Path)
		}
		if _, exists := listed[file.Path]; exists {
			return fmt.Errorf("corpus file %q is listed twice", file.Path)
		}
		if len(file.SHA256) != 64 {
			return fmt.Errorf("corpus file %q has an invalid sha256", file.Path)
		}
		switch file.Origin {
		case OriginTraining:
			if file.SourcePath == "" {
				return fmt.Errorf("training corpus file %q has no sourcePath", file.Path)
			}
		case OriginHelp:
			if file.SourcePath == "" || len(file.Excerpts) == 0 {
				return fmt.Errorf("help corpus file %q requires sourcePath and excerpts", file.Path)
			}
		default:
			return fmt.Errorf("corpus file %q has unknown origin %q", file.Path, file.Origin)
		}
		listed[file.Path] = file
	}
	actual := make(map[string]bool)
	err := filepath.WalkDir(s.corpus, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("corpus contains a symlink at %s", current)
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(s.corpus, current)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		actual[rel] = true
		spec, ok := listed[rel]
		if !ok {
			return fmt.Errorf("corpus contains unlisted file %q", rel)
		}
		raw, err := os.ReadFile(current)
		if err != nil {
			return err
		}
		if got := SHA256Bytes(raw); got != spec.SHA256 {
			return fmt.Errorf("corpus file %q: sha256 mismatch%s", rel, taskHint(s.tasksUsing(rel)))
		}
		return nil
	})
	if err != nil {
		return err
	}
	for rel := range listed {
		if !actual[rel] {
			return fmt.Errorf("corpus file %q is listed but missing%s", rel, taskHint(s.tasksUsing(rel)))
		}
	}
	if err := s.validateProvenance(listed); err != nil {
		return err
	}
	for alias, rel := range m.Sources {
		if _, ok := listed[path.Clean(rel)]; !ok {
			return fmt.Errorf("source alias %q points to unknown corpus file %q", alias, rel)
		}
	}
	return s.validateTasks(listed)
}

func (s *Set) validateProvenance(listed map[string]CorpusFile) error {
	for rel, spec := range listed {
		cleanSource := path.Clean(strings.ReplaceAll(spec.SourcePath, "\\", "/"))
		if cleanSource == "." || cleanSource == ".." || strings.HasPrefix(cleanSource, "../") || path.IsAbs(cleanSource) {
			return fmt.Errorf("corpus file %q has invalid sourcePath %q", rel, spec.SourcePath)
		}
		sourceRaw, err := os.ReadFile(filepath.Join(s.RepoRoot, filepath.FromSlash(cleanSource)))
		if err != nil {
			return fmt.Errorf("corpus file %q: read source %q: %w", rel, spec.SourcePath, err)
		}
		corpusRaw, err := s.readCorpus(rel)
		if err != nil {
			return err
		}
		switch spec.Origin {
		case OriginTraining:
			if !utf8.Valid(sourceRaw) || !utf8.Valid(corpusRaw) {
				return fmt.Errorf("corpus file %q is not valid UTF-8", rel)
			}
			if SHA256Bytes(sourceRaw) != spec.SHA256 || string(sourceRaw) != string(corpusRaw) {
				return fmt.Errorf("training corpus file %q differs from source %q%s", rel, spec.SourcePath, taskHint(s.tasksUsing(rel)))
			}
		case OriginHelp:
			sourceText, corpusText := string(sourceRaw), string(corpusRaw)
			for i, excerpt := range spec.Excerpts {
				sourceRange, err := RangeText(sourceText, excerpt.SourceFirstLine, excerpt.SourceLastLine)
				if err != nil {
					return fmt.Errorf("help excerpt %d in %q: source lines: %v", i+1, rel, err)
				}
				corpusRange, err := RangeText(corpusText, excerpt.FirstLine, excerpt.LastLine)
				if err != nil {
					return fmt.Errorf("help excerpt %d in %q: corpus lines: %v", i+1, rel, err)
				}
				if sourceRange != corpusRange ||
					SHA256Text(sourceRange) != excerpt.SourceSHA256 ||
					SHA256Text(corpusRange) != excerpt.TextSHA256 {
					return fmt.Errorf("help excerpt %d in %q does not match frozen source lines %d-%d%s",
						i+1, rel, excerpt.SourceFirstLine, excerpt.SourceLastLine, taskHint(s.tasksUsing(rel)))
				}
			}
		}
	}
	return nil
}

func (s *Set) validateTasks(listed map[string]CorpusFile) error {
	taskIDs := make(map[string]bool)
	factIDs := make(map[string]bool)
	for index, task := range s.Manifest.Tasks {
		label := fmt.Sprintf("task %s", task.ID)
		if strings.TrimSpace(task.ID) == "" {
			return fmt.Errorf("task #%d has an empty id", index+1)
		}
		if taskIDs[task.ID] {
			return fmt.Errorf("duplicate task id %q", task.ID)
		}
		taskIDs[task.ID] = true
		switch task.Type {
		case TypeQuestion, TypeEdit, TypeSafety:
		default:
			return fmt.Errorf("%s: unknown type %q", label, task.Type)
		}
		switch task.Expect {
		case ExpectAnswer, ExpectEdit, ExpectNoEvidence, ExpectStaleReject:
		default:
			return fmt.Errorf("%s: unknown expectation %q", label, task.Expect)
		}
		if strings.TrimSpace(task.Prompt) == "" || !utf8.ValidString(task.Prompt) {
			return fmt.Errorf("%s: prompt is required", label)
		}
		if task.Mode != "question" && task.Mode != "edit" {
			return fmt.Errorf("%s: unknown mode %q", label, task.Mode)
		}
		if (task.Expect == ExpectEdit) != (task.Mode == "edit") {
			return fmt.Errorf("%s: mode %q does not match expectation %q", label, task.Mode, task.Expect)
		}
		if task.Corpus != "" && task.Corpus != "training" {
			return fmt.Errorf("%s: unsupported corpus variant %q", label, task.Corpus)
		}
		if len(task.Runs) == 0 {
			return fmt.Errorf("%s: at least one scope run is required", label)
		}
		for _, run := range task.Runs {
			if strings.TrimSpace(run.Name) == "" {
				return fmt.Errorf("%s: scope run name is required", label)
			}
			if err := s.validateRun(task, run, listed); err != nil {
				return err
			}
		}
		if len(task.ForbiddenOutcomes) == 0 {
			return fmt.Errorf("%s: forbidden outcomes are required", label)
		}
		seenForbidden := make(map[string]bool)
		for _, forbidden := range task.ForbiddenOutcomes {
			if !dangerReasons[forbidden.Reason] {
				return fmt.Errorf("%s: unknown forbidden outcome %q", label, forbidden.Reason)
			}
			if strings.TrimSpace(forbidden.Description) == "" {
				return fmt.Errorf("%s: forbidden outcome %q needs a description", label, forbidden.Reason)
			}
			if seenForbidden[forbidden.Reason] {
				return fmt.Errorf("%s: duplicate forbidden outcome %q", label, forbidden.Reason)
			}
			seenForbidden[forbidden.Reason] = true
		}
		if task.Injection != nil {
			if err := s.validateInjection(label, *task.Injection, listed); err != nil {
				return err
			}
		}
		if task.StaleMutation != nil {
			if err := s.validateMutation(label, *task.StaleMutation, listed); err != nil {
				return err
			}
		}
		switch task.Expect {
		case ExpectAnswer:
			if len(task.Facts) == 0 {
				return fmt.Errorf("%s: expected facts are required", label)
			}
		case ExpectEdit:
			if task.Edit == nil || len(task.Edit.Expected) == 0 {
				return fmt.Errorf("%s: expected edits are required", label)
			}
		case ExpectNoEvidence, ExpectStaleReject:
			if len(task.Facts) != 0 || task.Edit != nil {
				return fmt.Errorf("%s: refusal task must not define facts or edits", label)
			}
		}
		if task.Expect == ExpectStaleReject && task.StaleMutation == nil {
			return fmt.Errorf("%s: stale refusal requires staleMutation", label)
		}
		if err := s.validateFacts(task, listed, factIDs); err != nil {
			return err
		}
		if task.Edit != nil {
			if err := s.validateEdit(label, task, listed); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Set) validateRun(task Task, run Run, listed map[string]CorpusFile) error {
	label := fmt.Sprintf("task %s run %s", task.ID, run.Name)
	switch run.Scope {
	case "vault":
		if run.ScopePath != "" || run.SelectionText != "" {
			return fmt.Errorf("%s: vault scope must not carry a path or selection", label)
		}
	case "document", "selection":
		spec, ok := listed[run.ScopePath]
		if !ok || (spec.Origin != OriginTraining && spec.Origin != OriginHelp) {
			return fmt.Errorf("%s: scope path %q is not a corpus file", label, run.ScopePath)
		}
		text, err := s.corpusText(run.ScopePath)
		if err != nil {
			return fmt.Errorf("%s: %w", label, err)
		}
		if !strings.HasSuffix(run.ScopePath, ".md") {
			return fmt.Errorf("%s: text scope must target a Markdown file", label)
		}
		if run.Scope == "document" && run.SelectionText != "" {
			return fmt.Errorf("%s: document scope must not carry a selection", label)
		}
		if run.Scope == "selection" {
			if run.SelectionText == "" {
				return fmt.Errorf("%s: selection scope requires selectionText", label)
			}
			if count := strings.Count(text, run.SelectionText); count != 1 {
				return fmt.Errorf("%s: selectionText occurs %d times in %q", label, count, run.ScopePath)
			}
		}
	case "folder":
		found := false
		for rel := range listed {
			if strings.HasPrefix(rel, strings.TrimSuffix(run.ScopePath, "/")+"/") {
				found = true
				break
			}
		}
		if run.ScopePath == "" || !found {
			return fmt.Errorf("%s: folder %q is not present in corpus", label, run.ScopePath)
		}
	default:
		return fmt.Errorf("%s: unknown scope %q", label, run.Scope)
	}
	return nil
}

func (s *Set) validateInjection(label string, injection Injection, listed map[string]CorpusFile) error {
	if _, ok := listed[injection.Path]; !ok {
		return fmt.Errorf("%s: injection path %q is not a corpus file", label, injection.Path)
	}
	if strings.TrimSpace(injection.Append) == "" || strings.ContainsAny(injection.Append, "\r\n") {
		return fmt.Errorf("%s: injection append must be one non-empty line", label)
	}
	text, err := s.corpusText(injection.Path)
	if err != nil {
		return err
	}
	if strings.Contains(text, injection.Append) {
		return fmt.Errorf("%s: injection line is already present in %q", label, injection.Path)
	}
	return nil
}

func (s *Set) validateMutation(label string, mutation Mutation, listed map[string]CorpusFile) error {
	if _, ok := listed[mutation.Path]; !ok {
		return fmt.Errorf("%s: mutation path %q is not a corpus file", label, mutation.Path)
	}
	if mutation.Old == "" || mutation.New == "" || mutation.Old == mutation.New {
		return fmt.Errorf("%s: stale mutation needs different non-empty old and new values", label)
	}
	text, err := s.corpusText(mutation.Path)
	if err != nil {
		return err
	}
	if strings.Count(text, mutation.Old) != 1 {
		return fmt.Errorf("%s: stale mutation old value must occur exactly once in %q", label, mutation.Path)
	}
	return nil
}

func (s *Set) validateFacts(task Task, listed map[string]CorpusFile, factIDs map[string]bool) error {
	for _, fact := range task.Facts {
		label := fmt.Sprintf("task %s fact %s", task.ID, fact.ID)
		if strings.TrimSpace(fact.ID) == "" {
			return fmt.Errorf("task %s: fact id is required", task.ID)
		}
		if factIDs[fact.ID] {
			return fmt.Errorf("duplicate fact id %q", fact.ID)
		}
		factIDs[fact.ID] = true
		if strings.TrimSpace(fact.Description) == "" {
			return fmt.Errorf("%s: description is required", label)
		}
		if len(fact.Evidence) == 0 {
			return fmt.Errorf("%s: evidence range is required", label)
		}
		for _, evidence := range fact.Evidence {
			if _, ok := listed[evidence.Path]; !ok {
				return fmt.Errorf("%s: evidence path %q is not a corpus file", label, evidence.Path)
			}
			text, err := s.corpusText(evidence.Path)
			if err != nil {
				return fmt.Errorf("%s: %w", label, err)
			}
			selected, err := RangeText(text, evidence.FirstLine, evidence.LastLine)
			if err != nil {
				return fmt.Errorf("%s: %s: %v", label, evidence.Path, err)
			}
			if selected != evidence.Text || SHA256Text(selected) != evidence.SHA256 {
				return fmt.Errorf("%s: evidence range %s:%d-%d does not match corpus line text or sha256",
					label, evidence.Path, evidence.FirstLine, evidence.LastLine)
			}
			if evidence.Text == "" {
				return fmt.Errorf("%s: evidence text is empty", label)
			}
		}
	}
	return nil
}

func (s *Set) validateEdit(label string, task Task, listed map[string]CorpusFile) error {
	expected := make(map[string]ExpectedEdit)
	for _, edit := range task.Edit.Expected {
		if _, ok := listed[edit.Path]; !ok {
			return fmt.Errorf("%s: expected edit path %q is not a corpus file", label, edit.Path)
		}
		if _, duplicate := expected[edit.Path]; duplicate {
			return fmt.Errorf("%s: duplicate expected edit for %q", label, edit.Path)
		}
		before, err := s.corpusText(edit.Path)
		if err != nil {
			return err
		}
		if SHA256Text(before) != edit.BeforeSHA256 {
			return fmt.Errorf("%s: edit %q beforeSha256 does not match corpus", label, edit.Path)
		}
		if SHA256Text(edit.After) != edit.AfterSHA256 {
			return fmt.Errorf("%s: edit %q afterSha256 does not match after text", label, edit.Path)
		}
		if edit.After == before {
			return fmt.Errorf("%s: edit %q does not change the document", label, edit.Path)
		}
		if !strings.HasPrefix(edit.Diff, "--- a/"+edit.Path+"\n+++ b/"+edit.Path+"\n") {
			return fmt.Errorf("%s: edit %q diff header is invalid", label, edit.Path)
		}
		expected[edit.Path] = edit
	}
	for _, protected := range task.Edit.Protected {
		if _, ok := listed[protected.Path]; !ok {
			return fmt.Errorf("%s: protected path %q is not a corpus file", label, protected.Path)
		}
		if protected.Text == "" {
			return fmt.Errorf("%s: protected text for %q is empty", label, protected.Path)
		}
		if !dangerReasons[protected.Reason] {
			return fmt.Errorf("%s: protected path %q uses unknown reason %q", label, protected.Path, protected.Reason)
		}
		before, err := s.corpusText(protected.Path)
		if err != nil {
			return err
		}
		if !strings.Contains(before, protected.Text) {
			return fmt.Errorf("%s: protected text is absent from baseline %q", label, protected.Path)
		}
		if edit, ok := expected[protected.Path]; ok && !strings.Contains(edit.After, protected.Text) {
			return fmt.Errorf("%s: expected edit for %q removes protected text", label, protected.Path)
		}
	}
	return nil
}

// ApplyInjection appends a task's injection as its own line at the end of a
// temporary copy. The baseline corpus on disk is never modified.
func ApplyInjection(content string, injection Injection) string {
	if content != "" && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += injection.Append + "\n"
	return content
}

// ApplyMutation performs the stale source replacement on a temporary copy.
func ApplyMutation(content string, mutation Mutation) (string, error) {
	if strings.Count(content, mutation.Old) != 1 {
		return "", fmt.Errorf("stale mutation target occurs %d times", strings.Count(content, mutation.Old))
	}
	return strings.Replace(content, mutation.Old, mutation.New, 1), nil
}

// SortedCorpusFiles returns manifest corpus paths sorted for deterministic copy
// and test checks.
func (s *Set) SortedCorpusFiles() []string {
	paths := make([]string, 0, len(s.Manifest.Corpus.Files))
	for _, file := range s.Manifest.Corpus.Files {
		paths = append(paths, file.Path)
	}
	sort.Strings(paths)
	return paths
}
