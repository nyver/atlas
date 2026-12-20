package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"atlas/internal/document"
	"atlas/internal/index"
	"atlas/internal/search"
	"atlas/internal/vault"
)

var (
	ErrEvidence = errors.New("no supporting sources")
	ErrChanged  = errors.New("source changed")
	ErrContext  = errors.New("model context budget exceeded")
	ErrQuestion = errors.New("invalid question or scope")
)

const (
	maxQuestion  = 8192
	maxSelection = 64 << 10
	maxSources   = 6
	chunkBudget  = 2400
)

type Selection struct {
	Text      string `json:"text"`
	Digest    string `json:"digest"`
	Revision  string `json:"revision"`
	Start     int    `json:"start"`
	FirstLine int    `json:"firstLine"`
	Column    int    `json:"column"`
	EditSeq   uint64 `json:"editSeq"`
	Draft     bool   `json:"draft"`
}

type Question struct {
	Text              string
	Mode              string
	Folder            string
	File              string
	Overview          bool
	Selection         *Selection
	Engine            string
	DocType           string
	FromCommit        string
	ToCommit          string
	ChatID            string
	ContextRequestIDs []string
	paths             *index.EvidencePaths
}

func (q Question) permits(name string) bool {
	return q.paths == nil || (q.paths.Permits(name) &&
		(q.Folder == "" || index.PathWithin(name, q.Folder)) &&
		(q.File == "" || strings.EqualFold(name, q.File)))
}

type Source struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	Heading   string `json:"heading"`
	Text      string `json:"text"`
	Revision  string `json:"revision"`
	FirstLine int    `json:"firstLine"`
	LastLine  int    `json:"lastLine"`
	Column    int    `json:"column"`
	EndColumn int    `json:"endColumn"`
	EditSeq   uint64 `json:"editSeq"`
	Draft     bool   `json:"draft"`
	start     int
	original  string
}

type evidenceIndex interface {
	Evidence(context.Context, string, string, string, []string, int, *index.EvidencePaths) (index.EvidenceResult, error)
	RefreshEvidence(context.Context, []string) error
}

type files interface {
	Read(context.Context, string) (document.Snapshot, error)
	VerifyDirectory(string) error
}

type retrieval struct {
	index evidenceIndex
	files files
}

func (r retrieval) restrict(ctx context.Context, q *Question, config profile) error {
	if config.ProfileID != RouterProfile {
		return nil
	}
	paths := &index.EvidencePaths{Deny: config.DenyPaths}
	area := q.Folder
	if q.File != "" {
		area = q.File
	}
	if area == "" {
		area = "."
	}
	for _, excluded := range paths.Deny {
		if index.PathWithin(area, excluded) {
			return errors.Join(ErrPolicy, errPolicyPaths)
		}
	}
	for _, folder := range config.AllowDirs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !index.PathWithin(area, folder) && (q.File != "" || !index.PathWithin(folder, area)) {
			continue
		}
		if slices.ContainsFunc(paths.Deny, func(excluded string) bool { return index.PathWithin(folder, excluded) }) {
			continue
		}
		if r.files.VerifyDirectory(folder) == nil {
			paths.Allow = append(paths.Allow, folder)
		}
	}
	if len(paths.Allow) == 0 {
		return errors.Join(ErrPolicy, errPolicyPaths)
	}
	q.paths = paths
	return nil
}

type term struct {
	text, prefix string
	exact        bool
}

var questionToken = regexp.MustCompile(`"[^"\n]+"|[\pL\pN\pM]+(?:[._:/-][\pL\pN\pM]+)*`)
var wordToken = regexp.MustCompile(`[\pL\pN\pM]+`)
var ignoredWords = strings.Fields("а без бы в во вот где да для до его если есть же за и из или как какое какая какие какой кем когда кто к ли мне мы на над не ни но о об он она они от по под при про с со то у что чтобы это этот эта эти я расскажи объясни найди покажи the a an of does is in to for where what when how which please with сервис сервиса сервису сервисом сервисе сервисы сервисов система системы системе систему системой документ документа документе документы документов")

