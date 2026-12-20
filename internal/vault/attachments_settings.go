package vault

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
)

const (
	DefaultAttachmentTemplate = "{date}-{id}"
	attachmentHistoryLimit    = 50
)

var ErrAttachmentSettings = errors.New("invalid attachment settings")

// AttachmentSettings is the per-profile configuration of the destination
// folder and the base name template for newly imported attachments.
type AttachmentSettings struct {
	Folder   string   `json:"folder"`
	Template string   `json:"template"`
	Folders  []string `json:"folders,omitempty"`
}

func DefaultAttachmentSettings() AttachmentSettings {
	return AttachmentSettings{
		Folder:   Attachments,
		Template: DefaultAttachmentTemplate,
		Folders:  []string{Attachments},
	}
}

// AttachmentFolderValid reports whether folder is a safe relative path made of
// allowed Windows names without service or reserved directories.
func AttachmentFolderValid(folder string) bool {
	if folder == "" || len(folder) > 1024 || path.Clean(folder) != folder || strings.HasPrefix(folder, "/") ||
		strings.HasSuffix(folder, "/") || strings.ContainsAny(folder, "\\\x00:") {
		return false
	}
	for _, part := range strings.Split(folder, "/") {
		if part == "" || part == "." || part == ".." || !validName(part) || !allowedName(part) {
			return false
		}
		if strings.EqualFold(part, "Templates") {
			return false
		}
	}
	return true
}

// ValidateAttachmentTemplate checks template syntax and every expansion
// against representative source and note names.
func ValidateAttachmentTemplate(template string) error {
	if template == "" || len(template) > 180 || strings.ContainsAny(template, "/\\:\x00") ||
		strings.TrimSpace(template) != template || strings.HasSuffix(template, ".") || strings.HasSuffix(template, " ") {
		return ErrAttachmentSettings
	}
	expanded, err := expandAttachmentTemplate(template, "Заметка", "файл",
		time.Date(2028, 2, 29, 12, 0, 0, 0, time.Local), "0123456789ab")
	if err != nil {
		return ErrAttachmentSettings
	}
	if strings.TrimSpace(expanded) == "" || strings.HasSuffix(expanded, ".") || strings.HasSuffix(expanded, " ") ||
		strings.ContainsAny(expanded, "/\\:\x00<>\"|?*") || !validName(expanded) {
		return ErrAttachmentSettings
	}
	// Reserved device names are tested with a concrete extension because
	// Windows treats "NUL.txt" as a device as well.
	if !allowedName(expanded + ".bin") {
		return ErrAttachmentSettings
	}
	return nil
}

func ValidateAttachmentSettings(settings AttachmentSettings) error {
	if !AttachmentFolderValid(settings.Folder) {
		return ErrAttachmentSettings
	}
	for _, folder := range settings.Folders {
		if !AttachmentFolderValid(folder) {
			return ErrAttachmentSettings
		}
	}
	return ValidateAttachmentTemplate(settings.Template)
}

func normalizeAttachmentFolders(current string, groups ...[]string) []string {
	result := []string{Attachments}
	keys := map[string]bool{strings.ToLower(Attachments): true}
	add := func(folder string) {
		if !AttachmentFolderValid(folder) {
			return
		}
		key := strings.ToLower(folder)
		if keys[key] {
			return
		}
		keys[key] = true
		result = append(result, folder)
	}
	for _, group := range groups {
		for _, folder := range group {
			add(folder)
		}
	}
	if current != "" && !strings.EqualFold(current, Attachments) {
		key := strings.ToLower(current)
		// Keep the current folder at the front after the standard folder.
		if keys[key] {
			for index := 1; index < len(result); index++ {
				if strings.EqualFold(result[index], current) {
					copy(result[2:index+1], result[1:index])
					result[1] = current
					break
				}
			}
		} else {
			add(current)
		}
	}
	if len(result) > attachmentHistoryLimit {
		result = result[:attachmentHistoryLimit]
	}
	return result
}

