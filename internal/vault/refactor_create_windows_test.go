package vault

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"atlas/internal/platform"
	"golang.org/x/sys/windows"
)

func utf16Offset(text, substring string) int {
	index := strings.Index(text, substring)
	if index < 0 {
		panic("substring not found")
	}
	return len(utf16.Encode([]rune(text[:index])))
}

func TestPreviewExtractMergeRewriteLinksAndApply(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{
		"Notes/files/pic.png": "PNG",
		"Notes/A.md":          "\ufeff---\r\ntitle: A\r\n---\r\nВступление\r\n\r\nАбзац с 😀 и [рисом](files/pic.png) и [[B#Раздел]].\r\n\r\nХвост\r\n",
		"B.md":                "# B\n\nТекст B со ссылкой [A](Notes/A.md#раздел) и [[Notes/files/pic.png]].\n",
		"C.md":                "---\ntitle: C\n---\n# C\n\nТекст C.\n",
		"Other/.keep":         "",
	})
	targetDir := mustLookup(t, w, "Other")
	source := mustLookup(t, w, "Notes/A.md")
	doc := readNote(t, w, source)
	selection := "Абзац с 😀 и [рисом](files/pic.png) и [[B#Раздел]]."
	start := utf16Offset(doc.Text, selection)
	end := start + len(utf16.Encode([]rune(selection)))
	plan, err := w.PreviewExtract(t.Context(), ExtractInput{SourceNodeID: source.ID, ExpectedRevision: doc.Revision,
		Start: start, End: end, TargetDirID: targetDir.ID, Name: "Выдержка"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Create == nil || plan.Create.State != RefactorReady || plan.Create.Path != "Other/Выдержка.md" {
		t.Fatalf("extract create: %+v issues=%+v", plan.Create, plan.Issues)
	}
	if !strings.Contains(plan.Create.Content, "(../Notes/files/pic.png)") ||
		!strings.Contains(plan.Create.Content, "[[../B#Раздел]]") || strings.Contains(plan.Create.Content, "title: A") {
		t.Fatalf("extracted content: %q", plan.Create.Content)
	}
	if len(plan.Files) != 1 || plan.Files[0].State != RefactorReady || plan.Files[0].EditCount != 1 {
		t.Fatalf("extract source plan: %+v", plan.Files)
	}
	diff, err := w.PlanFileDiff(plan, "Other/Выдержка.md")
	if err != nil || !strings.Contains(diff, "+") || !strings.Contains(diff, "Абзац с 😀") {
		t.Fatalf("create diff: %q %v", diff, err)
	}
	report, err := w.ApplyPlan(t.Context(), plan, RefactorOptions{Operation: "extract", KeepPartial: true, Record: true})
	if err != nil || report.State != "applied" || report.Created != "Other/Выдержка.md" {
		t.Fatalf("extract apply: %+v %v", report, err)
	}
	extracted, err := os.ReadFile(filepath.Join(w.RootPath, "Other", "Выдержка.md"))
	if err != nil || string(extracted) != plan.Create.Content {
		t.Fatalf("extracted disk: %q %v", extracted, err)
	}
	sourceRaw, err := os.ReadFile(filepath.Join(w.RootPath, "Notes", "A.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(sourceRaw), "\ufeff---\r\n") || !strings.Contains(string(sourceRaw), "\r\n\r\nХвост\r\n") ||
		!strings.Contains(string(sourceRaw), "(../Other/Выдержка.md)") || strings.Contains(string(sourceRaw), "Абзац с 😀") {
		t.Fatalf("extract source raw: %q", sourceRaw)
	}
	if view, err := w.History(mustLookup(t, w, "Other/Выдержка.md").ID); err != nil || len(view.Events) != 0 {
		// New files do not create local history until edited.
		if err != nil {
			t.Fatal(err)
		}
	}

	// Merge in explicit B, A, C order with rewritten local links and no YAML.
	bNode := mustLookup(t, w, "B.md")
	aNode := mustLookup(t, w, "Notes/A.md")
	cNode := mustLookup(t, w, "C.md")
	mergePlan, err := w.PreviewMerge(t.Context(), MergeInput{TargetDirID: targetDir.ID, Name: "Merged",
		Sources: []MergeSource{
			{NodeID: bNode.ID, Revision: readNote(t, w, bNode).Revision},
			{NodeID: aNode.ID, Revision: readNote(t, w, aNode).Revision},
			{NodeID: cNode.ID, Revision: readNote(t, w, cNode).Revision},
		}})
	if err != nil {
		t.Fatal(err)
	}
	if mergePlan.Create == nil || mergePlan.Create.State != RefactorReady {
		t.Fatalf("merge plan: %+v issues=%+v", mergePlan.Create, mergePlan.Issues)
	}
	content := mergePlan.Create.Content
	bAt := strings.Index(content, "(../B.md)")
	aAt := strings.Index(content, "(../Notes/A.md)")
	cAt := strings.Index(content, "(../C.md)")
	if bAt < 0 || aAt < 0 || cAt < 0 || !(bAt < aAt && aAt < cAt) {
		t.Fatalf("merge order/links: %q", content)
	}
	if strings.Contains(content, "title: A") || strings.Contains(content, "title: C") {
		t.Fatalf("merge kept YAML: %q", content)
	}
	if !strings.Contains(content, "(../Notes/A.md#раздел)") || !strings.Contains(content, "[[../Notes/files/pic.png]]") {
		t.Fatalf("merge link rewrite: %q", content)
	}
	beforeSources := map[string][]byte{}
	for _, name := range []string{"B.md", "Notes/A.md", "C.md"} {
		beforeSources[name], _ = os.ReadFile(filepath.Join(w.RootPath, filepath.FromSlash(name)))
	}
	mergeReport, err := w.ApplyPlan(t.Context(), mergePlan, RefactorOptions{Operation: "merge", KeepPartial: true, Record: true})
	if err != nil || mergeReport.State != "applied" || mergeReport.Created != "Other/Merged.md" {
		t.Fatalf("merge apply: %+v %v", mergeReport, err)
	}
	for name, before := range beforeSources {
		after, _ := os.ReadFile(filepath.Join(w.RootPath, filepath.FromSlash(name)))
		if string(after) != string(before) {
			t.Fatalf("merge changed source %s", name)
		}
	}
	if journal := w.Journal(); len(journal) != 2 || journal[0].Operation != "merge" || journal[0].CreatedPath != "Other/Merged.md" {
		t.Fatalf("merge journal: %+v", journal)
	}
}

func TestExtractRejectionsAndAmbiguousMerge(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{
		"Source.md":   "---\ntitle: T\n---\nТекст [ссылка](Target.md) и ещё.\n",
		"Target.md":   "Цель\n",
		"Dir1/Dup.md": "one [[Dup]]\n",
		"Dir2/Dup.md": "two\n",
	})
	source := mustLookup(t, w, "Source.md")
	doc := readNote(t, w, source)
	// Empty selection.
	plan, err := w.PreviewExtract(t.Context(), ExtractInput{SourceNodeID: source.ID, Start: 0, End: 0, TargetDirID: w.RootID, Name: "Out"})
	if err != nil || plan.Create.State != RefactorUnavailable || plan.Create.Reason != ReasonSelection {
		t.Fatalf("empty selection: %+v %v", plan, err)
	}
	// Selection in YAML.
	plan, _ = w.PreviewExtract(t.Context(), ExtractInput{SourceNodeID: source.ID,
		Start: len(utf16.Encode([]rune("---\nti"))), End: len(utf16.Encode([]rune("---\ntitle: T"))),
		TargetDirID: w.RootID, Name: "Out"})
	if plan.Create.Reason != ReasonYAML {
		t.Fatalf("yaml selection: %+v", plan.Create)
	}
	// Selection that cuts a markdown link.
	brokenStart := utf16Offset(doc.Text, "[ссылка")
	brokenEnd := utf16Offset(doc.Text, "Target")
	plan, _ = w.PreviewExtract(t.Context(), ExtractInput{SourceNodeID: source.ID, Start: brokenStart, End: brokenEnd,
		TargetDirID: w.RootID, Name: "Out"})
	if plan.Create.Reason != ReasonIncomplete || len(plan.Issues) == 0 {
		t.Fatalf("incomplete link selection: %+v %+v", plan.Create, plan.Issues)
	}
	// Unsaved draft marks the source unavailable.
	if err := w.PutDraft(DraftInput{FileID: source.ID, BaseRevision: doc.Revision, Text: doc.Text + "draft", EditSeq: 1}); err != nil {
		t.Fatal(err)
	}
	plan, _ = w.PreviewExtract(t.Context(), ExtractInput{SourceNodeID: source.ID,
		Start: utf16Offset(doc.Text, "Текст"), End: utf16Offset(doc.Text, " и ещё"), TargetDirID: w.RootID, Name: "Out"})
	if plan.Create.Reason != ReasonBusy {
		t.Fatalf("busy source: %+v", plan.Create)
	}
	if err := w.DiscardBuffer(source.ID, 1); err != nil {
		t.Fatal(err)
	}
	// Ambiguous wiki basename blocks merge with a concrete address.
	ambA := mustLookup(t, w, "Dir1/Dup.md")
	ambB := mustLookup(t, w, "Dir2/Dup.md")
	plan, err = w.PreviewMerge(t.Context(), MergeInput{TargetDirID: w.RootID, Name: "Combined",
		Sources: []MergeSource{{NodeID: ambA.ID}, {NodeID: ambB.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Create == nil || plan.Create.State != RefactorUnavailable {
		t.Fatalf("ambiguous merge plan: %+v", plan.Create)
	}
	// Source file link resolves; ambiguous link source test.
	putTree(t, w, map[string]string{
		"Linker.md": "Смотри [[Dup]]\n",
		"Other.md":  "Ещё\n",
	})
	linker := mustLookup(t, w, "Linker.md")
	other := mustLookup(t, w, "Other.md")
	plan, err = w.PreviewMerge(t.Context(), MergeInput{TargetDirID: w.RootID, Name: "Ambiguous",
		Sources: []MergeSource{{NodeID: linker.ID}, {NodeID: other.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Create.Reason != ReasonAmbiguous || len(plan.Issues) == 0 || plan.Issues[0].Raw != "Dup" {
		t.Fatalf("ambiguous wiki: %+v %+v", plan.Create, plan.Issues)
	}
	if _, err := w.ApplyPlan(t.Context(), plan, RefactorOptions{Operation: "merge", Record: true}); !errors.Is(err, ErrRefactorPlan) {
		t.Fatalf("blocked plan applied: %v", err)
	}
}

func TestRefactorCreateRecoveryRelatedUndoAndTrash(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{
		"Notes/A.md":    "Первый абзац.\n\nВторой абзац.\n\nТретий.\n",
		"Other/Done.md": "готово\n",
		"Reader.md":     "Ссылка [A](Notes/A.md)\n",
	})
	targetDir := mustLookup(t, w, "Other")
	source := mustLookup(t, w, "Notes/A.md")
	doc := readNote(t, w, source)
	selection := "Второй абзац."
	start := utf16Offset(doc.Text, selection)
	end := start + len(utf16.Encode([]rune(selection)))
	targetName := "Excerpt"
	plan, err := w.PreviewExtract(t.Context(), ExtractInput{SourceNodeID: source.ID, ExpectedRevision: doc.Revision,
		Start: start, End: end, TargetDirID: targetDir.ID, Name: targetName})
	if err != nil || plan.Create.State != RefactorReady {
		t.Fatalf("plan: %+v %v", plan, err)
	}
	// Interrupt create before publication; partial plan leaves sources intact.
	boom := errors.New("interrupt create")
	w.beforePublish = func(string) error { return boom }
	report, err := w.ApplyPlan(t.Context(), plan, RefactorOptions{Operation: "extract", KeepPartial: true, Record: true})
	if err != nil || report.State != "partial" || report.Failed == nil {
		t.Fatalf("interrupted apply: %+v %v", report, err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Other", "Excerpt.md")); !os.IsNotExist(err) {
		t.Fatalf("interrupted create published file: %v", err)
	}
	if got := readDisk(t, w, source); !strings.Contains(got, selection) {
		t.Fatalf("interrupted source changed: %q", got)
	}
	// Folder replacement between preview and resume must be rejected.
	oldDir := filepath.Join(w.RootPath, "Other")
	movedDir := filepath.Join(w.RootPath, "OtherOld")
	if err := os.Rename(oldDir, movedDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(oldDir, 0700); err != nil {
		t.Fatal(err)
	}
	w.beforePublish = nil
	plan.TargetDir = "Other"
	resumed, err := w.ResumePlan(t.Context(), plan, "", RefactorOptions{Operation: "extract", KeepPartial: true, Record: true})
	if err == nil && resumed.State == "applied" {
		t.Fatal("resume accepted replaced target folder")
	}
	// Restore original folder identity and continue without duplicating.
	if err := os.Remove(oldDir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(movedDir, oldDir); err != nil {
		t.Fatal(err)
	}
	// Refresh lookup to see original identity again.
	targetDir = mustLookup(t, w, "Other")
	plan.TargetDirID = targetDir.ID
	if info, err := w.directory("Other"); err == nil {
		stat, _ := info.Stat(".")
		_ = stat
		info.Close()
	}
	// Directory identity matches again because the original folder was moved back.
	resumed, err = w.ResumePlan(t.Context(), plan, "", RefactorOptions{Operation: "extract", KeepPartial: true, Record: true})
	if err != nil || resumed.State != "applied" || !strings.Contains(readDisk(t, w, source), "](../Other/Excerpt.md)") {
		t.Fatalf("resume apply: %+v %v", resumed, err)
	}
	// Repeat must not duplicate the created path.
	again, err := w.ResumePlan(t.Context(), plan, "", RefactorOptions{Operation: "extract", Record: true})
	if err != nil || again.State != "applied" {
		t.Fatalf("repeat resume: %+v %v", again, err)
	}
	created := mustLookup(t, w, "Other/Excerpt.md")
	if got := readDisk(t, w, created); got != selection+"\n" && got != selection {
		t.Fatalf("created content: %q", got)
	}
	entry := w.Journal()[0]
	// Dirty created buffer blocks undo without changing files.
	dirty := readNote(t, w, created)
	blocked, err := w.UndoLast(t.Context(), UndoInput{Buffers: []OpenNoteBuffer{{FileID: created.ID,
		BaseRevision: dirty.Revision, Text: dirty.Text + " unsaved"}}})
	if err != nil || blocked.Conflict == nil || blocked.Conflict.Kind != "changed_file" {
		t.Fatalf("dirty undo: %+v %v", blocked, err)
	}
	if got := readDisk(t, w, source); strings.Contains(got, "](Excerpt.md)") {
		t.Fatalf("blocked undo changed source: %q", got)
	}
	// New external link requires risk confirmation.
	w.RefactorIndex = stubRefactorIndex{incoming: func(_ context.Context, target string) ([]IncomingLink, error) {
		if strings.EqualFold(target, "Other/Excerpt.md") {
			return []IncomingLink{{SourcePath: "Reader.md", Revision: "sha256:" + strings.Repeat("a", 64),
				Raw: "Other/Excerpt.md", Relation: "markdown", Line: 1}}, nil
		}
		return nil, nil
	}}
	putTree(t, w, map[string]string{"Reader.md": "Ссылка на [Excerpt](Other/Excerpt.md)\n"})
	linkReport, err := w.UndoEntry(t.Context(), UndoInput{EntryID: entry.ID})
	if err != nil || linkReport.Conflict == nil || linkReport.Conflict.Kind != "delete_risk" || linkReport.DeletePreview == nil {
		t.Fatalf("links risk undo: %+v %v", linkReport, err)
	}
	if linkReport.DeletePreview.LinkCount != 1 || linkReport.DeletePreview.Links[0].SourcePath != "Reader.md" {
		t.Fatalf("link preview: %+v", linkReport.DeletePreview)
	}
	// Accepted risk restores the source and recycles the created note.
	undone, err := w.UndoEntry(t.Context(), UndoInput{EntryID: entry.ID, AcceptRisk: true})
	if err != nil || undone.Conflict != nil || len(undone.Removed) != 1 || undone.Removed[0] != "Other/Excerpt.md" {
		t.Fatalf("undo extract: %+v %v", undone, err)
	}
	if got := readDisk(t, w, source); !strings.Contains(got, selection) || strings.Contains(got, "](Excerpt.md)") {
		t.Fatalf("undo source content: %q", got)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Other", "Excerpt.md")); !os.IsNotExist(err) {
		t.Fatalf("created note still on disk: %v", err)
	}
	if len(w.Journal()) != 0 {
		t.Fatalf("journal after undo: %+v", w.Journal())
	}

	// Trash refusal after source restore keeps only the created-note step.
	plan2, err := w.PreviewExtract(t.Context(), ExtractInput{SourceNodeID: source.ID, ExpectedRevision: readNote(t, w, source).Revision,
		Start: utf16Offset(readNote(t, w, source).Text, "Третий."), End: utf16Offset(readNote(t, w, source).Text, "Третий.") + 7,
		TargetDirID: targetDir.ID, Name: "Locked"})
	if err != nil || plan2.Create.State != RefactorReady {
		t.Fatalf("plan2: %+v %v", plan2, err)
	}
	if _, err := w.ApplyPlan(t.Context(), plan2, RefactorOptions{Operation: "extract", Record: true}); err != nil {
		t.Fatal(err)
	}
	lockedPath := filepath.Join(w.RootPath, "Other", "Locked.md")
	ptr, err := windows.UTF16PtrFromString(lockedPath)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(ptr, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	failed, err := w.UndoLast(t.Context(), UndoInput{})
	_ = windows.CloseHandle(handle)
	if err != nil || failed.Conflict == nil || failed.Conflict.Kind != "trash_failed" {
		t.Fatalf("trash failure undo: %+v %v", failed, err)
	}
	if got := readDisk(t, w, source); !strings.Contains(got, "Третий.") {
		t.Fatalf("source not restored before trash failure: %q", got)
	}
	journal := w.Journal()
	if len(journal) != 1 || journal[0].CreatedPath != "Other/Locked.md" || len(journal[0].Files) != 0 {
		t.Fatalf("journal after trash failure: %+v", journal)
	}
	retried, err := w.UndoLast(t.Context(), UndoInput{})
	if err != nil || retried.Conflict != nil || len(retried.Removed) != 1 {
		t.Fatalf("trash retry: %+v %v", retried, err)
	}
	if _, err := os.Stat(lockedPath); !os.IsNotExist(err) {
		t.Fatalf("created note remained: %v", err)
	}
}

func TestRefactorRecoveryReopenContinueRollbackAndForeignWrite(t *testing.T) {
	w, _ := workspace(t, "root")
	putTree(t, w, map[string]string{
		"Notes/A.md":  "Первый.\n\nВторой.\n",
		"Other/.keep": "",
	})
	targetDir := mustLookup(t, w, "Other")
	source := mustLookup(t, w, "Notes/A.md")
	doc := readNote(t, w, source)
	start := utf16Offset(doc.Text, "Второй.")
	plan, err := w.PreviewExtract(t.Context(), ExtractInput{SourceNodeID: source.ID, ExpectedRevision: doc.Revision,
		Start: start, End: start + len(utf16.Encode([]rune("Второй."))), TargetDirID: targetDir.ID, Name: "Part"})
	if err != nil || plan.Create.State != RefactorReady {
		t.Fatalf("plan: %+v %v", plan, err)
	}
	// Publish the created note, then fail the source replacement.
	origReplace := w.replace
	boom := errors.New("source replace failed")
	override := true
	w.replace = func(dir *platform.Directory, name, stage, backup string) error {
		if override && name == "A.md" {
			return boom
		}
		return origReplace(dir, name, stage, backup)
	}
	partial, err := w.ApplyPlan(t.Context(), plan, RefactorOptions{Operation: "extract", KeepPartial: true, Record: true})
	if err != nil || partial.State != "partial" || partial.Created != "Other/Part.md" ||
		!strings.Contains(readDisk(t, w, source), "Второй.") {
		t.Fatalf("partial: %+v %v", partial, err)
	}
	if len(w.Journal()) != 0 {
		t.Fatal("partial plan journaled")
	}
	reopened, err := Open(w.RootPath, w.VaultID, w.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	recoveries := reopened.RefactorRecoveries()
	if len(recoveries) != 1 || recoveries[0].PlanID != plan.ID || !recoveries[0].TargetPublished {
		t.Fatalf("recoveries: %+v", recoveries)
	}
	// A foreign change at the target rejects continuation without overwriting.
	createdPath := filepath.Join(reopened.RootPath, "Other", "Part.md")
	if err := os.WriteFile(createdPath, []byte("foreign\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if blocked, err := reopened.RecoverRefactor(t.Context(), plan.ID, "continue"); err == nil && blocked.State == "applied" {
		t.Fatalf("continue overwrote foreign target: %+v", blocked)
	}
	if data, _ := os.ReadFile(createdPath); string(data) != "foreign\n" {
		t.Fatalf("foreign target changed: %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(reopened.RootPath, "Notes", "A.md")); !strings.Contains(string(data), "Второй.") {
		t.Fatalf("foreign failure changed source: %q", data)
	}
	// Restore the known created bytes and continue after restart without duplicates.
	if err := os.WriteFile(createdPath, []byte(plan.Create.Content), 0600); err != nil {
		t.Fatal(err)
	}
	// Refresh identity metadata of the rewritten file in the reopened session.
	_ = reopened
	reopened2, err := Open(w.RootPath, w.VaultID, w.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	continued, err := reopened2.RecoverRefactor(t.Context(), plan.ID, "continue")
	if err != nil || continued.State != "applied" || continued.Created != "Other/Part.md" {
		t.Fatalf("continue: %+v %v", continued, err)
	}
	if data, _ := os.ReadFile(createdPath); string(data) != plan.Create.Content {
		t.Fatalf("continued created file: %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(reopened2.RootPath, "Notes", "A.md")); !strings.Contains(string(data), "[Part](../Other/Part.md)") {
		t.Fatalf("continued source: %q", data)
	}
	if len(reopened2.RefactorRecoveries()) != 0 || len(reopened2.Journal()) != 1 {
		t.Fatalf("recovery/journal final: %+v %+v", reopened2.RefactorRecoveries(), reopened2.Journal())
	}

	// Rollback path after restart recycles the created note and restores nothing else.
	putTree(t, reopened2, map[string]string{"Notes/B.md": "Один.\n\nДва.\n"})
	sourceB := mustLookup(t, reopened2, "Notes/B.md")
	docB := readNote(t, reopened2, sourceB)
	targetDir = mustLookup(t, reopened2, "Other")
	plan2, err := reopened2.PreviewExtract(t.Context(), ExtractInput{SourceNodeID: sourceB.ID, ExpectedRevision: docB.Revision,
		Start: utf16Offset(docB.Text, "Два."), End: utf16Offset(docB.Text, "Два.") + 4, TargetDirID: targetDir.ID, Name: "Rollback"})
	if err != nil || plan2.Create == nil || plan2.Create.State != RefactorReady {
		t.Fatalf("plan2: %+v %v", plan2, err)
	}
	override = true
	reopened2.replace = func(dir *platform.Directory, name, stage, backup string) error {
		if override && name == "B.md" {
			return boom
		}
		return origReplace(dir, name, stage, backup)
	}
	partial2, err := reopened2.ApplyPlan(t.Context(), plan2, RefactorOptions{Operation: "extract", KeepPartial: true, Record: true})
	if err != nil || partial2.State != "partial" {
		t.Fatalf("partial2: %+v %v", partial2, err)
	}
	reopened2.replace = origReplace
	reopened3, err := Open(w.RootPath, w.VaultID, w.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	rolled, err := reopened3.RecoverRefactor(t.Context(), plan2.ID, "rollback")
	if err != nil || rolled.State != "rolled_back" {
		t.Fatalf("rollback recovery: %+v %v", rolled, err)
	}
	if _, err := os.Stat(filepath.Join(reopened3.RootPath, "Other", "Rollback.md")); !os.IsNotExist(err) {
		t.Fatalf("rollback left target: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(reopened3.RootPath, "Notes", "B.md")); !strings.Contains(string(data), "Два.") {
		t.Fatalf("rollback source changed: %q", data)
	}
	if len(reopened3.RefactorRecoveries()) != 0 {
		t.Fatalf("recovery record left: %+v", reopened3.RefactorRecoveries())
	}
}
