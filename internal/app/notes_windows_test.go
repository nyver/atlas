package app

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

type countingTransport struct{ calls int }

func (c *countingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	c.calls++
	return nil, os.ErrInvalid
}

func writeNotesFile(t *testing.T, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func readNotesFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestNotesSettingsTemplatesAppFlow(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	sourcePath := filepath.Join(root, "Заметка.md")
	sourceText := "---\nowner: Анна\ncount: 3\n---\n# Заметка\n\nисходный текст\n"
	writeNotesFile(t, sourcePath, sourceText)
	templatePath := filepath.Join(root, "Templates", "ADR.md")
	writeNotesFile(t, templatePath, "---\nowner: \"{{yaml.owner}}\"\ncreated: \"{{date}}\"\n---\n# {{name}}\n\nПапка: {{folder}}\n\n{{selection}}\n\n{{yaml.owner}}\n")
	dayTemplate := "Templates/Day.md"
	writeNotesFile(t, filepath.Join(root, dayTemplate), "# {{date}}\n{{name}}\n{{folder}}\n")
	if err := os.MkdirAll(filepath.Join(root, "Проекты"), 0700); err != nil {
		t.Fatal(err)
	}
	transport := &countingTransport{}
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	a.assistantTransport = transport
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}

	settings := require(t, a.NotesSettings(ref))
	if settings.Settings != vault.DefaultNotesSettings() || settings.Hotkey.Registered || settings.Hotkey.Configured != "" {
		t.Fatalf("initial notes settings: %+v", settings)
	}
	expectCode(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: "../YYYY-MM-DD.md", CaptureDestination: vault.CaptureInbox,
	}), "INVALID_DAILY_MASK")
	expectCode(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: "elsewhere",
	}), "INVALID_DESTINATION")
	expectCode(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
		Hotkey: "Ctrl+",
	}), "INVALID_HOTKEY")
	expectCode(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, CaptureDestination: vault.CaptureInbox,
		DailyTemplate: "ADR.md",
	}), "TEMPLATE_MANUAL")
	if got := require(t, a.NotesSettings(ref)); got.Settings != vault.DefaultNotesSettings() {
		t.Fatalf("rejected settings changed profile: %+v", got)
	}
	updated := require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: "Dnevnik/YYYY-MM-DD.md", DailyTemplate: "Day.md",
		CaptureDestination: vault.CaptureToday,
	}))
	if updated.Settings.DailyMask != "Dnevnik/YYYY-MM-DD.md" || updated.Settings.DailyTemplate != "Day.md" ||
		updated.Settings.CaptureDestination != vault.CaptureToday {
		t.Fatalf("updated settings: %+v", updated)
	}

	list := require(t, a.ListTemplates(ref))
	if len(list) != 7 {
		t.Fatalf("template list = %d: %+v", len(list), list)
	}
	var custom vault.TemplateInfo
	for _, item := range list {
		if item.Source == "file" && item.Path == "Templates/ADR.md" {
			custom = item
		}
	}
	if custom.ID == "" || custom.Revision == "" {
		t.Fatalf("custom template missing: %+v", list)
	}

	prepared := require(t, a.PrepareTemplate(TemplatePrepareRequest{
		SessionRef: ref, TemplateID: custom.ID, SourceText: sourceText,
	}))
	if prepared.Template.ID != custom.ID || prepared.Template.Revision == "" ||
		len(prepared.Fields) != 1 || prepared.Fields[0].Key != "owner" ||
		!prepared.Fields[0].Available || prepared.Fields[0].Value != "Анна" ||
		!prepared.Inspection.UsesSelection || !prepared.Inspection.UsesName || !prepared.Inspection.UsesFolder {
		t.Fatalf("prepare result: %+v", prepared)
	}
	create := TemplateCreateRequest{
		SessionRef: ref, OperationID: uuid.NewString(), TemplateID: custom.ID,
		ExpectedRevision: custom.Revision, ParentPath: "Проекты", Name: "Очередь",
		Selection: "см. {{name}}", YAMLValues: map[string]string{"owner": "Лев"},
	}
	created := require(t, a.CreateFromTemplate(create))
	if created.Node.Path != "Проекты/Очередь.md" || !created.Created || created.Revision == "" {
		t.Fatalf("created note: %+v", created)
	}
	content := readNotesFile(t, filepath.Join(root, "Проекты", "Очередь.md"))
	for _, expected := range []string{"owner: \"Лев\"", "# Очередь", "Папка: Проекты", "см. {{name}}"} {
		if !strings.Contains(content, expected) {
			t.Fatalf("created content missing %q:\n%s", expected, content)
		}
	}
	if got := readNotesFile(t, sourcePath); got != sourceText {
		t.Fatal("source buffer file changed")
	}
	replay := require(t, a.CreateFromTemplate(create))
	if replay.Node.ID != created.Node.ID || replay.Revision != created.Revision {
		t.Fatalf("replay differs: %+v, %+v", replay, created)
	}
	changed := create
	changed.Name = "Другая"
	expectCode(t, a.CreateFromTemplate(changed), "INVALID_OPERATION")
	if _, err := os.Stat(filepath.Join(root, "Проекты", "Другая.md")); !os.IsNotExist(err) {
		t.Fatalf("changed replay created a file: %v", err)
	}

	// Editing the saved template changes its revision and rejects stale confirmation.
	writeNotesFile(t, templatePath, "---\nowner: \"{{yaml.owner}}\"\n---\n# {{name}}\n\nИзменено\n")
	stale := create
	stale.OperationID = uuid.NewString()
	stale.Name = "Новая"
	expectCode(t, a.CreateFromTemplate(stale), "TEMPLATE_CHANGED")
	if _, err := os.Stat(filepath.Join(root, "Проекты", "Новая.md")); !os.IsNotExist(err) {
		t.Fatalf("stale template created a file: %v", err)
	}
	fresh := require(t, a.PrepareTemplate(TemplatePrepareRequest{
		SessionRef: ref, TemplateID: custom.ID, SourceText: sourceText,
	}))
	if fresh.Template.Revision == custom.Revision {
		t.Fatal("template revision did not change")
	}
	stale.ExpectedRevision = fresh.Template.Revision
	stale.OperationID = uuid.NewString()
	recreated := require(t, a.CreateFromTemplate(stale))
	if !strings.Contains(readNotesFile(t, filepath.Join(root, "Проекты", "Новая.md")), "Изменено") {
		t.Fatalf("fresh template not applied: %+v", recreated)
	}

	// Git read-only mode blocks template writes but still allows choosing a template.
	a.mu.Lock()
	a.current.gitUnsafe = true
	a.mu.Unlock()
	readOnly := create
	readOnly.OperationID = uuid.NewString()
	readOnly.Name = "Запрещена"
	expectCode(t, a.CreateFromTemplate(readOnly), "GIT_UNCERTAIN")
	expectCode(t, a.CopyTemplate(TemplateCopyRequest{
		SessionRef: ref, TemplateID: "builtin:rfc", OperationID: uuid.NewString(),
	}), "GIT_UNCERTAIN")
	if _, err := os.Stat(filepath.Join(root, "Проекты", "Запрещена.md")); !os.IsNotExist(err) {
		t.Fatalf("read-only mode created a file: %v", err)
	}
	require(t, a.PrepareTemplate(TemplatePrepareRequest{SessionRef: ref, TemplateID: "builtin:adr", SourceText: sourceText}))
	a.mu.Lock()
	a.current.gitUnsafe = false
	a.mu.Unlock()

	copied := require(t, a.CopyTemplate(TemplateCopyRequest{
		SessionRef: ref, TemplateID: "builtin:adr", OperationID: uuid.NewString(),
	}))
	if copied.Node.Path != "Templates/ADR (2).md" || !strings.Contains(readNotesFile(t, filepath.Join(root, "Templates", "ADR (2).md")), "{{name}}") {
		t.Fatalf("copied builtin: %+v", copied)
	}
	if !strings.Contains(readNotesFile(t, templatePath), "Изменено") {
		t.Fatal("copy overwrote the user template")
	}

	oldRef := ref
	require(t, a.CloseVault(ref))
	expectCode(t, a.NotesSettings(oldRef), "SESSION_CLOSED")
	expectCode(t, a.ListTemplates(oldRef), "SESSION_CLOSED")
	expectCode(t, a.PrepareTemplate(TemplatePrepareRequest{SessionRef: oldRef, TemplateID: "builtin:adr"}), "SESSION_CLOSED")
	expectCode(t, a.CreateFromTemplate(TemplateCreateRequest{
		SessionRef: oldRef, OperationID: uuid.NewString(), TemplateID: "builtin:adr",
		ParentPath: "Проекты", Name: "Старая",
	}), "SESSION_CLOSED")
	if transport.calls != 0 {
		t.Fatalf("template commands contacted assistant: %d", transport.calls)
	}
}
