package app

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	export "atlas/internal/export"
	"atlas/internal/testutil"
	"github.com/google/uuid"
)

type appExportRenderer struct {
	fail bool
}

func (r *appExportRenderer) Identity(context.Context) (string, error) { return "app-export-test", nil }

func (r *appExportRenderer) Render(ctx context.Context, engine, source string) ([]byte, int, int, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, 0, err
	}
	if r.fail {
		return nil, 0, 0, errors.New("render failure")
	}
	img := image.NewRGBA(image.Rect(0, 0, 8, 6))
	for y := 0; y < 6; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, color.RGBA{80, 120, 200, 255})
		}
	}
	var buffer bytes.Buffer
	if err := png.Encode(&buffer, img); err != nil {
		return nil, 0, 0, err
	}
	return buffer.Bytes(), 8, 6, nil
}

func newExportTestApp(t *testing.T, root string, dialogs *testDialogs, configure func(*export.Options)) *App {
	t.Helper()
	app := New(t.Context(), testutil.TempProfile(t), dialogs, false)
	t.Cleanup(func() { Shutdown(app) })
	app.configureExport = func(options *export.Options) {
		if options.Root != root {
			return
		}
		options.Renderer = &appExportRenderer{}
		options.ToPDF = func(ctx context.Context, html []byte) ([]byte, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if !strings.Contains(string(html), "Content-Security-Policy") {
				return nil, export.ErrPDFUnavailable
			}
			return []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\ntrailer\n<<>>\n%%EOF\n"), nil
		}
		options.ShowPrint = func(ctx context.Context, html []byte) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			return "dialog_opened", nil
		}
		if configure != nil {
			configure(options)
		}
	}
	return app
}

func waitExportView(t *testing.T, a *App, ref SessionRef, taskID string) ExportTaskView {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		view := require(t, a.ExportTaskStatus(ExportTaskRequest{SessionRef: ref, TaskID: taskID}))
		if view.State != export.StateRunning {
			return view
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("export task %s did not finish", taskID)
	return ExportTaskView{}
}

func TestPrivacyBridgeRevisionReviewAndReset(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Личное"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Открытая.md"), []byte("# Открытая\n"), 0600); err != nil {
		t.Fatal(err)
	}
	dialog := &testDialogs{directory: root}
	a := New(t.Context(), testutil.TempProfile(t), dialog, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	empty := require(t, a.PrivacySettings(ref))
	if empty.Configured || len(empty.Folders) != 0 || empty.Revision != "" {
		t.Fatalf("empty privacy view: %+v", empty)
	}
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 20}))
	var personal string
	for _, item := range page.Items {
		if item.Name == "Личное" {
			personal = item.ID
		}
	}
	if personal == "" {
		t.Fatal("private folder missing from listing")
	}
	expectCode(t, a.AddPrivateFolder(AddPrivateFolderRequest{SessionRef: ref, FolderID: "not-a-uuid", ExpectedRevision: ""}), "INVALID_OPERATION")
	expectCode(t, a.AddPrivateFolder(AddPrivateFolderRequest{SessionRef: ref, FolderID: uuid.NewString(), ExpectedRevision: ""}), "FILE_MISSING")
	updated := require(t, a.AddPrivateFolder(AddPrivateFolderRequest{SessionRef: ref, FolderID: personal, ExpectedRevision: ""}))
	if len(updated.Folders) != 1 || updated.Folders[0].Path != "Личное" || updated.Revision == "" {
		t.Fatalf("added private folder: %+v", updated)
	}
	expectCode(t, a.RemovePrivateFolder(RemovePrivateFolderRequest{SessionRef: ref, Path: "Личное", ExpectedRevision: ""}), "PRIVACY_STALE")
	if err := os.RemoveAll(filepath.Join(root, "Личное")); err != nil {
		t.Fatal(err)
	}
	review := require(t, a.PrivacySettings(ref))
	if !review.NeedsReview || review.Folders[0].Problem != "missing" {
		t.Fatalf("missing folder not reported: %+v", review)
	}
	// Export is blocked until the rule is explicitly reviewed.
	start := require(t, a.BeginNoteExport(ExportNoteRequest{SessionRef: ref, FileID: noteIDByName(t, a, ref, session.RootID, "Открытая.md"), Format: export.FormatPrint}))
	blocked := waitExportView(t, a, ref, start.ID)
	if blocked.State != export.StateFailed || blocked.Error == nil || blocked.Error.Code != "PRIVACY_REVIEW_REQUIRED" {
		t.Fatalf("privacy review did not block bridge export: %+v", blocked)
	}
	removed := require(t, a.RemovePrivateFolder(RemovePrivateFolderRequest{SessionRef: ref, Path: "Личное", ExpectedRevision: review.Revision}))
	if removed.NeedsReview || len(removed.Folders) != 0 {
		t.Fatalf("remove review: %+v", removed)
	}
	// Damaged file is never overwritten implicitly; explicit reset preserves it.
	if err := os.WriteFile(filepath.Join(a.profiles.Home, "vaults", session.VaultID, "privacy.json"), []byte("{broken"), 0600); err != nil {
		t.Fatal(err)
	}
	expectCode(t, a.PrivacySettings(ref), "PRIVACY_DAMAGED")
	if reset := a.ResetPrivacy(ResetPrivacyRequest{SessionRef: ref, Confirm: false}); reset.OK || reset.Error == nil {
		t.Fatal("reset without confirmation accepted")
	}
	reset := require(t, a.ResetPrivacy(ResetPrivacyRequest{SessionRef: ref, Confirm: true}))
	if len(reset.Folders) != 0 || reset.NeedsReview {
		t.Fatalf("reset privacy: %+v", reset)
	}
	entries, err := os.ReadDir(filepath.Join(a.profiles.Home, "vaults", session.VaultID))
	if err != nil {
		t.Fatal(err)
	}
	backedUp := false
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "privacy.json.damaged-") {
			backedUp = true
		}
	}
	if !backedUp {
		t.Fatal("damaged privacy settings were not preserved")
	}
}

