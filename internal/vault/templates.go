package vault

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"atlas/internal/platform"
)

//go:embed builtin_templates/*.md
var builtinTemplateFS embed.FS

var (
	ErrTemplate        = errors.New("template unavailable")
	ErrTemplateSyntax  = errors.New("template syntax")
	ErrTemplateChanged = errors.New("template changed")
	ErrTemplateManual  = errors.New("template requires manual input")
)

type TemplateError struct {
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Offset  int    `json:"offset"`
	Message string `json:"message"`
}

func (e *TemplateError) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("строка %d, столбец %d: %s", e.Line, e.Column, e.Message)
	}
	return e.Message
}

func (e *TemplateError) Unwrap() error { return ErrTemplateSyntax }

type TemplateInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Title    string `json:"title"`
	Source   string `json:"source"`
	Path     string `json:"path,omitempty"`
	Revision string `json:"revision,omitempty"`
}

type TemplateSource struct {
	Info TemplateInfo `json:"info"`
	Text string       `json:"text"`
}

type CopyTemplateInput struct {
	TemplateID  string `json:"templateId"`
	Name        string `json:"name,omitempty"`
	OperationID string `json:"operationId"`
}

var builtinTemplateDefs = []struct {
	id, file, name, title string
}{
	{"builtin:adr", "builtin_templates/adr.md", "ADR.md", "ADR"},
	{"builtin:rfc", "builtin_templates/rfc.md", "RFC.md", "RFC"},
	{"builtin:hld", "builtin_templates/hld.md", "HLD.md", "HLD"},
	{"builtin:interview", "builtin_templates/interview.md", "Интервью.md", "Интервью"},
	{"builtin:postmortem", "builtin_templates/postmortem.md", "Постмортем.md", "Постмортем"},
}

func builtinList() []TemplateSource {
	result := make([]TemplateSource, 0, len(builtinTemplateDefs))
	for _, definition := range builtinTemplateDefs {
		raw, err := builtinTemplateFS.ReadFile(definition.file)
		if err != nil {
			panic(err)
		}
		text := string(raw)
		result = append(result, TemplateSource{
			Info: TemplateInfo{ID: definition.id, Name: definition.name, Title: definition.title,
				Source: "builtin", Revision: revision(raw)},
			Text: text,
		})
	}
	return result
}

func normalizeTemplateBytes(raw []byte) (string, error) {
	if len(raw) > MaxText {
		return "", ErrExceeded
	}
	content := raw
	if len(content) >= 3 && content[0] == 0xef && content[1] == 0xbb && content[2] == 0xbf {
		content = content[3:]
	}
	if !utf8.Valid(content) {
		return "", fmt.Errorf("%w: файл шаблона не является текстом UTF-8", ErrTemplateSyntax)
	}
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	return text, nil
}

func customTemplatePathAllowed(relative string) bool {
	return strings.EqualFold(path.Dir(relative), "Templates") &&
		strings.EqualFold(path.Ext(relative), ".md") && IndexPathAllowed(relative)
}

