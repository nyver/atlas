package document

import (
	"bytes"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// Command is a user AI command declared in a note's YAML frontmatter. The
// body after the frontmatter is the system prompt; it is never executed.
type Command struct {
	Name     string `json:"name"`
	Scope    string `json:"scope"`
	Provider string `json:"provider"`
	Mode     string `json:"mode"`
	Prompt   string `json:"prompt"`
	Reason   string `json:"reason"`
}

var (
	commandModes     = []string{"question", "edit", "review", "generate", "diagram", "change-review"}
	commandScopes    = []string{"selection", "current-document", "current-folder", "vault"}
	commandProviders = []string{"local", "router"}
)

// parseCommand recognises a command candidate when at least two of the four
// header keys are present, so ordinary notes with a lone "name" stay notes.
func parseCommand(yamlText []byte, invalid bool, body string) *Command {
	if invalid || len(bytes.TrimSpace(yamlText)) == 0 {
		return nil
	}
	var root, trailing yaml.Node
	decoder := yaml.NewDecoder(bytes.NewReader(yamlText))
	if err := decoder.Decode(&root); err != nil || len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode ||
		decoder.Decode(&trailing) != io.EOF || !validYAML(&root, 0) {
		return nil
	}
	values := map[string]string{}
	entries := root.Content[0].Content
	for i := 0; i+1 < len(entries); i += 2 {
		switch entries[i].Value {
		case "name", "scope", "provider", "mode":
			values[entries[i].Value] = scalar(entries[i+1])
		}
	}
	if len(values) < 2 {
		return nil
	}
	command := &Command{Name: values["name"], Scope: values["scope"], Provider: values["provider"], Mode: values["mode"],
		Prompt: strings.TrimSpace(body)}
	for _, field := range []struct{ key, value string }{{"name", command.Name}, {"scope", command.Scope},
		{"provider", command.Provider}, {"mode", command.Mode}} {
		if field.value == "" {
			command.Reason = "нет обязательного поля " + field.key
			return command
		}
	}
	if len(command.Name) > 128 || !utf8.ValidString(command.Name) || strings.TrimSpace(command.Name) != command.Name ||
		strings.IndexFunc(command.Name, unicode.IsControl) != -1 {
		command.Reason = "недопустимое имя команды"
		return command
	}
	if !slices.Contains(commandScopes, command.Scope) {
		command.Reason = "неподдерживаемое значение scope"
		return command
	}
	if !slices.Contains(commandProviders, command.Provider) {
		command.Reason = "неподдерживаемое значение provider"
		return command
	}
	if !slices.Contains(commandModes, command.Mode) {
		command.Reason = "неподдерживаемое значение mode"
		return command
	}
	if command.Prompt == "" {
		command.Reason = "пустой промпт"
	}
	return command
}