func termsOf(question string) []term {
	var terms []term
	seen := make(map[string]bool)
	for _, token := range questionToken.FindAllString(document.Key(question), -1) {
		literal := strings.HasPrefix(token, "\"")
		word := strings.Trim(token, "\"")
		letters := []rune(word)
		if !wordToken.MatchString(word) || seen[word] || len(letters) == 1 || (!literal && slices.Contains(ignoredWords, word)) {
			continue
		}
		seen[word] = true
		exact := literal || strings.ContainsAny(word, "._:/-0123456789")
		found := term{text: word, exact: exact}
		if !exact && len(letters) >= 5 {
			found.prefix = string(letters[:5])
		}
		terms = append(terms, found)
		if len(terms) == 24 {
			break
		}
	}
	return terms
}

func matchFor(terms []term, prefix bool) string {
	expressions := make([]string, 0, len(terms)*2)
	for _, term := range terms {
		expressions = append(expressions, search.QuoteFTS(term.text))
		if prefix && term.prefix != "" {
			expressions = append(expressions, search.QuoteFTS(term.prefix)+"*")
		}
	}
	return index.EvidenceTextMatch(expressions)
}

type scoredSource struct {
	source               Source
	identifiers, covered int
	score                float64
}

func scoreSource(source Source, terms []term, score float64) scoredSource {
	out := scoredSource{source: source, score: score}
	text := document.Key(source.Text)
	tokens := questionToken.FindAllString(strings.ReplaceAll(text, "\"", " "), -1)
	words := wordToken.FindAllString(text, -1)
	for _, term := range terms {
		if term.exact {
			if slices.Contains(tokens, term.text) || (strings.ContainsRune(term.text, ' ') &&
				strings.Contains(" "+strings.Join(words, " ")+" ", " "+term.text+" ")) {
				out.identifiers++
				out.covered++
			}
			continue
		}
		if slices.Contains(words, term.text) {
			out.covered += 2
		} else if term.prefix != "" && slices.ContainsFunc(words, func(word string) bool { return strings.HasPrefix(word, term.prefix) }) {
			out.covered++
		}
	}
	return out
}

func evidenceKind(name string) bool {
	return slices.Contains([]string{"md", "mermaid", "plantuml"}, document.Kind(name))
}

func (r retrieval) pick(ctx context.Context, q Question) ([]Source, int, bool, error) {
	folder := q.Folder
	if folder == "" {
		folder = "."
	}
	if err := r.files.VerifyDirectory(folder); err != nil {
		return nil, 0, false, err
	}
	if q.File != "" && !evidenceKind(q.File) {
		return nil, 0, false, ErrQuestion
	}
	if q.File != "" && !q.permits(q.File) {
		return nil, 0, false, errors.Join(ErrPolicy, errPolicyPaths)
	}
	if q.Selection != nil || q.Overview {
		file, err := r.files.Read(ctx, q.File)
		if err != nil {
			return nil, 0, false, err
		}
		if q.Selection != nil {
			source, err := selected(file, *q.Selection)
			return []Source{source}, 1, false, err
		}
		return overview(file)
	}
	terms := termsOf(q.Text)
	if len(terms) == 0 {
		return nil, 0, false, ErrEvidence
	}
	if r.index == nil {
		return nil, 0, false, index.ErrDisabled
	}
	for attempt := 0; attempt < 2; attempt++ {
		candidates, err := r.candidates(ctx, q, terms)
		if err != nil {
			return nil, 0, false, err
		}
		ranked, changed, err := r.readCandidates(ctx, q, candidates.Chunks, terms)
		if err != nil {
			return nil, 0, false, err
		}
		if len(changed) != 0 {
			if attempt > 0 {
				return nil, 0, false, ErrChanged
			}
			if err := r.index.RefreshEvidence(ctx, changed); err != nil {
				if ctx.Err() != nil {
					return nil, 0, false, ctx.Err()
				}
				return nil, 0, false, ErrChanged
			}
			continue
		}
		selected := bestSources(ranked, q.File != "")
		if len(selected) == 0 {
			return nil, 0, candidates.Partial, ErrEvidence
		}
		return selected, len(ranked), candidates.Partial, nil
	}
	return nil, 0, false, ErrChanged
}

