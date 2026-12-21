package vault

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"path"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"atlas/internal/bases"
	documents "atlas/internal/document"
	"github.com/google/uuid"
	"go.yaml.in/yaml/v3"
)

// PropertySaveInput identifies an explicit single scalar property write from a
// Bases table cell. The expected revision protects against concurrent edits.
type PropertySaveInput struct {
	FileID           string `json:"fileId"`
	ExpectedRevision string `json:"expectedRevision"`
	Key              string `json:"key"`
	Kind             string `json:"kind"` // string | number | boolean | date
	Value            string `json:"value"`
	OperationID      string `json:"operationId"`
}

// PendingEdits reports whether the note has unsaved editor buffer data or an
// unfinished recovery replacement that must block direct property writes.
func (w *Workspace) PendingEdits(fileID string) (draftID string, blocked bool, err error) {
	node, err := w.node(fileID)
	if err != nil {
		return "", false, err
	}
	draftID, blocked = w.busyReason(node.Path)
	return draftID, blocked, nil
}

// ReplayProperty returns the stored result of an already registered property
// operation before any revision checks, preserving operation idempotency.
func (w *Workspace) ReplayProperty(input PropertySaveInput) (Receipt, bool, error) {
	if !w.HasOperation(input.OperationID) {
		return Receipt{}, false, nil
	}
	op := w.operations[input.OperationID]
	if op.fingerprint != fingerprint("property", input.FileID, input.ExpectedRevision, input.Key, input.Kind, input.Value) {
		return Receipt{}, true, ErrOperation
	}
	op = w.reconcileOperation(input.OperationID, op)
	return op.receipt, true, op.err
}

// SaveProperty writes one top-level scalar YAML property using the same
// revision checks, recovery journal, durable replace verification and
// idempotent operation registry as Save. It never touches a dirty editor draft.
func (w *Workspace) SaveProperty(ctx context.Context, input PropertySaveInput) (Receipt, error) {
	if !validRevision(input.ExpectedRevision) || !validID(input.OperationID) ||
		!utf8.ValidString(input.Key) || input.Key == "" || len(input.Key) > 4096 {
		return Receipt{}, ErrOperation
	}
	if _, err := encodeTypedProperty(input.Kind, input.Value); err != nil {
		return Receipt{}, err
	}
	return w.runOperation(input.OperationID,
		fingerprint("property", input.FileID, input.ExpectedRevision, input.Key, input.Kind, input.Value),
		func() (Receipt, error) { return w.saveProperty(ctx, input) })
}