func noteIDByName(t *testing.T, a *App, ref SessionRef, dirID, name string) string {
	t.Helper()
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: dirID, Limit: 100}))
	for _, item := range page.Items {
		if item.Name == name {
			return item.ID
		}
	}
	t.Fatalf("node %q not found", name)
	return ""
}

func TestExportBridgeDestinationsTasksAndIdempotence(t *testing.T) {
	root, outDir := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "Заметка.md"), []byte("# Заметка\n\nТекст.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "A"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"A/one.md": "# Один\n", "A/two.md": "# Два\n", "B.md": "# B\n"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dialog := &testDialogs{directory: root}
	a := newExportTestApp(t, root, dialog, nil)
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	noteID := noteIDByName(t, a, ref, session.RootID, "Заметка.md")

	// Destination paths cross the bridge only via system dialogs.
	expectCode(t, a.ChooseNoteExportDestination(NoteExportDestinationRequest{SessionRef: ref, FileID: noteID, Format: "exe"}), "INVALID_OPERATION")
	expectCode(t, a.ChooseNoteExportDestination(NoteExportDestinationRequest{SessionRef: ref, FileID: uuid.NewString(), Format: "html"}), "FILE_MISSING")
	dialog.exportFile = filepath.Join(root, "inside.html")
	expectCode(t, a.ChooseNoteExportDestination(NoteExportDestinationRequest{SessionRef: ref, FileID: noteID, Format: "html"}), "OUTSIDE_VAULT")
	dialog.exportFile = ""
	if cancelled := require(t, a.ChooseNoteExportDestination(NoteExportDestinationRequest{SessionRef: ref, FileID: noteID, Format: "html"})); !cancelled.Cancelled || cancelled.DestinationID != "" {
		t.Fatalf("cancelled file destination: %+v", cancelled)
	}
	target := filepath.Join(outDir, "note.html")
	dialog.exportFile = target
	choice := require(t, a.ChooseNoteExportDestination(NoteExportDestinationRequest{SessionRef: ref, FileID: noteID, Format: "html"}))
	if choice.Cancelled || !validOpaqueID(choice.DestinationID) || choice.Path != target {
		t.Fatalf("file destination choice: %+v", choice)
	}
	expectCode(t, a.BeginNoteExport(ExportNoteRequest{SessionRef: ref, FileID: noteID, Format: "html", DestinationID: "arbitrary-path"}), "INVALID_OPERATION")
	expectCode(t, a.BeginNoteExport(ExportNoteRequest{SessionRef: ref, FileID: uuid.NewString(), Format: "html", DestinationID: choice.DestinationID}), "FILE_MISSING")

	started := require(t, a.BeginNoteExport(ExportNoteRequest{SessionRef: ref, FileID: noteID, Format: export.FormatHTML, DestinationID: choice.DestinationID, Dirty: true}))
	if started.State != export.StateRunning || !validOpaqueID(started.ID) {
		t.Fatalf("begin export view: %+v", started)
	}
	prepared := waitExportView(t, a, ref, started.ID)
	if prepared.State != export.StateCompleted || prepared.Plan == nil || !prepared.Plan.CanConfirm || prepared.Error != nil {
		t.Fatalf("prepared export: %+v", prepared)
	}
	if len(prepared.Plan.Summary.Warnings) == 0 || prepared.Plan.Summary.Warnings[0].Code != "unsaved" {
		t.Fatalf("unsaved warning not exposed: %+v", prepared.Plan.Summary)
	}
	confirm := require(t, a.ConfirmExportPlan(ExportPlanRequest{SessionRef: ref, PlanID: prepared.Plan.ID}))
	written := waitExportView(t, a, ref, confirm.ID)
	if written.State != export.StateCompleted || written.Result == nil || written.Result.Path != target {
		t.Fatalf("write view: %+v", written)
	}
	repeat := require(t, a.ConfirmExportPlan(ExportPlanRequest{SessionRef: ref, PlanID: prepared.Plan.ID}))
	if repeat.ID != confirm.ID {
		t.Fatalf("repeated confirmation created a new task: %s != %s", repeat.ID, confirm.ID)
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("written file missing: %v", err)
	}
	expectCode(t, a.ConfirmExportPlan(ExportPlanRequest{SessionRef: ref, PlanID: uuid.NewString()}), "EXPORT_PLAN_UNAVAILABLE")
	expectCode(t, a.ConfirmExportPlan(ExportPlanRequest{SessionRef: ref, PlanID: "not-a-plan"}), "INVALID_OPERATION")

	// PDF and print use the injected isolated handlers.
	pdfChoice := require(t, func() Result[ExportDestinationChoice] {
		dialog.exportFile = filepath.Join(outDir, "note.pdf")
		return a.ChooseNoteExportDestination(NoteExportDestinationRequest{SessionRef: ref, FileID: noteID, Format: "pdf"})
	}())
	pdfStarted := require(t, a.BeginNoteExport(ExportNoteRequest{SessionRef: ref, FileID: noteID, Format: export.FormatPDF, DestinationID: pdfChoice.DestinationID}))
	pdfPlan := waitExportView(t, a, ref, pdfStarted.ID)
	if pdfPlan.State != export.StateCompleted || pdfPlan.Plan == nil {
		t.Fatalf("pdf prepare: %+v", pdfPlan)
	}
	pdfConfirm := require(t, a.ConfirmExportPlan(ExportPlanRequest{SessionRef: ref, PlanID: pdfPlan.Plan.ID}))
	pdfDone := waitExportView(t, a, ref, pdfConfirm.ID)
	if pdfDone.State != export.StateCompleted {
		t.Fatalf("pdf confirm: %+v", pdfDone)
	}
	if data, err := os.ReadFile(pdfChoice.Path); err != nil || !strings.HasPrefix(string(data), "%PDF-") {
		t.Fatalf("written PDF invalid: %v", err)
	}
	printStarted := require(t, a.BeginNoteExport(ExportNoteRequest{SessionRef: ref, FileID: noteID, Format: export.FormatPrint}))
	printPlan := waitExportView(t, a, ref, printStarted.ID)
	if printPlan.State != export.StateCompleted || printPlan.Plan == nil {
		t.Fatalf("print prepare: %+v", printPlan)
	}
	printConfirm := require(t, a.ConfirmExportPlan(ExportPlanRequest{SessionRef: ref, PlanID: printPlan.Plan.ID}))
	printDone := waitExportView(t, a, ref, printConfirm.ID)
	if printDone.State != export.StateCompleted || printDone.Result == nil || printDone.Result.PrintState != "dialog_opened" ||
		!strings.Contains(printDone.Result.Message, "не подтверждает") {
		t.Fatalf("print handoff result: %+v", printDone)
	}

	// Site selection resolves node IDs on the Go side; foreign IDs are rejected.
	dialog.exportDirectory = filepath.Join(root, "site-parent")
	expectCode(t, a.ChooseSiteExportDestination(ref), "OUTSIDE_VAULT")
	dialog.exportDirectory = outDir
	siteDest := require(t, a.ChooseSiteExportDestination(ref))
	if siteDest.Cancelled || !validOpaqueID(siteDest.DestinationID) {
		t.Fatalf("site destination: %+v", siteDest)
	}
	folderA := ""
	for _, item := range require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 20})).Items {
		if item.Name == "A" {
			folderA = item.ID
		}
	}
	oneID := noteIDByName(t, a, ref, folderA, "one.md")
	expectCode(t, a.BeginSiteExport(ExportSiteRequest{SessionRef: ref, IncludeDirIDs: []string{uuid.NewString()}, DestinationID: siteDest.DestinationID}), "FILE_MISSING")
	expectCode(t, a.BeginSiteExport(ExportSiteRequest{SessionRef: ref, IncludeDirIDs: []string{"../A"}, DestinationID: siteDest.DestinationID}), "INVALID_OPERATION")
	siteStarted := require(t, a.BeginSiteExport(ExportSiteRequest{SessionRef: ref, IncludeDirIDs: []string{folderA},
		ExcludeNoteIDs: []string{oneID}, DestinationID: siteDest.DestinationID}))
	sitePlan := waitExportView(t, a, ref, siteStarted.ID)
	if sitePlan.State != export.StateCompleted || sitePlan.Plan == nil || len(sitePlan.Plan.Summary.Documents) != 1 ||
		sitePlan.Plan.Summary.Documents[0].Path != "A/two.md" {
		t.Fatalf("site plan: %+v", sitePlan)
	}
	siteConfirm := require(t, a.ConfirmExportPlan(ExportPlanRequest{SessionRef: ref, PlanID: sitePlan.Plan.ID}))
	siteDone := waitExportView(t, a, ref, siteConfirm.ID)
	if siteDone.State != export.StateCompleted || siteDone.Result == nil {
		t.Fatalf("site write: %+v", siteDone)
	}
	if _, err := os.Stat(filepath.Join(siteDone.Result.Path, "index.html")); err != nil {
		t.Fatalf("site index missing: %v", err)
	}

	// A new session invalidates old plans and task IDs.
	second := require(t, a.ChooseVault(ChooseRequest{Rebind: false})).Session
	ref2 := SessionRef{second.SessionID}
	expectCode(t, a.ConfirmExportPlan(ExportPlanRequest{SessionRef: ref, PlanID: printPlan.Plan.ID}), "SESSION_CLOSED")
	expectCode(t, a.ConfirmExportPlan(ExportPlanRequest{SessionRef: ref2, PlanID: printPlan.Plan.ID}), "EXPORT_PLAN_UNAVAILABLE")
	if reset := require(t, a.PrivacySettings(ref2)); len(reset.Folders) != 0 || reset.Configured {
		t.Fatalf("privacy leaked to new profile view: %+v", reset)
	}
}

