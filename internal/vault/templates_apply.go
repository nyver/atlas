package vault

import (
	"context"
	"fmt"
	"path"
	"strings"

	"atlas/internal/platform"
)

type CreateFromTemplateInput struct {
	ParentPath       string            `json:"parentPath"`
	Name             string            `json:"name"`
	TemplateID       string            `json:"templateId"`
	ExpectedRevision string            `json:"expectedRevision,omitempty"`
	Selection        string            `json:"selection"`
	YAMLValues       map[string]string `json:"yamlValues,omitempty"`
	OperationID      string            `json:"operationId"`
}

type NoteResult struct {
	Node     Node   `json:"node"`
	Revision string `json:"revision"`
	Created  bool   `json:"created"`
}

func normalizeParentPath(parent string) (string, error) {
	if parent == "" || parent == "." {
		return ".", nil
	}
	if !IndexPathAllowed(parent) {
		return "", platform.ErrBoundary
	}
	return parent, nil
}

func (w *Workspace) CreateFromTemplate(ctx context.Context, input CreateFromTemplateInput) (NoteResult, error) {
	if len(input.Selection) > MaxText {
		return NoteResult{}, ErrExceeded
	}
	if !validID(input.OperationID) {
		return NoteResult{}, ErrOperation
	}
	values := make(map[string]string, len(input.YAMLValues))
	for key, value := range input.YAMLValues {
		values[key] = value
	}
	fp := noteFingerprint("template.create", input.TemplateID, input.ExpectedRevision, input.ParentPath,
		input.Name, input.Selection, values)
	receipt, err := w.runOperation(input.OperationID, fp, func() (Receipt, error) {
		parent, err := normalizeParentPath(input.ParentPath)
		if err != nil {
			return Receipt{}, err
		}
		name := input.Name
		if !validName(name) {
			return Receipt{}, ErrName
		}
		if objectKind(name, platform.Info{}) != "note" {
			name += ".md"
		}
		if !allowedName(name) {
			return Receipt{}, ErrName
		}
		source, err := w.ReadTemplate(input.TemplateID)
		if err != nil {
			return Receipt{}, err
		}
		if input.ExpectedRevision != "" && input.ExpectedRevision != source.Info.Revision {
			return Receipt{}, ErrTemplateChanged
		}
		if input.ExpectedRevision == "" && source.Info.Source == "file" {
			return Receipt{}, ErrTemplateChanged
		}
		dir, err := w.directory(parent)
		if err != nil {
			return Receipt{}, err
		}
		defer dir.Close()
		if err := ctx.Err(); err != nil {
			return Receipt{}, err
		}
		folder := ""
		if parent != "." {
			folder = parent
		}
		stem := strings.TrimSuffix(name, path.Ext(name))
		rendered, err := RenderTemplate(source.Text, TemplateContext{
			Date: localDate(w.nowTime()), Name: stem, Folder: folder,
			Selection: input.Selection, YAML: values,
		})
		if err != nil {
			return Receipt{}, err
		}
		if err := ctx.Err(); err != nil {
			return Receipt{}, err
		}
		return w.publishNew(ctx, dir, path.Join(parent, name), []byte(rendered))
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

func (w *Workspace) readDailyTemplate(name string) (TemplateSource, error) {
	if !validTemplateFileName(name) {
		return TemplateSource{}, ErrDailyTemplate
	}
	node, err := w.lookup(path.Join("Templates", name))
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

func (w *Workspace) ValidateDailyTemplate(name string) error {
	if name == "" {
		return nil
	}
	source, err := w.readDailyTemplate(name)
	if err != nil {
		return err
	}
	inspection, err := InspectTemplate(source.Text)
	if err != nil {
		return err
	}
	if inspection.UsesSelection || len(inspection.YAMLKeys) > 0 {
		return fmt.Errorf("%w: доступны только {{date}}, {{name}} и {{folder}}", ErrTemplateManual)
	}
	return nil
}

func (w *Workspace) RenderDailyContent(templateName, date, name, folder string) (string, error) {
	if templateName == "" {
		return "", nil
	}
	if err := w.ValidateDailyTemplate(templateName); err != nil {
		return "", err
	}
	source, err := w.readDailyTemplate(templateName)
	if err != nil {
		return "", err
	}
	return RenderTemplate(source.Text, TemplateContext{Date: date, Name: name, Folder: folder})
}
