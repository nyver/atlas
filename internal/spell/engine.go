package spell

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var (
	ErrDictionary = errors.New("spell dictionary unavailable")
	ErrLanguage   = errors.New("unsupported spell language")
)

//go:embed data/*
var dataFiles embed.FS

type DictionaryInfo struct {
	Language      string `json:"language"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	License       string `json:"license"`
	File          string `json:"file"`
	SHA256        string `json:"sha256"`
	Words         int    `json:"words"`
	Normalization string `json:"normalization"`
}

type Manifest struct {
	SchemaVersion int              `json:"schemaVersion"`
	Engine        string           `json:"engine"`
	EngineVersion string           `json:"engineVersion"`
	Dictionaries  []DictionaryInfo `json:"dictionaries"`
}

type Finding struct {
	Word        string   `json:"word"`
	Start       int      `json:"start"`
	End         int      `json:"end"`
	Line        int      `json:"line"`
	Column      int      `json:"column"`
	Suggestions []string `json:"suggestions"`
}

type CheckResult struct {
	Findings []Finding `json:"findings"`
}

type Engine struct {
	mu       sync.RWMutex
	manifest Manifest
	words    map[string]map[string]struct{}
}

func NormalizeWord(word string) string {
	normalized := norm.NFC.String(strings.ToLower(strings.TrimSpace(word)))
	normalized = strings.ReplaceAll(normalized, "ё", "е")
	return normalized
}

func Load() (*Engine, error) {
	raw, err := dataFiles.ReadFile("data/manifest.json")
	if err != nil {
		return nil, errors.Join(ErrDictionary, err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil || manifest.SchemaVersion != 1 || manifest.Engine != "atlas-spell" {
		return nil, ErrDictionary
	}
	engine := &Engine{manifest: manifest, words: map[string]map[string]struct{}{}}
	for _, info := range manifest.Dictionaries {
		content, err := dataFiles.ReadFile("data/" + info.File)
		if err != nil {
			return nil, errors.Join(ErrDictionary, err)
		}
		sum := sha256.Sum256(content)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), info.SHA256) {
			return nil, ErrDictionary
		}
		set := map[string]struct{}{}
		for _, line := range strings.Split(string(content), "\n") {
			word := NormalizeWord(line)
			if word != "" {
				set[word] = struct{}{}
			}
		}
		if info.Words > 0 && len(set) != info.Words {
			return nil, ErrDictionary
		}
		engine.words[info.Language] = set
	}
	for _, language := range []string{"ru", "en"} {
		if len(engine.words[language]) == 0 {
			return nil, ErrDictionary
		}
	}
	return engine, nil
}

func (e *Engine) Manifest() Manifest {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.manifest
}

func containsCyrillic(value string) bool {
	for _, r := range value {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

func containsLatin(value string) bool {
	for _, r := range value {
		if unicode.Is(unicode.Latin, r) {
			return true
		}
	}
	return false
}

func languageFor(word string) string {
	if containsCyrillic(word) {
		return "ru"
	}
	if containsLatin(word) {
		return "en"
	}
	return ""
}

func (e *Engine) Correct(word string, custom map[string]struct{}) bool {
	normalized := NormalizeWord(word)
	if normalized == "" {
		return true
	}
	if _, ok := custom[normalized]; ok {
		return true
	}
	language := languageFor(normalized)
	if language == "" {
		return true
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	_, ok := e.words[language][normalized]
	return ok
}

func levenshtein(left, right []rune) int {
	if len(left) == 0 {
		return len(right)
	}
	if len(right) == 0 {
		return len(left)
	}
	previous := make([]int, len(right)+1)
	current := make([]int, len(right)+1)
	for index := range previous {
		previous[index] = index
	}
	for i, l := range left {
		current[0] = i + 1
		for j, r := range right {
			cost := 1
			if l == r {
				cost = 0
			}
			current[j+1] = min3(current[j]+1, previous[j+1]+1, previous[j]+cost)
		}
		previous, current = current, previous
	}
	return previous[len(right)]
}

func min3(a, b, c int) int {
	if b < a {
		a = b
	}
	if c < a {
		a = c
	}
	return a
}

func matchCase(suggestion, original string) string {
	runes := []rune(original)
	if len(runes) == 0 {
		return suggestion
	}
	suggestionRunes := []rune(suggestion)
	if unicode.IsUpper(runes[0]) && len(suggestionRunes) > 0 && unicode.IsLower(suggestionRunes[0]) {
		suggestionRunes[0] = unicode.ToUpper(suggestionRunes[0])
	}
	return string(suggestionRunes)
}

func (e *Engine) Suggest(word string, custom map[string]struct{}, limit int) []string {
	normalized := NormalizeWord(word)
	language := languageFor(normalized)
	if language == "" {
		return []string{}
	}
	if limit <= 0 {
		limit = 8
	}
	type candidate struct {
		word     string
		distance int
	}
	candidates := make([]candidate, 0, 32)
	seen := map[string]bool{}
	e.mu.RLock()
	for value := range e.words[language] {
		seen[value] = true
		distance := levenshtein([]rune(normalized), []rune(value))
		candidates = append(candidates, candidate{word: value, distance: distance})
	}
	e.mu.RUnlock()
	for value := range custom {
		if seen[value] || languageFor(value) != language {
			continue
		}
		seen[value] = true
		distance := levenshtein([]rune(normalized), []rune(value))
		candidates = append(candidates, candidate{word: value, distance: distance})
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].distance != candidates[j].distance {
			return candidates[i].distance < candidates[j].distance
		}
		return candidates[i].word < candidates[j].word
	})
	best := candidates[0].distance
	maxDistance := best + 1
	if best > 3 {
		maxDistance = best
	}
	result := make([]string, 0, limit)
	for _, item := range candidates {
		if item.distance > maxDistance || len(result) >= limit {
			break
		}
		// Avoid obviously unrelated suggestions when the input is very different.
		if best > 0 && item.distance > best+1 && item.distance > len([]rune(normalized))/2 {
			continue
		}
		result = append(result, matchCase(item.word, word))
	}
	return result
}

func markByteRange(mask []bool, text string, from, to int) {
	if from < 0 {
		from = 0
	}
	if to > len(text) {
		to = len(text)
	}
	for index := from; index < to && index < len(mask); index++ {
		mask[index] = true
	}
}

func lineSpans(text string) [][2]int {
	spans := make([][2]int, 0, 16)
	start := 0
	for index := 0; index <= len(text); index++ {
		if index == len(text) || text[index] == '\n' {
			end := index
			if end > start && text[end-1] == '\r' {
				end--
			}
			spans = append(spans, [2]int{start, end})
			start = index + 1
		}
	}
	return spans
}

func protectedMask(text string) []bool {
	mask := make([]bool, len(text))
	lines := lineSpans(text)
	frontEnd := -1
	if len(lines) > 0 {
		first := strings.TrimSpace(text[lines[0][0]:lines[0][1]])
		if first == "---" {
			for index := 1; index < len(lines); index++ {
				if strings.TrimSpace(text[lines[index][0]:lines[index][1]]) == "---" {
					frontEnd = index
					break
				}
			}
		}
	}
	if frontEnd >= 0 {
		markByteRange(mask, text, 0, lines[frontEnd][1])
	}
	fence := ""
	for index, span := range lines {
		if index <= frontEnd {
			continue
		}
		line := text[span[0]:span[1]]
		trimmed := strings.TrimLeft(line, " \t")
		if fence != "" {
			markByteRange(mask, text, span[0], span[1])
			if strings.HasPrefix(strings.TrimSpace(trimmed), fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fence = trimmed[:3]
			markByteRange(mask, text, span[0], span[1])
			continue
		}
		if strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") || strings.HasPrefix(trimmed, "[") &&
			strings.Contains(trimmed, "]:") {
			markByteRange(mask, text, span[0], span[1])
		}
	}
	// Inline code spans.
	for index := 0; index < len(text); {
		if text[index] != '`' || mask[index] {
			index++
			continue
		}
		run := 1
		for index+run < len(text) && text[index+run] == '`' {
			run++
		}
		closing := strings.Index(text[index+run:], strings.Repeat("`", run))
		if closing < 0 {
			markByteRange(mask, text, index, index+run)
			index += run
			continue
		}
		end := index + run + closing + run
		markByteRange(mask, text, index, end)
		index = end
	}
	// HTML comments and tags.
	for index := 0; index < len(text); {
		if text[index] != '<' || mask[index] {
			index++
			continue
		}
		if strings.HasPrefix(text[index:], "<!--") {
			end := strings.Index(text[index+4:], "-->")
			if end >= 0 {
				markByteRange(mask, text, index, index+4+end+3)
				index += 4 + end + 3
				continue
			}
		}
		end := strings.IndexByte(text[index:], '>')
		if end > 0 && end < 500 {
			markByteRange(mask, text, index, index+end+1)
			index += end + 1
			continue
		}
		index++
	}
	// Wiki links are navigation metadata, not prose.
	for index := 0; index < len(text); {
		if index+1 < len(text) && text[index] == '[' && text[index+1] == '[' && !mask[index] {
			end := strings.Index(text[index+2:], "]]")
			if end >= 0 {
				markByteRange(mask, text, index, index+2+end+2)
				index += 2 + end + 2
				continue
			}
		}
		index++
	}
	// Markdown link/image destinations.
	for index := 0; index+1 < len(text); {
		if text[index] == ']' && text[index+1] == '(' && !mask[index] {
			depth := 0
			end := len(text)
			for cursor := index + 1; cursor < len(text) && text[cursor] != '\n'; cursor++ {
				if text[cursor] == '(' {
					depth++
				} else if text[cursor] == ')' {
					depth--
					if depth == 0 {
						end = cursor + 1
						break
					}
				}
			}
			markByteRange(mask, text, index+1, end)
			index = end
			continue
		}
		index++
	}
	// Bare URLs and email addresses.
	for index := 0; index < len(text); {
		if mask[index] || !(text[index] == 'h' || text[index] == 'H' || text[index] == 'w' || text[index] == 'W' || text[index] == 'm' || text[index] == 'M') {
			index++
			continue
		}
		rest := text[index:]
		matched := 0
		lower := strings.ToLower(rest)
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") ||
			strings.HasPrefix(lower, "mailto:") || strings.HasPrefix(lower, "www.") {
			for cursor := 0; cursor < len(rest); cursor++ {
				if rest[cursor] == ' ' || rest[cursor] == '\t' || rest[cursor] == '\n' || rest[cursor] == '\r' {
					break
				}
				matched = cursor + 1
			}
		}
		if matched > 0 {
			markByteRange(mask, text, index, index+matched)
			index += matched
			continue
		}
		index++
	}
	for _, span := range lines {
		line := text[span[0]:span[1]]
		for offset := 0; offset < len(line); offset++ {
			if mask[span[0]+offset] || line[offset] != '@' {
				continue
			}
			start := offset
			for start > 0 && (unicode.IsLetter(rune(line[start-1])) || unicode.IsDigit(rune(line[start-1])) ||
				line[start-1] == '.' || line[start-1] == '_' || line[start-1] == '-' || line[start-1] == '+') {
				start--
			}
			end := offset + 1
			for end < len(line) && (unicode.IsLetter(rune(line[end])) || unicode.IsDigit(rune(line[end])) ||
				line[end] == '.' || line[end] == '-' || line[end] == '_') {
				end++
			}
			if start < offset && end > offset+1 && strings.Contains(line[offset+1:end], ".") {
				markByteRange(mask, text, span[0]+start, span[0]+end)
			}
		}
	}
	return mask
}

