package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

func readWorkflowFile(t *testing.T, a *App, ref SessionRef, relative string) string {
	t.Helper()
	node, err := a.current.vault.Lookup(relative)
	if err != nil {
		t.Fatalf("lookup %s: %v", relative, err)
	}
	doc := require(t, a.ReadFile(FileRequest{SessionRef: ref, FileID: node.ID}))
	return doc.Text
}

func TestFullNotesWorkflowSurvivesReopen(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	sourceText := "# Источник\n\nТекст для выделения.\n"
	writeNotesFile(t, filepath.Join(root, "00 Главная.md"), sourceText)
	writeNotesFile(t, filepath.Join(root, "Templates", "Day.md"), "# День {{date}}\n\n{{name}}\n")
	a := New(t.Context(), home, &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	waitIndex(t, a, ref)
	require(t, a.SetNotesSettings(NotesSettingsRequest{
		SessionRef: ref, DailyMask: vault.DefaultDailyMask, DailyTemplate: "Day.md",
		CaptureDestination: vault.CaptureInbox,
	}))

	// ADR from the active selection, followed by an edit saved through the normal protocol.
	const selectionMarker = "выделениеADRTerm"
	const editMarker = "правкаADRСохранена"
	const todayMarker = "дневнойЗахватТермин"
	const inboxMarker = "инбоксЗахватТермин"
	prepared := require(t, a.PrepareTemplate(TemplatePrepareRequest{
		SessionRef: ref, TemplateID: "builtin:adr", SourceText: sourceText,
	}))
	adrOp := uuid.NewString()
	adr := require(t, a.CreateFromTemplate(TemplateCreateRequest{
		SessionRef: ref, OperationID: adrOp, TemplateID: prepared.Template.ID,
		ExpectedRevision: prepared.Template.Revision, ParentPath: "", Name: "ADR очереди",
		Selection: selectionMarker, YAMLValues: map[string]string{},
	}))
	waitSearchPath(t, a, ref, selectionMarker, adr.Node.Path)
	adrDoc := readWorkflowFile(t, a, ref, adr.Node.Path)
	if !strings.Contains(adrDoc, selectionMarker) || !strings.Contains(adrDoc, "## Контекст") ||
		!strings.Contains(adrDoc, "## Решение") || !strings.Contains(adrDoc, "## Последствия") {
		t.Fatalf("ADR content:\n%s", adrDoc)
	}
	doc := require(t, a.ReadFile(FileRequest{SessionRef: ref, FileID: adr.Node.ID}))
	edited := doc.Text + "\n" + editMarker + "\n"
	require(t, a.SaveFile(SaveRequest{SessionRef: ref, SaveInput: vault.SaveInput{
		FileID: adr.Node.ID, ExpectedRevision: doc.Revision, Text: edited,
		EditSeq: 1, OperationID: uuid.NewString(),
	}}))
	waitSearchPath(t, a, ref, editMarker, adr.Node.Path)

	// Open today creates the daily note with the template; captures fill both destinations.
	openOp := uuid.NewString()
	daily := require(t, a.OpenToday(OpenTodayRequest{SessionRef: ref, OperationID: openOp}))
	if !daily.Created || !strings.HasPrefix(daily.Node.Path, "Daily/") || !strings.HasSuffix(daily.Node.Path, ".md") {
		t.Fatalf("daily creation: %+v", daily)
	}
	if content := readWorkflowFile(t, a, ref, daily.Node.Path); !strings.Contains(content, "# День ") {
		t.Fatalf("daily template missing: %q", content)
	}
	// Prepare after OpenToday sees the existing daily note and append protocol.
	todayOp := uuid.NewString()
	plan := require(t, a.PrepareCapture(CapturePrepareRequest{
		SessionRef: ref, OperationID: todayOp, Destination: vault.CaptureToday,
	}))
	if !plan.Exists || plan.Path != daily.Node.Path {
		t.Fatalf("daily capture plan: %+v", plan)
	}
	todayReq := CaptureRequest{
		SessionRef: ref, OperationID: todayOp, Destination: vault.CaptureToday, Text: todayMarker,
	}
	require(t, a.CaptureText(todayReq))
	require(t, a.CaptureText(todayReq))
	waitSearchPath(t, a, ref, todayMarker, daily.Node.Path)
	dailyContent := readWorkflowFile(t, a, ref, daily.Node.Path)
	if strings.Count(dailyContent, todayMarker) != 1 || strings.Count(dailyContent, "# День ") != 1 {
		t.Fatalf("daily duplicate or missing content:\n%s", dailyContent)
	}

	inboxOp := uuid.NewString()
	inboxPlan := require(t, a.PrepareCapture(CapturePrepareRequest{
		SessionRef: ref, OperationID: inboxOp, Destination: vault.CaptureInbox,
	}))
	inbox := require(t, a.CaptureText(CaptureRequest{
		SessionRef: ref, OperationID: inboxOp, Destination: vault.CaptureInbox, Text: inboxMarker,
	}))
	if !inbox.Created || inbox.Node.Path != inboxPlan.Path {
		t.Fatalf("inbox capture: %+v", inbox)
	}
	require(t, a.CaptureText(CaptureRequest{
		SessionRef: ref, OperationID: inboxOp, Destination: vault.CaptureInbox, Text: inboxMarker,
	}))
	waitSearchPath(t, a, ref, inboxMarker, inbox.Node.Path)
	entries, err := os.ReadDir(filepath.Join(root, "Inbox"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("inbox files: %v, %v", entries, err)
	}
	if got := readWorkflowFile(t, a, ref, inbox.Node.Path); got != inboxMarker {
		t.Fatalf("inbox content: %q", got)
	}
	if got := readWorkflowFile(t, a, ref, "00 Главная.md"); got != sourceText {
		t.Fatalf("source changed: %q", got)
	}

	// No document body reaches diagnostic logs.
	logsDir := filepath.Join(home, "vaults", opened.VaultID, "logs")
	logs, err := os.ReadDir(logsDir)
	if err != nil || len(logs) == 0 {
		t.Fatalf("diagnostic logs unavailable: %v, %v", logs, err)
	}
	for _, entry := range logs {
		data, err := os.ReadFile(filepath.Join(logsDir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{selectionMarker, editMarker, todayMarker, inboxMarker, sourceText} {
			if strings.Contains(string(data), marker) {
				t.Fatalf("log %s contains document text", entry.Name())
			}
		}
	}

	// Reopen the same profile and confirm files, edits, search results and uniqueness.
	require(t, a.CloseVault(ref))
	reopened := require(t, a.OpenRecent(RecentRequest{VaultID: opened.VaultID})).Session
	if reopened.SessionID == opened.SessionID || reopened.VaultID != opened.VaultID {
		t.Fatalf("reopened session: %+v", reopened)
	}
	ref = SessionRef{reopened.SessionID}
	waitIndex(t, a, ref)
	for marker, path := range map[string]string{
		selectionMarker: adr.Node.Path, editMarker: adr.Node.Path,
		todayMarker: daily.Node.Path, inboxMarker: inbox.Node.Path,
	} {
		waitSearchPath(t, a, ref, marker, path)
	}
	reopenedADR := readWorkflowFile(t, a, ref, adr.Node.Path)
	if !strings.Contains(reopenedADR, selectionMarker) || !strings.Contains(reopenedADR, editMarker) {
		t.Fatalf("ADR edits lost after reopen:\n%s", reopenedADR)
	}
	reopenedDaily := readWorkflowFile(t, a, ref, daily.Node.Path)
	if strings.Count(reopenedDaily, todayMarker) != 1 || strings.Count(reopenedDaily, "# День ") != 1 {
		t.Fatalf("daily duplicates after reopen:\n%s", reopenedDaily)
	}
	if got := readWorkflowFile(t, a, ref, inbox.Node.Path); got != inboxMarker {
		t.Fatalf("inbox changed after reopen: %q", got)
	}
	settings := require(t, a.NotesSettings(ref))
	if settings.Settings.DailyTemplate != "Day.md" || settings.Settings.CaptureDestination != vault.CaptureInbox {
		t.Fatalf("profile settings lost: %+v", settings)
	}
}