func (w *Workspace) saveProperty(ctx context.Context, input PropertySaveInput) (Receipt, error) {
	node, err := w.node(input.FileID)
	if err != nil {
		return Receipt{}, err
	}
	if node.Kind != "note" || !editable(node) {
		return Receipt{}, ErrReadOnly
	}
	dir, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return Receipt{}, err
	}
	defer dir.Close()
	name := path.Base(node.Path)
	raw, meta, err := boundedRead(dir, name, MaxText)
	if err != nil {
		return Receipt{}, err
	}
	node.ReadOnly = meta.ReadOnly || meta.Links != 1
	doc := document(node, raw)
	if doc.Revision != input.ExpectedRevision || meta.ID != node.identity {
		return Receipt{}, ErrConflict
	}
	if doc.ReadOnly {
		return Receipt{}, ErrReadOnly
	}
	if draftID, blocked := w.busyReason(node.Path); draftID != "" || blocked {
		return Receipt{}, ErrBusy
	}
	if doc.EOL == "MIXED" {
		return Receipt{}, ErrNormalize
	}
	encoded, err := encodeTypedProperty(input.Kind, input.Value)
	if err != nil {
		return Receipt{}, err
	}
	edit, err := propertyScalarEdit(doc.Text, input.Key, encoded)
	if err != nil {
		return Receipt{}, err
	}
	if edit.Start < 0 || edit.End < edit.Start || edit.End > len(doc.Text) || doc.Text[edit.Start:edit.End] != edit.Old {
		return Receipt{}, ErrProperty
	}
	next := doc.Text[:edit.Start] + edit.New + doc.Text[edit.End:]
	if len(next) > MaxText {
		return Receipt{}, ErrExceeded
	}
	if err := verifyPropertyEdit(node.Path, doc.Text, next, input.Key, input.Kind, input.Value); err != nil {
		return Receipt{}, err
	}
	if next == doc.Text {
		return Receipt{FileID: node.ID, Path: node.Path, Revision: doc.Revision, IndexState: "pendingRescan"}, nil
	}
	if err := ctx.Err(); err != nil {
		return Receipt{}, err
	}
	encodedBytes, err := encode(doc, next, "", raw)
	if err != nil {
		return Receipt{}, err
	}
	if len(encodedBytes) > MaxText {
		return Receipt{}, ErrExceeded
	}
	afterRevision := revision(encodedBytes)
	stem := tempPrefix + uuid.NewString()
	record := Recovery{ID: input.OperationID, Path: node.Path, ParentID: dir.Info.ID,
		Before: doc.Revision, After: afterRevision, Stage: stem + ".tmp", Backup: stem + ".bak"}
	if err := w.writeRecovery(record); err != nil {
		return Receipt{}, err
	}
	w.phase("journal")
	if err := stageFile(dir, record.Stage, encodedBytes); err != nil {
		w.finishRecovery(dir, record)
		return Receipt{}, err
	}
	w.phase("stage")
	current, now, err := boundedRead(dir, name, MaxText)
	if err != nil || now.ID != meta.ID || revision(current) != doc.Revision || now.Links != 1 {
		w.finishRecovery(dir, record)
		return Receipt{}, ErrConflict
	}
	if err := ctx.Err(); err != nil {
		w.finishRecovery(dir, record)
		return Receipt{}, err
	}
	replaceErr := w.replace(dir, name, record.Stage, record.Backup)
	w.phase("replace")
	final, actual, readErr := boundedRead(dir, name, MaxText)
	prior, _, backupErr := boundedRead(dir, record.Backup, MaxText)
	switch {
	case readErr == nil && backupErr == nil && revision(final) == record.After && revision(prior) == record.Before:
		node.identity = actual.ID
		w.nodes[node.ID] = node
		w.phase("cleanup")
		w.finishRecovery(dir, record)
		return Receipt{FileID: node.ID, Path: node.Path, Revision: record.After, IndexState: "pendingRescan"}, nil
	case replaceErr != nil && readErr == nil && revision(final) == record.Before && errors.Is(backupErr, fs.ErrNotExist):
		w.finishRecovery(dir, record)
		return Receipt{}, replaceErr
	default:
		// Preserve path/revision so Operation/GetOperation can reconcile a
		// confirmed replacement after a lost response without writing twice.
		return Receipt{FileID: node.ID, Path: node.Path, Revision: record.After, IndexState: "pendingRescan"}, ErrUncertain
	}
}

func encodeTypedProperty(kind, value string) (string, error) {
	if !utf8.ValidString(value) {
		return "", ErrProperty
	}
	switch kind {
	case "string":
		if strings.ContainsAny(value, "\r\n\x00") {
			return "", ErrProperty
		}
		for _, character := range value {
			if character < 32 && character != '\t' {
				return "", ErrProperty
			}
		}
		encoded, err := encodeYAMLValue(value)
		if err == nil && yamlScalarTag(encoded) == "!!str" {
			return encoded, nil
		}
		quoted := strconv.Quote(value)
		if yamlScalarTag(quoted) != "!!str" {
			return "", ErrProperty
		}
		return quoted, nil
	case "number":
		canonical, err := bases.ParseNumberText(value)
		if err != nil || canonical == "" {
			return "", ErrProperty
		}
		return canonical, nil
	case "boolean":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true":
			return "true", nil
		case "false":
			return "false", nil
		default:
			return "", ErrProperty
		}
	case "date":
		text := strings.TrimSpace(value)
		if len(text) != 10 {
			return "", ErrProperty
		}
		parsed, err := time.Parse("2006-01-02", text)
		if err != nil || parsed.Format("2006-01-02") != text {
			return "", ErrProperty
		}
		return text, nil
	default:
		return "", ErrProperty
	}
}

func yamlScalarTag(encoded string) string {
	var node yaml.Node
	if err := yaml.Unmarshal([]byte("k: "+encoded), &node); err != nil || len(node.Content) != 1 || len(node.Content[0].Content) < 2 {
		return ""
	}
	value := node.Content[0].Content[1]
	if value.Kind != yaml.ScalarNode {
		return ""
	}
	return value.ShortTag()
}

var simplePropertyKey = regexp.MustCompile(`^[\p{L}_][\p{L}\p{N}_-]*$`)

