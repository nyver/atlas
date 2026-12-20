package index

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"atlas/internal/vault"
)

func attachmentRow(t *testing.T, s *Service, path string) (kind, revision string, exists bool) {
	t.Helper()
	s.dbMu.RLock()
	defer s.dbMu.RUnlock()
	if s.active == nil {
		return "", "", false
	}
	err := s.active.reader.QueryRowContext(context.Background(),
		"SELECT kind,revision FROM files WHERE path_key=?", strings.ToLower(path)).Scan(&kind, &revision)
	if err == sql.ErrNoRows {
		return "", "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return kind, revision, true
}

func shaRevision(data []byte) string {
	sum := sha256.Sum256(data)
	return fmt.Sprintf("sha256:%x", sum[:])
}

func TestAttachmentIndexMetadataWatcherAndRebuild(t *testing.T) {
	w, home := indexedFixture(t, false)
	writeNote(t, w, "Заметки/Заметка.md", strings.Join([]string{
		"# Заметка",
		"",
		"[документ](../Вложения/Отчёт (итог) #1.pdf)",
		"![снимок](../Вложения/снимок.png)",
		"[[Вложения/README]]",
		"[нет](../Вложения/пропал.pdf)",
		"",
		"`[пример](../Вложения/report.bin)`",
		"",
		"Внешняя ссылка https://example.test/report.bin",
	}, "\n")+"\n")
	attachments := filepath.Join(w.RootPath, "Вложения")
	if err := os.MkdirAll(attachments, 0700); err != nil {
		t.Fatal(err)
	}
	reportPath := filepath.Join(attachments, "Отчёт (итог) #1.pdf")
	if err := os.WriteFile(reportPath, []byte("%PDF-1.4\npayload-secret-report\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attachments, "снимок.png"), []byte("payload-secret-image"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attachments, "README"), []byte("payload-secret-readme"), 0600); err != nil {
		t.Fatal(err)
	}
	s := Start(t.Context(), "attachments", home, w.IndexSource(), nil)
	t.Cleanup(s.Close)
	ready(t, s)

	expectedReport := []byte("%PDF-1.4\npayload-secret-report\n")
	waitIndex(t, func() bool {
		kind, revision, exists := attachmentRow(t, s, "Вложения/Отчёт (итог) #1.pdf")
		return exists && kind == "attachment" && revision == shaRevision(expectedReport)
	})
	for name, wantKind := range map[string]string{
		"Вложения/Отчёт (итог) #1.pdf": "attachment",
		"Вложения/снимок.png":          "image",
		"Вложения/README":              "attachment",
	} {
		kind, _, exists := attachmentRow(t, s, name)
		if !exists || kind != wantKind {
			t.Fatalf("indexed metadata missing for %s: kind=%q want=%q exists=%t", name, kind, wantKind, exists)
		}
	}

	// Binary payloads never enter chunks, FTS, tags, aliases or assistant evidence.
	s.dbMu.RLock()
	var chunks, aliases, tags int
	if err := s.active.reader.QueryRow(`SELECT
		(SELECT count(*) FROM chunks c JOIN files f ON f.id=c.file_id WHERE f.kind='attachment'),
		(SELECT count(*) FROM aliases a JOIN files f ON f.id=a.file_id WHERE f.kind='attachment'),
		(SELECT count(*) FROM tags t JOIN files f ON f.id=t.file_id WHERE f.kind='attachment')`).Scan(&chunks, &aliases, &tags); err != nil {
		s.dbMu.RUnlock()
		t.Fatal(err)
	}
	s.dbMu.RUnlock()
	if chunks != 0 || aliases != 0 || tags != 0 {
		t.Fatalf("attachment payload leaked into derived tables: chunks=%d aliases=%d tags=%d", chunks, aliases, tags)
	}
	if items := hits(t, s, "payload-secret-report"); len(items) != 0 {
		t.Fatalf("attachment bytes matched full-text search: %+v", items)
	}
	evidence, err := s.Evidence(t.Context(), `"payload"`, "", "", nil, 5, nil)
	if err != nil || len(evidence.Chunks) != 0 {
		t.Fatalf("attachment bytes reached assistant evidence: %+v, %v", evidence, err)
	}

	// Existing PDF and extensionless wiki targets resolve; only the truly
	// missing attachment is reported as broken.
	resolved, err := s.Resolve(t.Context(), "Заметки/Заметка.md", "../Вложения/Отчёт%20%28итог%29%20%231.pdf", false)
	if err != nil || resolved.State != "resolved" || len(resolved.Candidates) != 1 ||
		resolved.Candidates[0].Path != "Вложения/Отчёт (итог) #1.pdf" {
		t.Fatalf("PDF target resolution: %+v, %v", resolved, err)
	}
	readme, err := s.Resolve(t.Context(), "Заметки/Заметка.md", "Вложения/README", true)
	if err != nil || readme.State != "resolved" || len(readme.Candidates) != 1 || readme.Candidates[0].Path != "Вложения/README" {
		t.Fatalf("extensionless wiki target resolution: %+v, %v", readme, err)
	}
	info, err := s.Info(t.Context(), "Заметки/Заметка.md")
	if err != nil || len(info.Problems) != 1 || info.Problems[0].Target != "../Вложения/пропал.pdf" {
		t.Fatalf("unexpected broken links: %+v, %v", info.Problems, err)
	}

	// Watch creation, modification and deletion of an ordinary attachment.
	newPath := filepath.Join(attachments, "архив.zip")
	first := []byte("payload-v1")
	if err := os.WriteFile(newPath, first, 0600); err != nil {
		t.Fatal(err)
	}
	waitIndex(t, func() bool {
		kind, revision, exists := attachmentRow(t, s, "Вложения/архив.zip")
		return exists && kind == "attachment" && revision == shaRevision(first)
	})
	second := []byte("payload-v2-longer")
	if err := os.WriteFile(newPath, second, 0600); err != nil {
		t.Fatal(err)
	}
	waitIndex(t, func() bool {
		_, revision, exists := attachmentRow(t, s, "Вложения/архив.zip")
		return exists && revision == shaRevision(second)
	})
	if err := os.Remove(newPath); err != nil {
		t.Fatal(err)
	}
	waitIndex(t, func() bool {
		_, _, exists := attachmentRow(t, s, "Вложения/архив.zip")
		return !exists
	})
	ready(t, s)

	// Rebuild keeps attachment metadata without adding chunks.
	rebuild, err := s.Rebuild()
	if err != nil {
		t.Fatal(err)
	}
	waitIndex(t, func() bool {
		status, err := s.Status(rebuild.JobID)
		return err == nil && !status.Running
	})
	ready(t, s)
	kind, revision, exists := attachmentRow(t, s, "Вложения/Отчёт (итог) #1.pdf")
	if !exists || kind != "attachment" || revision != shaRevision(expectedReport) {
		t.Fatalf("rebuild lost attachment metadata: kind=%q revision=%q exists=%t", kind, revision, exists)
	}

	// Opening the existing database again preserves the metadata and scan
	// updates still work without a schema migration.
	s.Close()
	reopened := Start(t.Context(), "reopened", home, w.IndexSource(), nil)
	t.Cleanup(reopened.Close)
	ready(t, reopened)
	kind, revision, exists = attachmentRow(t, reopened, "Вложения/Отчёт (итог) #1.pdf")
	if !exists || kind != "attachment" || revision != shaRevision(expectedReport) {
		t.Fatalf("reopened database lost attachment: kind=%q revision=%q exists=%t", kind, revision, exists)
	}
}

func TestSharedLocalLinkResolution(t *testing.T) {
	cases := []struct {
		source, raw string
		wiki        bool
		blocked     bool
		paths       []string
		fallback    bool
	}{
		{"Заметки/Заметка.md", "../Вложения/Отчёт%20(1)%20%231.pdf", false, false, []string{"Вложения/Отчёт (1) #1.pdf"}, false},
		{"Заметки/Заметка.md", "Файл%20с%20пробелом.docx#раздел", false, false, []string{"Заметки/Файл с пробелом.docx"}, false},
		{"Заметки/Заметка.md", "Вложения/файл", true, false, []string{"Заметки/Вложения/файл", "Вложения/файл"}, false},
		{"Заметки/Заметка.md", "82%25.docx", false, false, []string{"Заметки/82%.docx"}, false},
		{"Заметки/Заметка.md", "Имя", true, false, []string{"Заметки/Имя", "Имя"}, true},
		{"Заметки/Заметка.md", "../outside.pdf", false, false, []string{"outside.pdf"}, false},
		{"Заметка.md", "../outside.pdf", false, true, nil, false},
		{"Заметка.md", "%2e%2e/outside.pdf", false, true, nil, false},
		{"Заметка.md", "C:%5CWindows%5Cwin.ini", false, true, nil, false},
	}
	for _, item := range cases {
		parsed := vault.ResolveLocalTarget(item.source, item.raw, item.wiki)
		if parsed.Blocked != item.blocked || parsed.WikiBasenameFallback != item.fallback ||
			strings.Join(parsed.Paths, "|") != strings.Join(item.paths, "|") {
			t.Fatalf("target %q from %q: %+v", item.raw, item.source, parsed)
		}
	}
}