func TestForgetProfileRemovesPrivacySettingsAndKeepsVault(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Личное"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "00 Главная.md"), []byte("# Главная\n"), 0600); err != nil {
		t.Fatal(err)
	}
	dialog := &testDialogs{directory: root}
	a := New(t.Context(), testutil.TempProfile(t), dialog, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	folder := noteIDByName(t, a, ref, session.RootID, "Личное")
	added := require(t, a.AddPrivateFolder(AddPrivateFolderRequest{SessionRef: ref, FolderID: folder, ExpectedRevision: ""}))
	if len(added.Folders) != 1 {
		t.Fatalf("privacy setup failed: %+v", added)
	}
	require(t, a.CloseVault(ref))
	profileDir := filepath.Join(a.profiles.Home, "vaults", session.VaultID)
	if _, err := os.Stat(filepath.Join(profileDir, "privacy.json")); err != nil {
		t.Fatalf("privacy settings missing before forget: %v", err)
	}
	preview := require(t, a.PreviewForget(RecentRequest{VaultID: session.VaultID}))
	result := require(t, a.ForgetVault(ForgetRequest{VaultID: session.VaultID, ConfirmationID: preview.ConfirmationID}))
	if !result.Complete || len(result.Remaining) != 0 {
		t.Fatalf("profile cleanup incomplete: %+v", result)
	}
	if _, err := os.Stat(profileDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("profile directory remained after forget: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "Личное")); err != nil {
		t.Fatalf("vault folder was removed with profile: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "00 Главная.md")); err != nil {
		t.Fatalf("vault note was removed with profile: %v", err)
	}
}