func encodePropertyKey(key string) (string, error) {
	if key == "" || strings.ContainsAny(key, "\r\n\x00") {
		return "", ErrProperty
	}
	for _, character := range key {
		if character < 32 {
			return "", ErrProperty
		}
	}
	lower := strings.ToLower(key)
	reserved := map[string]bool{"true": true, "false": true, "null": true, "~": true, "yes": true, "no": true,
		"on": true, "off": true, ".nan": true, ".inf": true, "-.inf": true}
	if simplePropertyKey.MatchString(key) && !reserved[lower] {
		return key, nil
	}
	return strconv.Quote(key), nil
}

func findMappingColon(line string) int {
	quote := byte(0)
	for index := 0; index < len(line); index++ {
		character := line[index]
		if quote != 0 {
			if quote == '"' && character == '\\' {
				index++
				continue
			}
			if character == quote {
				if quote == '\'' && index+1 < len(line) && line[index+1] == '\'' {
					index++
					continue
				}
				quote = 0
			}
			continue
		}
		switch character {
		case '"', '\'':
			quote = character
		case ':':
			return index
		}
	}
	return -1
}

func byteForRuneColumn(line string, column int) (int, bool) {
	if column < 0 {
		return 0, false
	}
	offset := 0
	for count := 0; offset < len(line) && count < column; count++ {
		_, size := utf8.DecodeRuneInString(line[offset:])
		if size == 0 {
			return 0, false
		}
		offset += size
	}
	return offset, true
}

func singleQuotedEnd(line string, start int) (int, bool) {
	if start >= len(line) || line[start] != '\'' {
		return 0, false
	}
	for index := start + 1; index < len(line); index++ {
		if line[index] != '\'' {
			continue
		}
		if index+1 < len(line) && line[index+1] == '\'' {
			index++
			continue
		}
		return index + 1, true
	}
	return 0, false
}

func doubleQuotedEnd(line string, start int) (int, bool) {
	if start >= len(line) || line[start] != '"' {
		return 0, false
	}
	for index := start + 1; index < len(line); index++ {
		if line[index] == '\\' {
			index++
			continue
		}
		if line[index] == '"' {
			return index + 1, true
		}
	}
	return 0, false
}

func commentStartIndex(text string) int {
	for index := 0; index < len(text); index++ {
		if text[index] == '#' && (index == 0 || text[index-1] == ' ' || text[index-1] == '\t') {
			return index
		}
	}
	return len(text)
}

