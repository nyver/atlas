package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/testutil"
	"atlas/internal/vault"
)

func linkPreviewFixture(t *testing.T) (*App, SessionRef, string, string) {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"Source.md": "# Source\n\n[[Target#Раздел]] [[Target#Dup]] [Long](Target.md#Длинный) [Ext](https://example.test/a) [Out](../outside.md)\n",
		"Target.md": "---\ntitle: Target\n---\n# Target\n\nIntro text.\n\n## Раздел\nПервый текст раздела.\n## Dup\nПервый Dup.\n### Sub\nПодраздел.\n## Dup\nВторой Dup.\n\n## Длинный\n" + strings.Repeat("я", 1500) + "\n",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := New(t.Context(), testutil.TempProfile(t), &testDialogs{directory: root}, true)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		status := require(t, a.JobStatus(JobRequest{SessionRef: ref}))
		if !status.Running && status.Available {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 20}))
	sourceID := ""
	for _, item := range page.Items {
		if item.Path == "Source.md" {
			sourceID = item.ID
		}
	}
	if sourceID == "" {
		t.Fatal("Source.md not listed")
	}
	return a, ref, root, sourceID
}

func TestLinkPreviewSectionBufferLimitAndIsolation(t *testing.T) {
	a, ref, _, sourceID := linkPreviewFixture(t)
	source := vault.Node{ID: sourceID, Path: "Source.md"}
	section := require(t, a.PreviewLink(LinkPreviewRequest{SessionRef: ref, FromID: source.ID, Target: "Target#Раздел", Wiki: true}))
	if section.State != "resolved" || section.Path != "Target.md" || section.Heading != "Раздел" ||
		!strings.Contains(section.Text, "Первый текст раздела.") || strings.Contains(section.Text, "Второй Dup") {
		t.Fatalf("section preview: %+v", section)
	}
	start := require(t, a.PreviewLink(LinkPreviewRequest{SessionRef: ref, FromID: source.ID, Target: "Target.md"}))
	if start.State != "resolved" || strings.Contains(start.Text, "title: Target") || !strings.Contains(start.Text, "Intro text.") {
		t.Fatalf("document preview: %+v", start)
	}
	duplicate := require(t, a.PreviewLink(LinkPreviewRequest{SessionRef: ref, FromID: source.ID, Target: "Target#Dup", Wiki: true}))
	if duplicate.State != "ambiguous" || len(duplicate.Candidates) != 2 || duplicate.Candidates[0].Path != "Target.md" ||
		duplicate.Text != "" {
		t.Fatalf("duplicate heading preview: %+v", duplicate)
	}
	missingAnchor := require(t, a.PreviewLink(LinkPreviewRequest{SessionRef: ref, FromID: source.ID, Target: "Target#Нет"}))
	if missingAnchor.State != "missing_anchor" || missingAnchor.Text != "" {
		t.Fatalf("missing anchor preview: %+v", missingAnchor)
	}
	long := require(t, a.PreviewLink(LinkPreviewRequest{SessionRef: ref, FromID: source.ID, Target: "Target#Длинный"}))
	if !long.Truncated || len([]rune(long.Text)) != 1000 {
		t.Fatalf("long preview not limited: truncated=%v runes=%d", long.Truncated, len([]rune(long.Text)))
	}
	// An altered open buffer wins over the disk copy and is marked as such.
	target := require(t, a.ResolveLink(LinkRequest{ref, source.ID, "Target.md"}))
	buffer := require(t, a.PreviewLink(LinkPreviewRequest{SessionRef: ref, FromID: source.ID, Target: "Target#Раздел",
		Buffers: []vault.OpenNoteBuffer{{FileID: target.ID, BaseRevision: "sha256:" + strings.Repeat("a", 64), EditSeq: 1,
			Text: "---\ntitle: Target\n---\n# Target\n\n## Раздел\nТекст изменённого буфера.\n"}}}))
	if buffer.State != "resolved" || !buffer.Modified || !strings.Contains(buffer.Text, "изменённого буфера") {
		t.Fatalf("buffer preview: %+v", buffer)
	}
	// External and out-of-vault targets never resolve content.
	for _, target := range []string{"https://example.test/a", "../outside.md", "%2e%2e/outside.md", "C:%5CWindows%5Cwin.ini"} {
		blocked := require(t, a.PreviewLink(LinkPreviewRequest{SessionRef: ref, FromID: source.ID, Target: target}))
		if blocked.State == "resolved" || blocked.Text != "" {
			t.Fatalf("unsafe target resolved: %s -> %+v", target, blocked)
		}
	}
	if missing := require(t, a.PreviewLink(LinkPreviewRequest{SessionRef: ref, FromID: source.ID, Target: "Absent.md"})); missing.State != "missing" || missing.Text != "" {
		t.Fatalf("missing target preview: %+v", missing)
	}
}