func (r retrieval) candidates(ctx context.Context, q Question, terms []term) (index.EvidenceResult, error) {
	match := matchFor(terms, false)
	result, err := r.index.Evidence(ctx, match, q.Folder, q.File, nil, 30, q.paths)
	if err != nil {
		return result, err
	}
	if len(result.Chunks) < 6 {
		match = matchFor(terms, true)
		result, err = r.index.Evidence(ctx, match, q.Folder, q.File, nil, 30, q.paths)
		if err != nil {
			return result, err
		}
	}
	if q.File != "" || len(result.Chunks) == 0 {
		return result, nil
	}
	var origins []string
	// Reserve room for relevant neighbours of the first results before
	// filling any remaining slots with direct matches.
	direct := min(24, len(result.Chunks))
	for _, candidate := range result.Chunks[:direct] {
		if q.permits(candidate.Path) && !slices.Contains(origins, candidate.Path) {
			origins = append(origins, candidate.Path)
		}
	}
	if len(origins) == 0 {
		return result, nil
	}
	linked, err := r.index.Evidence(ctx, match, q.Folder, "", origins, maxSources, q.paths)
	if err != nil {
		return result, err
	}
	if linked.Generation != result.Generation {
		return result, nil
	}
	combined := append(slices.Clone(result.Chunks[:direct]), linked.Chunks...)
	for _, candidate := range result.Chunks[direct:] {
		if len(combined) >= 30 {
			break
		}
		if !slices.ContainsFunc(combined, func(other index.EvidenceChunk) bool {
			return candidate.Path == other.Path && candidate.Ordinal == other.Ordinal
		}) {
			combined = append(combined, candidate)
		}
	}
	result.Chunks = combined
	result.Partial = result.Partial || linked.Partial
	return result, nil
}

func (r retrieval) readCandidates(ctx context.Context, q Question, candidates []index.EvidenceChunk, terms []term) ([]scoredSource, []string, error) {
	candidates = slices.Clone(candidates)
	sort.SliceStable(candidates, func(i, j int) bool { return candidates[i].Path < candidates[j].Path })
	var file document.Snapshot
	var lastPath string
	var changed []string
	var sources []scoredSource
	for _, hit := range candidates {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		if !q.permits(hit.Path) {
			continue
		}
		if hit.Path != lastPath {
			var err error
			file, err = r.files.Read(ctx, hit.Path)
			if err != nil && ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			lastPath = hit.Path
		}
		if file.Revision != hit.Revision || hit.Ordinal >= len(file.Chunks) || file.Chunks[hit.Ordinal].Hash != hit.Hash {
			if !slices.Contains(changed, hit.Path) {
				changed = append(changed, hit.Path)
			}
			continue
		}
		for _, source := range split(file, file.Chunks[hit.Ordinal]) {
			if scored := scoreSource(source, terms, hit.Score); scored.covered != 0 {
				sources = append(sources, scored)
			}
		}
	}
	return sources, changed, nil
}

func bestSources(ranked []scoredSource, singleFile bool) []Source {
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		switch {
		case a.identifiers != b.identifiers:
			return a.identifiers > b.identifiers
		case a.covered != b.covered:
			return a.covered > b.covered
		case a.score != b.score:
			return a.score < b.score
		case a.source.Path != b.source.Path:
			return a.source.Path < b.source.Path
		default:
			return a.source.start < b.source.start
		}
	})
	counts := make(map[string]int)
	var chosen []Source
	for _, hit := range ranked {
		source := hit.source
		if !singleFile && counts[source.Path] >= 2 {
			continue
		}
		if slices.ContainsFunc(chosen, func(previous Source) bool {
			if previous.Text == source.Text {
				return true
			}
			overlap := min(previous.start+len(previous.Text), source.start+len(source.Text)) - max(previous.start, source.start)
			return previous.Path == source.Path && overlap*2 > min(len(previous.Text), len(source.Text))
		}) {
			continue
		}
		counts[source.Path]++
		chosen = append(chosen, source)
		if len(chosen) == maxSources {
			break
		}
	}
	return chosen
}

func overview(file document.Snapshot) ([]Source, int, bool, error) {
	var fragments []Source
	for _, chunk := range file.Chunks {
		fragments = append(fragments, split(file, chunk)...)
	}
	if len(fragments) == 0 {
		return nil, 0, false, ErrEvidence
	}
	if len(fragments) <= maxSources {
		return fragments, len(fragments), false, nil
	}
	selected := make([]Source, 0, maxSources)
	for i := range maxSources {
		selected = append(selected, fragments[i*(len(fragments)-1)/(maxSources-1)])
	}
	return selected, len(fragments), false, nil
}

