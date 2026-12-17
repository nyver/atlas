package gitversion

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestAutoCommitTemplate(t *testing.T) {
	saved := time.Date(2026, 12, 17, 14, 35, 9, 0, time.FixedZone("local", 3*60*60))
	const file = "Заметки/-Проект [1] {date}.md"
	for _, tc := range []struct {
		name, template, want string
		err                  error
	}{
		{"default", DefaultAutoCommitTemplate, "2026-12-17 14:35:09", nil},
		{"macros", "{{{file}}} — {path}", "{-Проект [1] {date}.md} — " + file, nil},
		{"literal", "Обновление", "Обновление", nil},
		{"unknown", "{branch}", "", ErrTemplateSyntax},
		{"unclosed", "{file", "", ErrTemplateSyntax},
		{"closing", "file}", "", ErrTemplateSyntax},
		{"NUL", "\x00", "", ErrTemplateSyntax},
		{"UTF-8", "\xff", "", ErrTemplateSyntax},
		{"empty", " \t", "", ErrTemplateEmpty},
		{"template size", strings.Repeat("я", maxCommitMessage/2+1), "", ErrTemplateSize},
		{"expanded size", strings.Repeat("{path}", maxCommitMessage/len(file)+1), "", ErrTemplateSize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := expandAutoCommit(tc.template, file, saved)
			if !errors.Is(err, tc.err) || got != tc.want {
				t.Fatalf("got %q, %v; want %q, %v", got, err, tc.want, tc.err)
			}
		})
	}
}