func utf16Offset(text string, byteOffset int) int {
	if byteOffset <= 0 {
		return 0
	}
	if byteOffset > len(text) {
		byteOffset = len(text)
	}
	return len(utf16.Encode([]rune(text[:byteOffset])))
}

func lineColumn(text string, byteOffset int) (int, int) {
	if byteOffset > len(text) {
		byteOffset = len(text)
	}
	line := 1
	lastNewline := -1
	for index := 0; index < byteOffset; index++ {
		if text[index] == '\n' {
			line++
			lastNewline = index
		}
	}
	column := len(utf16.Encode([]rune(text[lastNewline+1:byteOffset]))) + 1
	return line, column
}

func (e *Engine) CheckText(ctx interface{ Err() error }, text, language string, customWords []string) (CheckResult, error) {
	if language != "" && language != "auto" && language != "ru" && language != "en" {
		return CheckResult{}, ErrLanguage
	}
	if len(text) > 5*1024*1024 || !utf8.ValidString(text) {
		return CheckResult{}, ErrDictionary
	}
	custom := map[string]struct{}{}
	for _, word := range customWords {
		if normalized := NormalizeWord(word); normalized != "" {
			custom[normalized] = struct{}{}
		}
	}
	mask := protectedMask(text)
	result := CheckResult{Findings: []Finding{}}
	for index := 0; index < len(text); {
		if ctx != nil && index%4096 == 0 {
			if err := ctx.Err(); err != nil {
				return CheckResult{}, err
			}
		}
		if mask[index] {
			index++
			continue
		}
		r, size := utf8.DecodeRuneInString(text[index:])
		if !unicode.IsLetter(r) {
			index += size
			continue
		}
		start := index
		index += size
		for index < len(text) && !mask[index] {
			next, nextSize := utf8.DecodeRuneInString(text[index:])
			if !unicode.IsLetter(next) && next != '\'' && next != '’' && next != '-' {
				break
			}
			index += nextSize
		}
		end := index
		word := strings.TrimRight(text[start:end], "-'’")
		end = start + len(word)
		if word == "" {
			continue
		}
		if language == "ru" && !containsCyrillic(word) {
			continue
		}
		if language == "en" && !containsLatin(word) {
			continue
		}
		if e.Correct(word, custom) {
			continue
		}
		line, column := lineColumn(text, start)
		result.Findings = append(result.Findings, Finding{
			Word: word, Start: utf16Offset(text, start), End: utf16Offset(text, end),
			Line: line, Column: column, Suggestions: e.Suggest(word, custom, 8),
		})
	}
	return result, nil
}
