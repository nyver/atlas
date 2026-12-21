package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/testutil"
)

type reportDialogs struct {
	testDialogs
	destination string
}

func (d *reportDialogs) SaveDiagnostics() (string, error) { return d.destination, nil }

func TestDiagnosticsSnapshotAndExactExport(t *testing.T) {
	root, home := fixture(t), testutil.TempProfile(t)
	const skipped = "Особый файл.bin"
	if err := os.WriteFile(filepath.Join(root, skipped), []byte("synthetic-body"), 0600); err != nil {
		t.Fatal(err)
	}
	// Deliberately keep an otherwise supported extension beyond the indexing limit.
	const oversized = "Длинная заметка.md"
	file, err := os.Create(filepath.Join(root, oversized))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(file.Truncate(6<<20), file.Close()); err != nil {
		t.Fatal(err)
	}
	dialog := &reportDialogs{testDialogs: testDialogs{directory: root}}
	a := New(t.Context(), home, dialog, true)
	SetBuildVersions(a, "test-version", "test-sqlite")
	t.Cleanup(func() { Shutdown(a) })
	opened := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{opened.SessionID}
	deadline := time.Now().Add(10 * time.Second)
	for require(t, a.JobStatus(JobRequest{SessionRef: ref})).Running {
		if time.Now().After(deadline) {
			t.Fatal("index did not finish")
		}
		time.Sleep(15 * time.Millisecond)
	}
	view := require(t, a.Diagnostics(ref))
	if view.Application != "test-version" || view.Index.Indexed == 0 || view.Index.LastSuccess == "" ||
		view.Index.Bytes == 0 || len(view.Index.Issues) == 0 {
		t.Fatalf("incomplete diagnostic snapshot: %+v", view)
	}
	var missingJava bool
	for _, engine := range view.Engines {
		if engine.Name == "Java" {
			missingJava = engine.State == "unavailable"
		}
	}
	if !missingJava {
		t.Fatal("unset Java was presented as available")
	}
	log := filepath.Join(home, "vaults", opened.VaultID, "logs", "atlas.log")
	if data, err := os.ReadFile(log); err != nil || !strings.Contains(string(data), `"module":"index"`) ||
		strings.Contains(string(data), root) || strings.Contains(string(data), "synthetic-body") {
		t.Fatalf("index log failed or exposed private data: %v", err)
	}
	preview := require(t, a.PrepareDiagnosticReport(DiagnosticRequest{SessionRef: ref}))
	if !json.Valid([]byte(preview.Text)) || strings.Contains(preview.Text, oversized) ||
		strings.Contains(preview.Text, "synthetic-body") || strings.Contains(preview.Text, "path") {
		t.Fatal("default report exposed a path or source")
	}
	req := DiagnosticSaveRequest{SessionRef: ref, ID: preview.ID}
	if !require(t, a.SaveDiagnosticReport(req)).Cancelled {
		t.Fatal("cancel not propagated")
	}
	dialog.destination = filepath.Join(t.TempDir(), "report.json")
	require(t, a.SaveDiagnosticReport(req))
	if data, err := os.ReadFile(dialog.destination); err != nil || string(data) != preview.Text {
		t.Fatalf("export differs from preview: %v", err)
	}
	if a.SaveDiagnosticReport(req).OK {
		t.Fatal("accepted replay")
	}
	including := require(t, a.PrepareDiagnosticReport(DiagnosticRequest{SessionRef: ref, IncludePaths: true}))
	if !strings.Contains(including.Text, oversized) || strings.Contains(including.Text, root) {
		t.Fatal("relative paths unavailable or unsafe")
	}
	require(t, a.CloseVault(ref))
	if a.Diagnostics(ref).OK || a.SaveDiagnosticReport(DiagnosticSaveRequest{ref, including.ID}).OK {
		t.Fatal("retained diagnostic access after session close")
	}
}

func TestDiagnosticLogRotatesFiveFiles(t *testing.T) {
	profile := testutil.TempProfile(t)
	log := diagnosticLog{profile: profile, limit: 600}
	const secret = "never-log-sensitive-prompt"
	outcome := renderOutcome(errors.New(secret))
	for range 30 {
		if err := log.write(renderModule, outcome, time.Millisecond, 1, 0); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(filepath.Join(profile, "logs"))
	if err != nil || len(entries) != 5 {
		t.Fatalf("rotation: %d files, error %v", len(entries), err)
	}
	for _, entry := range entries {
		content, err := os.ReadFile(filepath.Join(profile, "logs", entry.Name()))
		if err != nil || int64(len(content)) > log.limit || strings.Contains(string(content), secret) {
			t.Fatalf("invalid rotated log: %s (%v)", entry.Name(), err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
			var fields map[string]any
			if json.Unmarshal([]byte(line), &fields) != nil || len(fields) != 8 || fields["module"] != "render" {
				t.Fatal("journal allowed unexpected data")
			}
		}
	}
}