func (w *Workspace) ListTemplates(ctx context.Context) ([]TemplateInfo, error) {
	builtins := builtinList()
	result := make([]TemplateInfo, 0, len(builtins))
	for _, item := range builtins {
		result = append(result, item.Info)
	}
	folder, err := w.lookup("Templates")
	if errors.Is(err, fs.ErrNotExist) {
		return result, nil
	}
	if err != nil {
		if errors.Is(err, platform.ErrBoundary) {
			return nil, err
		}
		if errors.Is(err, fs.ErrNotExist) {
			return result, nil
		}
		return nil, err
	}
	if folder.Kind != "directory" {
		return result, nil
	}
	custom := []TemplateInfo{}
	cursor := ""
	for {
		page, err := w.List(ctx, folder.ID, cursor, 100)
		if err != nil {
			return nil, err
		}
		for _, node := range page.Items {
			if node.Kind != "note" || !strings.EqualFold(path.Ext(node.Name), ".md") || !customTemplatePathAllowed(node.Path) {
				continue
			}
			title := strings.TrimSuffix(node.Name, path.Ext(node.Name))
			info := TemplateInfo{ID: node.ID, Name: node.Name, Title: title, Source: "file", Path: node.Path}
			if raw, err := w.readTemplateRaw(node); err == nil {
				info.Revision = revision(raw)
			}
			custom = append(custom, info)
		}
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	slices.SortFunc(custom, func(a, b TemplateInfo) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return append(result, custom...), nil
}

func (w *Workspace) readTemplateRaw(node Node) ([]byte, error) {
	dir, err := w.directory(path.Dir(node.Path))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	raw, _, err := boundedRead(dir, path.Base(node.Path), MaxText)
	if err != nil {
		return nil, err
	}
	return raw, nil
}

func (w *Workspace) ReadTemplate(id string) (TemplateSource, error) {
	if strings.HasPrefix(id, "builtin:") {
		for _, item := range builtinList() {
			if item.Info.ID == id {
				return item, nil
			}
		}
		return TemplateSource{}, fmt.Errorf("%w: %s", ErrTemplate, id)
	}
	node, err := w.node(id)
	if err != nil {
		return TemplateSource{}, fmt.Errorf("%w: %v", ErrTemplate, err)
	}
	if node.Kind != "note" || !customTemplatePathAllowed(node.Path) {
		return TemplateSource{}, fmt.Errorf("%w: %s", ErrTemplate, node.Path)
	}
	raw, err := w.readTemplateRaw(node)
	if err != nil {
		return TemplateSource{}, fmt.Errorf("%w: %v", ErrTemplate, err)
	}
	text, err := normalizeTemplateBytes(raw)
	if err != nil {
		return TemplateSource{}, err
	}
	info := TemplateInfo{ID: node.ID, Name: node.Name, Title: strings.TrimSuffix(node.Name, path.Ext(node.Name)),
		Source: "file", Path: node.Path, Revision: revision(raw)}
	return TemplateSource{Info: info, Text: text}, nil
}

func (w *Workspace) CopyTemplate(ctx context.Context, input CopyTemplateInput) (NoteResult, error) {
	if !validID(input.OperationID) {
		return NoteResult{}, ErrOperation
	}
	fp := noteFingerprint("template.copy", input.TemplateID, input.Name)
	receipt, err := w.runOperation(input.OperationID, fp, func() (Receipt, error) {
		source, err := w.ReadTemplate(input.TemplateID)
		if err != nil {
			return Receipt{}, err
		}
		dir, err := w.ensureDirectory(ctx, "Templates")
		if err != nil {
			return Receipt{}, err
		}
		defer dir.Close()
		base := source.Info.Name
		if !strings.EqualFold(path.Ext(base), ".md") {
			base += ".md"
		}
		explicit := input.Name != ""
		if explicit {
			base = input.Name
			if !strings.EqualFold(path.Ext(base), ".md") {
				base += ".md"
			}
			if !validName(base) || !allowedName(base) {
				return Receipt{}, ErrName
			}
		}
		stem := strings.TrimSuffix(base, path.Ext(base))
		candidate := base
		for attempt := 0; attempt < 1000; attempt++ {
			relative := path.Join("Templates", candidate)
			if attempt > 0 {
				candidate = fmt.Sprintf("%s (%d).md", stem, attempt+1)
				relative = path.Join("Templates", candidate)
			}
			if !validName(candidate) || !allowedName(candidate) {
				return Receipt{}, ErrName
			}
			receipt, err := w.publishNew(ctx, dir, relative, []byte(source.Text))
			if err == nil {
				return receipt, nil
			}
			if errors.Is(err, fs.ErrExist) {
				if explicit {
					return Receipt{}, err
				}
				continue
			}
			return Receipt{}, err
		}
		return Receipt{}, ErrTarget
	})
	if err != nil {
		return NoteResult{}, err
	}
	node, err := w.node(receipt.FileID)
	if err != nil {
		node, err = w.lookup(receipt.Path)
		if err != nil {
			return NoteResult{}, err
		}
	}
	return NoteResult{Node: node, Revision: receipt.Revision, Created: receipt.Created}, nil
}