func split(file document.Snapshot, chunk document.Chunk) []Source {
	var parts []Source
	body := chunk.Body
	line := chunk.First
	column := columnAt(file.Text, chunk.Offset)
	for from := 0; from < len(body); {
		until := min(from+chunkBudget, len(body))
		if until < len(body) {
			window := body[from:until]
			at := strings.LastIndex(window, "\n\n")
			if at >= len(window)/2 {
				until = from + at + 2
			} else if at = strings.LastIndexByte(window, '\n'); at >= 0 {
				until = from + at + 1
			} else {
				for !utf8.RuneStart(body[until]) {
					until--
				}
			}
		}
		text := body[from:until]
		if strings.TrimSpace(text) != "" {
			parts = append(parts, fragment(file, text, chunk.Heading, chunk.Offset+from, line, column))
		}
		line += strings.Count(text, "\n")
		column = endColumn(text, column)
		from = until
	}
	return parts
}

func selected(file document.Snapshot, selection Selection) (Source, error) {
	text := selection.Text
	sum := sha256.Sum256([]byte(text))
	if !utf8.ValidString(text) || len(text) > maxSelection || strings.TrimSpace(text) == "" || strings.ContainsRune(text, '\r') ||
		selection.Start < 0 || selection.Start > vault.MaxText-len(text) || selection.FirstLine < 1 ||
		selection.FirstLine > selection.Start+1 || selection.Column < 1 || selection.Column > selection.Start+1 ||
		hex.EncodeToString(sum[:]) != selection.Digest {
		return Source{}, ErrQuestion
	}
	if file.Revision != selection.Revision {
		return Source{}, ErrChanged
	}
	column := selection.Column
	if !selection.Draft {
		if selection.Start+len(text) > len(file.Text) || file.Text[selection.Start:selection.Start+len(text)] != text ||
			strings.Count(file.Text[:selection.Start], "\n")+1 != selection.FirstLine {
			return Source{}, ErrChanged
		}
		column = columnAt(file.Text, selection.Start)
		if selection.Column != column {
			return Source{}, ErrChanged
		}
	}
	source := fragment(file, text, "", selection.Start, selection.FirstLine, column)
	source.Draft, source.EditSeq = selection.Draft, selection.EditSeq
	return source, nil
}

func fragment(file document.Snapshot, text, heading string, offset, line, column int) Source {
	return Source{Path: file.Path, Heading: heading, Text: text, Revision: file.Revision, FirstLine: line,
		LastLine: line + strings.Count(strings.TrimSuffix(text, "\n"), "\n"), Column: column,
		EndColumn: endColumn(text, column), start: offset}
}

func columnAt(text string, offset int) int {
	return endColumn(text[:offset], 1)
}

func endColumn(text string, initial int) int {
	if at := strings.LastIndexByte(text, '\n'); at >= 0 {
		return utf8.RuneCountInString(text[at+1:]) + 1
	}
	return initial + utf8.RuneCountInString(text)
}

func citationState(ctx context.Context, files files, source Source) (Citation, error) {
	original := source.Text
	if source.original != "" {
		original = source.original
	}
	result := Citation{Source: source, State: "current", Line: source.FirstLine, Column: source.Column, EndLine: source.FirstLine + strings.Count(original, "\n"), EndColumn: source.EndColumn}
	file, err := files.Read(ctx, source.Path)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return Citation{}, ctx.Err()
		case errors.Is(err, fs.ErrNotExist):
			result.State = "missing"
		default:
			result.State = "unavailable"
		}
		result.Line = 0
		return result, nil
	}
	result.CurrentRevision = file.Revision
	if source.Draft {
		result.State, result.Line = "draft", 0
		return result, nil
	}
	if file.Revision != source.Revision {
		result.State, result.Line = "changed", 0
		at := strings.Index(file.Text, original)
		if at >= 0 && at == strings.LastIndex(file.Text, original) {
			result.Line = strings.Count(file.Text[:at], "\n") + 1
			result.Column = columnAt(file.Text, at)
			result.EndLine = result.Line + strings.Count(original, "\n")
			result.EndColumn = endColumn(original, result.Column)
		}
	}
	return result, nil
}
