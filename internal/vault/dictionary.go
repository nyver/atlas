package vault

import (
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"
)

const (
	dictionaryVersion  = 1
	maxDictionaryWords = 5000
)

var (
	ErrDictionaryProfile = errors.New("dictionary profile damaged")
	ErrDictionaryWord    = errors.New("invalid dictionary word")
	ErrDictionaryMissing = errors.New("dictionary word not found")
	ErrDictionaryStale   = errors.New("dictionary revision is stale")
)

type DictionaryCatalog struct {
	Revision string   `json:"revision"`
	Words    []string `json:"words"`
}

type dictionaryFile struct {
	Version  int      `json:"schemaVersion"`
	Revision string   `json:"revision"`
	Words    []string `json:"words"`
}

func normalizeDictionaryWord(word string) (string, bool) {
	normalized := norm.NFC.String(strings.ToLower(strings.TrimSpace(word)))
	if normalized == "" || len([]rune(normalized)) > 100 {
		return "", false
	}
	letters := 0
	for _, character := range normalized {
		switch {
		case unicode.IsLetter(character):
			letters++
		case unicode.IsMark(character), character == '-', character == '\'', character == '’':
		default:
			return "", false
		}
	}
	if letters == 0 {
		return "", false
	}
	return normalized, true
}

func (w *Workspace) readDictionaryFile() (dictionaryFile, error) {
	file := dictionaryFile{Version: dictionaryVersion, Words: []string{}}
	err := ReadJSON(filepath.Join(w.DataDir, "dictionary.json"), &file)
	if errors.Is(err, fs.ErrNotExist) {
		return dictionaryFile{Version: dictionaryVersion, Words: []string{}}, nil
	}
	if err != nil || file.Version != dictionaryVersion || len(file.Words) > maxDictionaryWords {
		return dictionaryFile{}, ErrDictionaryProfile
	}
	if file.Words == nil {
		file.Words = []string{}
	}
	seen := map[string]bool{}
	cleaned := make([]string, 0, len(file.Words))
	for _, word := range file.Words {
		normalized, ok := normalizeDictionaryWord(word)
		if !ok || seen[normalized] {
			return dictionaryFile{}, ErrDictionaryProfile
		}
		seen[normalized] = true
		cleaned = append(cleaned, normalized)
	}
	if !slices.IsSorted(cleaned) {
		slices.Sort(cleaned)
	}
	file.Words = cleaned
	return file, nil
}

func (w *Workspace) writeDictionaryFile(file dictionaryFile) error {
	file.Version = dictionaryVersion
	if file.Words == nil {
		file.Words = []string{}
	}
	slices.Sort(file.Words)
	return WriteJSON(filepath.Join(w.DataDir, "dictionary.json"), file)
}

func dictionaryCatalog(file dictionaryFile) DictionaryCatalog {
	words := append([]string(nil), file.Words...)
	if words == nil {
		words = []string{}
	}
	return DictionaryCatalog{Revision: file.Revision, Words: words}
}

func (w *Workspace) Dictionary() (DictionaryCatalog, error) {
	w.dictionaryMu.Lock()
	defer w.dictionaryMu.Unlock()
	file, err := w.readDictionaryFile()
	if err != nil {
		return DictionaryCatalog{Words: []string{}}, err
	}
	return dictionaryCatalog(file), nil
}

func (w *Workspace) AddDictionaryWord(word, expectedRevision string) (DictionaryCatalog, error) {
	w.dictionaryMu.Lock()
	defer w.dictionaryMu.Unlock()
	normalized, ok := normalizeDictionaryWord(word)
	if !ok {
		return DictionaryCatalog{Words: []string{}}, ErrDictionaryWord
	}
	file, err := w.readDictionaryFile()
	if err != nil {
		return DictionaryCatalog{Words: []string{}}, err
	}
	if expectedRevision != file.Revision {
		return DictionaryCatalog{Words: []string{}}, ErrDictionaryStale
	}
	if slices.Contains(file.Words, normalized) {
		return dictionaryCatalog(file), nil
	}
	if len(file.Words) >= maxDictionaryWords {
		return DictionaryCatalog{Words: []string{}}, ErrExceeded
	}
	file.Words = append(file.Words, normalized)
	slices.Sort(file.Words)
	file.Revision = uuid.NewString()
	if err := w.writeDictionaryFile(file); err != nil {
		return DictionaryCatalog{Words: []string{}}, err
	}
	return dictionaryCatalog(file), nil
}

func (w *Workspace) RemoveDictionaryWord(word, expectedRevision string) (DictionaryCatalog, error) {
	w.dictionaryMu.Lock()
	defer w.dictionaryMu.Unlock()
	normalized, ok := normalizeDictionaryWord(word)
	if !ok {
		return DictionaryCatalog{Words: []string{}}, ErrDictionaryWord
	}
	file, err := w.readDictionaryFile()
	if err != nil {
		return DictionaryCatalog{Words: []string{}}, err
	}
	if expectedRevision != file.Revision {
		return DictionaryCatalog{Words: []string{}}, ErrDictionaryStale
	}
	index := slices.Index(file.Words, normalized)
	if index < 0 {
		return DictionaryCatalog{Words: []string{}}, ErrDictionaryMissing
	}
	file.Words = append(file.Words[:index], file.Words[index+1:]...)
	file.Revision = uuid.NewString()
	if err := w.writeDictionaryFile(file); err != nil {
		return DictionaryCatalog{Words: []string{}}, err
	}
	return dictionaryCatalog(file), nil
}