func ReadAttachmentSettings(home string) (AttachmentSettings, error) {
	result := DefaultAttachmentSettings()
	fields, err := ReadConfig(home)
	if err != nil {
		return result, err
	}
	raw, present := fields["attachments"]
	if !present {
		return result, nil
	}
	var stored struct {
		Folder   *string  `json:"folder"`
		Template *string  `json:"template"`
		Folders  []string `json:"folders"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return result, ErrConfig
	}
	if stored.Folder != nil {
		result.Folder = *stored.Folder
	}
	if stored.Template != nil {
		result.Template = *stored.Template
	}
	if stored.Folders != nil {
		result.Folders = stored.Folders
	}
	if err := ValidateAttachmentSettings(result); err != nil {
		return DefaultAttachmentSettings(), fmt.Errorf("%w: %v", ErrConfig, err)
	}
	result.Folders = normalizeAttachmentFolders(result.Folder, result.Folders)
	return result, nil
}

func WriteAttachmentSettings(home string, settings AttachmentSettings) error {
	if err := ValidateAttachmentSettings(settings); err != nil {
		return err
	}
	fields, err := ReadConfig(home)
	if err != nil {
		return err
	}
	if fields == nil {
		fields = map[string]json.RawMessage{"schemaVersion": json.RawMessage("1")}
	}
	if _, present := fields["schemaVersion"]; !present {
		fields["schemaVersion"] = json.RawMessage("1")
	}
	previous, _ := ReadAttachmentSettings(home)
	settings.Folders = normalizeAttachmentFolders(settings.Folder, previous.Folders, settings.Folders)
	encoded, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	fields["attachments"] = encoded
	return WriteConfig(home, fields)
}

// ResetAttachmentSettings restores the default destination and template while
// preserving the known folder history and unrelated profile sections.
func ResetAttachmentSettings(home string) (AttachmentSettings, error) {
	previous, _ := ReadAttachmentSettings(home)
	next := DefaultAttachmentSettings()
	next.Folders = normalizeAttachmentFolders(next.Folder, previous.Folders, []string{previous.Folder})
	if err := WriteAttachmentSettings(home, next); err != nil {
		return AttachmentSettings{}, err
	}
	return ReadAttachmentSettings(home)
}

// ExpandAttachmentTemplate substitutes the four supported placeholders. The
// same function validates templates, shows previews and calculates imports.
func ExpandAttachmentTemplate(template, noteName, sourceName string, now time.Time, id string) (string, error) {
	if err := ValidateAttachmentTemplate(template); err != nil {
		return "", err
	}
	if sourceName == "" {
		sourceName = "clipboard"
	}
	noteStem := path.Base(noteName)
	noteStem = strings.TrimSuffix(noteStem, path.Ext(noteStem))
	if noteStem == "" || noteStem == "." {
		noteStem = "note"
	}
	sourceBase := path.Base(sourceName)
	sourceStem := strings.TrimSuffix(sourceBase, path.Ext(sourceBase))
	if sourceStem == "" {
		sourceStem = "clipboard"
	}
	id = strings.ToLower(id)
	if len(id) > 12 {
		id = id[:12]
	}
	if id == "" {
		id = "000000000000"
	}
	expanded, err := expandAttachmentTemplate(template, noteStem, sourceStem, now, id)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(expanded) == "" || strings.HasSuffix(expanded, ".") || strings.HasSuffix(expanded, " ") ||
		!validName(expanded) || strings.ContainsAny(expanded, `/\:`) {
		return "", ErrAttachmentSettings
	}
	return expanded, nil
}

func expandAttachmentTemplate(template, note, name string, now time.Time, id string) (string, error) {
	var out strings.Builder
	for index := 0; index < len(template); {
		character := template[index]
		if character == '}' {
			return "", ErrAttachmentSettings
		}
		if character != '{' {
			if unicode.IsControl(rune(character)) {
				return "", ErrAttachmentSettings
			}
			out.WriteByte(character)
			index++
			continue
		}
		end := strings.IndexByte(template[index:], '}')
		if end < 0 {
			return "", ErrAttachmentSettings
		}
		token := template[index+1 : index+end]
		switch token {
		case "date":
			out.WriteString(localDate(now))
		case "id":
			out.WriteString(id)
		case "note":
			out.WriteString(note)
		case "name":
			out.WriteString(name)
		default:
			return "", ErrAttachmentSettings
		}
		index += end + 1
	}
	return out.String(), nil
}

// attachmentID derives a stable 12-character id from the operation ID so a
// prepared plan and the confirmed import agree without extra session state.
func attachmentID(operationID string) string {
	if parsed, err := uuid.Parse(operationID); err == nil && parsed != uuid.Nil {
		hex := strings.ReplaceAll(parsed.String(), "-", "")
		if len(hex) >= 12 {
			return hex[:12]
		}
	}
	clean := strings.ToLower(strings.ReplaceAll(operationID, "-", ""))
	var out strings.Builder
	for _, character := range clean {
		if out.Len() == 12 {
			break
		}
		if character >= '0' && character <= '9' || character >= 'a' && character <= 'f' {
			out.WriteRune(character)
		}
	}
	for out.Len() < 12 {
		out.WriteByte('0')
	}
	return out.String()
}

func attachmentStem(relative string) string {
	base := path.Base(relative)
	return strings.TrimSuffix(base, path.Ext(base))
}

func ExampleAttachmentName(settings AttachmentSettings, sourceName string, now time.Time, id string) (string, error) {
	if err := ValidateAttachmentSettings(settings); err != nil {
		return "", err
	}
	ext := path.Ext(sourceName)
	if ext == "" {
		ext = ".bin"
	}
	base, err := ExpandAttachmentTemplate(settings.Template, "Заметка", sourceName, now, id)
	if err != nil {
		return "", err
	}
	return path.Join(settings.Folder, base+ext), nil
}
