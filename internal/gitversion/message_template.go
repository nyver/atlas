package gitversion

import (
	"errors"
	"path"
	"strings"
	"time"
	"unicode/utf8"
)

const DefaultAutoCommitTemplate = "{date} {time}"
const maxCommitMessage = 16 << 10

var (
	ErrTemplateSyntax = errors.New("invalid commit message template")
	ErrTemplateEmpty  = errors.New("empty commit message")
	ErrTemplateSize   = errors.New("commit message exceeds template limit")
)

func PreviewAutoCommit(template string) (string, error) {
	return expandAutoCommit(template, "Заметки/Проект.md", time.Date(2026, 12, 17, 14, 35, 9, 0, time.Local))
}

func expandAutoCommit(template, filePath string, savedAt time.Time) (string, error) {
	if len(template) > maxCommitMessage {
		return "", ErrTemplateSize
	}
	if !utf8.ValidString(template) || strings.ContainsRune(template, 0) {
		return "", ErrTemplateSyntax
	}
	var message strings.Builder
	for len(template) > 0 {
		i := strings.IndexAny(template, "{}")
		if i < 0 {
			message.WriteString(template)
			break
		}
		message.WriteString(template[:i])
		template = template[i:]
		switch {
		case strings.HasPrefix(template, "{{"), strings.HasPrefix(template, "}}"):
			message.WriteByte(template[0])
			template = template[2:]
		case template[0] == '{':
			macro, rest, closed := strings.Cut(template[1:], "}")
			if !closed {
				return "", ErrTemplateSyntax
			}
			switch macro {
			case "date":
				message.WriteString(savedAt.Format(time.DateOnly))
			case "time":
				message.WriteString(savedAt.Format(time.TimeOnly))
			case "file":
				message.WriteString(path.Base(filePath))
			case "path":
				message.WriteString(filePath)
			default:
				return "", ErrTemplateSyntax
			}
			template = rest
		default:
			return "", ErrTemplateSyntax
		}
		if message.Len() > maxCommitMessage {
			return "", ErrTemplateSize
		}
	}
	if message.Len() > maxCommitMessage {
		return "", ErrTemplateSize
	}
	if strings.TrimSpace(message.String()) == "" {
		return "", ErrTemplateEmpty
	}
	return message.String(), nil
}
