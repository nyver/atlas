package vault

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func putScanFile(t *testing.T, root, relative, content string) {
	t.Helper()
	filename := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(filename), 0700); err != nil {
		t.Fatal(err)
	}
	putFile(t, filename, content)
}

func TestAttachmentAnalysisFoldersLinksBuffersAndUncertainty(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	// A previous destination remains known in folder history.
	putScanFile(t, root, "Заметки/Заметка.md", strings.Join([]string{
		"# Заметка",
		"",
		"[файл](../Материалы/Фото/документ%20%281%29.docx)",
		"![[Материалы/Фото/снимок.png|320]]",
		"![вне](../Фото/вне.png)",
		"[пропал](../Материалы/Фото/пропал.pdf)",
		"`[код](../Материалы/Фото/код.png)`",
		"`[комментарий](../Материалы/Фото/коммент.png)`",
		"<!-- [скрыто](../Материалы/Фото/скрыто.png) -->",
		"https://example.test/Материалы/Фото/внешний.png",
		"[[Имя]]",
		"![повтор](../Материалы/Фото/повтор.png)",
		"",
	}, "\n"))
	putScanFile(t, root, "Заметки/Первая/Имя.md", "# Первая\n")
	putScanFile(t, root, "Заметки/Вторая/Имя.md", "# Вторая\n")
	putScanFile(t, root, "Заметки/Запрет.md", "[наружу](../../outside.pdf)\n")
	files := map[string]string{
		"Материалы/Фото/документ (1).docx": "docx",
		"Материалы/Фото/снимок.png":        "png",
		"Материалы/Фото/пропал.pdf":        "",
		"Материалы/Фото/код.png":           "code",
		"Материалы/Фото/коммент.png":       "comment",
		"Материалы/Фото/скрыто.png":        "hidden",
		"Материалы/Фото/внешний.png":       "external",
		"Материалы/Фото/повтор.png":        "repeat",
		"Материалы/Фото/буфер.png":         "buffer",
		"Материалы/Фото/sub/вложенный.zip": "nested",
		"Материалы/Фото/заметка.md":        "note in folder",
		"Материалы/Фото/схема.mmd":         "graph TD\n",
		"Старые/старый.pdf":                "old",
		"98 Вложения/стандарт.png":         "standard",
		"Фото/вне.png":                     "outside folder but used",
		"Другое/произвольный.bin":          "arbitrary",
	}
	for name, content := range files {
		putScanFile(t, root, name, content)
	}
	// Remove the missing attachment after using it as a placeholder path above.
	if err := os.Remove(filepath.Join(root, "Материалы", "Фото", "пропал.pdf")); err != nil {
		t.Fatal(err)
	}
	w, err := Open(root, "vault", home)
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteAttachmentSettings(home, AttachmentSettings{Folder: "Старые", Template: "{id}"}); err != nil {
		t.Fatal(err)
	}
	if err := WriteAttachmentSettings(home, AttachmentSettings{Folder: "Материалы/Фото", Template: "{note}-{name}-{date}-{id}"}); err != nil {
		t.Fatal(err)
	}
	noteNode, err := w.lookup("Заметки/Заметка.md")
	if err != nil {
		t.Fatal(err)
	}
	// The open buffer adds a new link and repeats one saved link at the same
	// place (line 11); the duplicate place must not be counted twice.
	bufferText := strings.Repeat("\n", 10) + "![повтор](../Материалы/Фото/повтор.png)\n![новый](../Материалы/Фото/буфер.png)\n"
	result, err := w.AnalyzeAttachments(t.Context(), AttachmentAnalysisInput{Buffers: []OpenNoteBuffer{{
		TabID: "tab-1", FileID: noteNode.ID, BaseRevision: revision([]byte("old")), EditSeq: 3, Text: bufferText,
	}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Partial || len(result.Skipped) != 0 || !result.Generated {
		t.Fatalf("unexpected partial scan: %+v", result)
	}
	byPath := map[string]AttachmentFile{}
	for _, file := range result.Files {
		byPath[strings.ToLower(file.Path)] = file
	}
	for _, used := range []string{"материалы/фото/документ (1).docx", "материалы/фото/снимок.png",
		"фото/вне.png", "материалы/фото/буфер.png", "материалы/фото/повтор.png"} {
		file, ok := byPath[used]
		if !ok || !file.Used || file.Unused {
			t.Fatalf("attachment not marked used: %s %+v", used, file)
		}
		if len(file.Usages) == 0 {
			t.Fatalf("used attachment has no locations: %+v", file)
		}
	}
	for _, unused := range []string{"материалы/фото/код.png", "материалы/фото/коммент.png",
		"материалы/фото/скрыто.png", "материалы/фото/внешний.png", "материалы/фото/sub/вложенный.zip",
		"старые/старый.pdf", "98 вложения/стандарт.png"} {
		file, ok := byPath[unused]
		if !ok {
			t.Fatalf("candidate attachment missing from files: %s (%+v)", unused, result.Files)
		}
		if file.Used || !file.Unused || len(file.Usages) != 0 {
			t.Fatalf("false positive usage or unused flag for %s: %+v", unused, file)
		}
	}
	for _, excluded := range []string{"материалы/фото/заметка.md", "материалы/фото/схема.mmd", "другое/произвольный.bin"} {
		if _, ok := byPath[excluded]; ok {
			t.Fatalf("excluded path listed as attachment: %s", excluded)
		}
	}
	if len(result.Missing) != 1 || result.Missing[0].ExpectedPath != "Материалы/Фото/пропал.pdf" ||
		len(result.Missing[0].Usages) != 1 || result.Missing[0].Usages[0].SourcePath != "Заметки/Заметка.md" ||
		result.Missing[0].Usages[0].Line != 6 {
		t.Fatalf("missing attachments: %+v", result.Missing)
	}
	if len(result.Blocked) == 0 {
		t.Fatal("forbidden target was not distinguished from missing")
	}
	bufferFile := byPath["материалы/фото/буфер.png"]
	if len(bufferFile.Usages) != 1 || !bufferFile.Usages[0].Unsaved || bufferFile.Usages[0].SourceKind != "buffer" ||
		bufferFile.Usages[0].SourceRevision == "" || bufferFile.Usages[0].BufferBaseRevision == "" {
		t.Fatalf("buffer source not distinguished: %+v", bufferFile.Usages)
	}
	repeat := byPath["материалы/фото/повтор.png"]
	unsavedCount := 0
	for _, usage := range repeat.Usages {
		if usage.Raw == "../Материалы/Фото/повтор.png" && usage.Unsaved {
			unsavedCount++
		}
	}
	if unsavedCount != 1 {
		t.Fatalf("matching saved/buffer location duplicated: %+v", repeat.Usages)
	}
	if _, ok := byPath["материалы/фото/пропал.pdf"]; ok {
		t.Fatal("missing attachment appeared in existing files")
	}
	// Duplicate open buffer ownership is rejected.
	if _, err := w.AnalyzeAttachments(t.Context(), AttachmentAnalysisInput{Buffers: []OpenNoteBuffer{
		{FileID: noteNode.ID, Text: "one"}, {FileID: noteNode.ID, Text: "two"},
	}}, nil); !errors.Is(err, ErrOperation) {
		t.Fatalf("duplicate buffer accepted: %v", err)
	}
	if _, err := w.AnalyzeAttachments(t.Context(), AttachmentAnalysisInput{Buffers: []OpenNoteBuffer{
		{FileID: "чужой-идентификатор", Text: "one"},
	}}, nil); !errors.Is(err, ErrOperation) {
		t.Fatalf("foreign buffer accepted: %v", err)
	}
}

func TestAttachmentAnalysisCancellationAndPartial(t *testing.T) {
	w, _ := workspace(t, "# Заметка\n\n[файл](Вложения/файл.pdf)\n")
	putScanFile(t, w.RootPath, "Вложения/файл.pdf", "pdf")
	putTree(t, w, map[string]string{"Заметки/Вторая.md": "[файл](../Вложения/файл.pdf)\n"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	progressed := false
	_, err := w.AnalyzeAttachments(ctx, AttachmentAnalysisInput{}, func(AttachmentScanProgress) {
		if !progressed {
			progressed = true
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled scan returned: %v", err)
	}

	// A completely readable tree has no partial flags and marks referenced
	// files as used.
	result, err := w.AnalyzeAttachments(t.Context(), AttachmentAnalysisInput{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Partial {
		t.Fatalf("readable tree unexpectedly partial: %+v", result.Skipped)
	}
	if len(result.Files) != 1 || !result.Files[0].Used || result.Files[0].Unused {
		t.Fatalf("unexpected usage state: %+v", result.Files)
	}
	if len(result.Missing) != 0 {
		t.Fatalf("unexpected missing: %+v", result.Missing)
	}

	// An inaccessible source makes the result partial and never declares
	// unresolved files unused.
	putScanFile(t, w.RootPath, "Секрет/ссылка.md", "[файл](../Вложения/файл.pdf)\n")
	putScanFile(t, w.RootPath, "Вложения/второй.bin", "unused")
	lockedPath := filepath.Join(w.RootPath, "Секрет", "ссылка.md")
	ptr, err := windows.UTF16PtrFromString(lockedPath)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(ptr, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	partial, scanErr := w.AnalyzeAttachments(t.Context(), AttachmentAnalysisInput{}, nil)
	_ = windows.CloseHandle(handle)
	if scanErr != nil {
		t.Fatal(scanErr)
	}
	if !partial.Partial || len(partial.Skipped) == 0 {
		t.Fatalf("locked source did not make scan partial: %+v", partial)
	}
	for _, file := range partial.Files {
		if file.Unused {
			t.Fatalf("partial scan declared file unused: %+v", file)
		}
	}
}

func TestAttachmentAnalysisEmptyAndTimestampIndependence(t *testing.T) {
	w, _ := workspace(t, "# Заметка\n")
	result, err := w.AnalyzeAttachments(t.Context(), AttachmentAnalysisInput{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.Partial || len(result.Files) != 0 || len(result.Missing) != 0 || len(result.Blocked) != 0 ||
		len(result.Skipped) != 0 {
		t.Fatalf("empty vault scan: %+v", result)
	}
}