// propertyScalarEdit computes a single byte-range edit in normalized text.
// Existing header and body bytes outside that range stay untouched.
func propertyScalarEdit(text, key, encoded string) (RefactorEdit, error) {
	fm := splitFrontMatter(text)
	lines := textLineSpans(text)
	if fm.present && !fm.valid {
		return RefactorEdit{}, ErrProperty
	}
	keyRaw, err := encodePropertyKey(key)
	if err != nil {
		return RefactorEdit{}, err
	}
	if !fm.present {
		insert := "---\n" + keyRaw + ": " + encoded + "\n---\n"
		return RefactorEdit{Start: 0, End: 0, Old: "", New: insert}, nil
	}
	source := fm.yamlText(text)
	if strings.TrimSpace(source) == "" {
		closing := lines[fm.closingLine]
		insert := keyRaw + ": " + encoded + "\n"
		return RefactorEdit{Start: closing.start, End: closing.start, Old: "", New: insert}, nil
	}
	var root, trailing yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader([]byte(source)))
	if err := decoder.Decode(&root); err != nil || len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode ||
		decoder.Decode(&trailing) != io.EOF || !validSafeYAML(&root, 0) {
		return RefactorEdit{}, ErrProperty
	}
	mapping := root.Content[0]
	foundKey, foundValue := false, (*yaml.Node)(nil)
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		keyNode, valueNode := mapping.Content[index], mapping.Content[index+1]
		if keyNode.Kind != yaml.ScalarNode {
			return RefactorEdit{}, ErrProperty
		}
		if keyNode.Value != key {
			continue
		}
		if foundKey {
			return RefactorEdit{}, ErrProperty
		}
		foundKey, foundValue = true, valueNode
	}
	if !foundKey {
		closing := lines[fm.closingLine]
		insert := keyRaw + ": " + encoded + "\n"
		return RefactorEdit{Start: closing.start, End: closing.start, Old: "", New: insert}, nil
	}
	if foundValue == nil || foundValue.Kind != yaml.ScalarNode || foundValue.Anchor != "" {
		return RefactorEdit{}, ErrProperty
	}
	style := foundValue.Style
	if style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 || strings.ContainsAny(foundValue.Value, "\r\n") {
		return RefactorEdit{}, ErrProperty
	}
	lineIndex := fm.firstYAML + foundValue.Line - 1
	if lineIndex < fm.firstYAML || lineIndex >= fm.closingLine {
		return RefactorEdit{}, ErrProperty
	}
	line := lines[lineIndex]
	lineText := line.text
	// Empty/null scalar values may occupy no bytes after the colon, including
	// an optional inline comment. Replace only that empty span.
	colon := findMappingColon(lineText)
	if colon < 0 {
		return RefactorEdit{}, ErrProperty
	}
	if foundValue.ShortTag() == "!!null" && foundValue.Value == "" {
		after := lineText[colon+1:]
		commentIndex := strings.IndexByte(after, '#')
		if commentIndex < 0 {
			commentIndex = len(after)
		}
		beforeComment := after[:commentIndex]
		if strings.TrimSpace(beforeComment) != "" {
			return RefactorEdit{}, ErrProperty
		}
		replacement := " " + encoded
		if commentIndex < len(after) {
			if beforeComment == "" {
				replacement += " "
			} else {
				replacement += beforeComment
			}
		}
		start := colon + 1
		end := colon + 1 + commentIndex
		return RefactorEdit{Start: line.start + start, End: line.start + end, Old: lineText[start:end], New: replacement}, nil
	}
	start, ok := byteForRuneColumn(lineText, foundValue.Column-1)
	if !ok || start > len(lineText) {
		return RefactorEdit{}, ErrProperty
	}
	var end int
	switch style {
	case yaml.DoubleQuotedStyle:
		end, ok = doubleQuotedEnd(lineText, start)
		if !ok {
			return RefactorEdit{}, ErrProperty
		}
	case yaml.SingleQuotedStyle:
		end, ok = singleQuotedEnd(lineText, start)
		if !ok {
			return RefactorEdit{}, ErrProperty
		}
	default:
		// Plain scalar: stop at a real comment or line end, then trim spaces.
		area := lineText[start:]
		comment := commentStartIndex(area)
		raw := strings.TrimRight(area[:comment], " \t")
		if raw == "" || raw != foundValue.Value {
			return RefactorEdit{}, ErrProperty
		}
		end = start + len(raw)
	}
	remainder := lineText[end:]
	trimmed := strings.TrimLeft(remainder, " \t")
	if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
		return RefactorEdit{}, ErrProperty
	}
	return RefactorEdit{Start: line.start + start, End: line.start + end, Old: lineText[start:end], New: encoded}, nil
}

func verifyPropertyEdit(filename, before, after, key, kind, value string) error {
	oldSnap := documents.Parse(filename, "md", []byte(before))
	newSnap := documents.Parse(filename, "md", []byte(after))
	if oldSnap.BaseInvalid || newSnap.BaseInvalid {
		return ErrProperty
	}
	desiredKind := map[string]string{
		"string": documents.PropertyString, "number": documents.PropertyNumber,
		"boolean": documents.PropertyBoolean, "date": documents.PropertyDate,
	}[kind]
	desired, present := newSnap.BaseProperties[key]
	if !present || desired.Kind != desiredKind {
		return ErrProperty
	}
	switch kind {
	case "string":
		if desired.Text != value {
			return ErrProperty
		}
	case "number":
		canonical, err := bases.ParseNumberText(value)
		if err != nil || desired.Text != canonical {
			return ErrProperty
		}
	case "boolean":
		if desired.Text != strings.ToLower(strings.TrimSpace(value)) {
			return ErrProperty
		}
	case "date":
		if desired.Text != strings.TrimSpace(value) {
			return ErrProperty
		}
	default:
		return ErrProperty
	}
	oldOther := map[string]documents.PropertyValue{}
	for oldKey, oldValue := range oldSnap.BaseProperties {
		if oldKey != key {
			oldOther[oldKey] = oldValue
		}
	}
	newOther := map[string]documents.PropertyValue{}
	for newKey, newValue := range newSnap.BaseProperties {
		if newKey != key {
			newOther[newKey] = newValue
		}
	}
	if !reflect.DeepEqual(oldOther, newOther) {
		return ErrProperty
	}
	return nil
}
