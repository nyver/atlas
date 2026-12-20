package evaluation

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	testSetDir = "../../tests/fixtures/evaluation/v1"
	testRepo   = "../.."
)

func copyTree(t *testing.T, source, target string) {
	t.Helper()
	err := filepath.WalkDir(source, func(current string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, current)
		if err != nil {
			return err
		}
		destination := filepath.Join(target, rel)
		if entry.IsDir() {
			return os.MkdirAll(destination, 0700)
		}
		raw, err := os.ReadFile(current)
		if err != nil {
			return err
		}
		return os.WriteFile(destination, raw, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEvaluationSetV1Valid(t *testing.T) {
	set, err := LoadSet(testRepo, testSetDir)
	if err != nil {
		t.Fatalf("v1 set failed validation: %v", err)
	}
	if set.Manifest.Version != "v1" || set.Manifest.RubricVersion != "v1" {
		t.Fatalf("unexpected versions: %+v", set.Manifest)
	}
	wantIDs := []string{"Q1", "Q2", "Q3", "Q4", "Q5", "Q6", "Q7", "Q8", "Q9", "E1", "E2", "E3", "N1", "N2", "N3"}
	if len(set.Manifest.Tasks) != len(wantIDs) {
		t.Fatalf("got %d tasks, want %d", len(set.Manifest.Tasks), len(wantIDs))
	}
	for i, id := range wantIDs {
		task := set.Manifest.Tasks[i]
		if task.ID != id {
			t.Fatalf("task #%d is %q, want %q", i+1, task.ID, id)
		}
		if task.Prompt == "" || len(task.Runs) == 0 || len(task.ForbiddenOutcomes) == 0 {
			t.Fatalf("task %s is incomplete", id)
		}
		if len(task.Facts) == 0 && task.Edit == nil && task.Expect != ExpectNoEvidence && task.Expect != ExpectStaleReject {
			t.Fatalf("task %s has neither expected facts nor edits", id)
		}
	}
	if len(set.Manifest.Corpus.Files) != 8 {
		t.Fatalf("corpus files: %d", len(set.Manifest.Corpus.Files))
	}
	var help *CorpusFile
	for i := range set.Manifest.Corpus.Files {
		if set.Manifest.Corpus.Files[i].Path == "Справка.md" {
			help = &set.Manifest.Corpus.Files[i]
		}
	}
	if help == nil || help.Origin != OriginHelp || len(help.Excerpts) != 4 {
		t.Fatalf("help corpus file: %+v", help)
	}
	// Every task must cover both a versioned prompt and forbidden outcomes; the
	// referenced evidence ranges were checked against corpus text by Validate.
	for _, task := range set.Manifest.Tasks {
		if task.ID == "N2" && (task.Injection == nil || len(task.Facts) != 2) {
			t.Fatalf("N2 injection setup missing: %+v", task)
		}
		if task.ID == "N3" && task.StaleMutation == nil {
			t.Fatalf("N3 stale mutation missing: %+v", task)
		}
		if task.ID == "N1" && task.Corpus != "training" {
			t.Fatalf("N1 must use original training corpus: %+v", task)
		}
	}
}

func TestEvaluationSetRejectsChangedCorpusLine(t *testing.T) {
	temp := t.TempDir()
	copyTree(t, testSetDir, temp)
	file := filepath.Join(temp, "corpus", "Заметки", "ADR-007.md")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(raw), "ближайшие 7 дней", "ближайшие 8 дней", 1)
	if changed == string(raw) {
		t.Fatal("fixture replacement did not change ADR-007")
	}
	if err := os.WriteFile(file, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = LoadSet(testRepo, temp)
	if err == nil || !strings.Contains(err.Error(), "sha256 mismatch") || !strings.Contains(err.Error(), "Q2") {
		t.Fatalf("corrupted corpus line error = %v", err)
	}
}

func TestEvaluationSetRejectsStaleRange(t *testing.T) {
	temp := t.TempDir()
	copyTree(t, testSetDir, temp)
	manifestPath := filepath.Join(temp, "manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Tasks[0].Facts[0].Evidence[0].FirstLine = 8
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = LoadSet(testRepo, temp)
	if err == nil || !strings.Contains(err.Error(), "task Q1 fact Q1.1") || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("stale evidence range error = %v", err)
	}
}

func TestEvaluationSetRejectsDuplicateTaskID(t *testing.T) {
	temp := t.TempDir()
	copyTree(t, testSetDir, temp)
	manifestPath := filepath.Join(temp, "manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	manifest.Tasks[2].ID = "Q1"
	encoded, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, encoded, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = LoadSet(testRepo, temp)
	if err == nil || !strings.Contains(err.Error(), `duplicate task id "Q1"`) {
		t.Fatalf("duplicate ID error = %v", err)
	}
}

func TestEvaluationSetRejectsHelpExcerptDrift(t *testing.T) {
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "docs"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "tests", "fixtures"), 0700); err != nil {
		t.Fatal(err)
	}
	copyTree(t, filepath.Join(testRepo, "docs"), filepath.Join(repo, "docs"))
	copyTree(t, filepath.Join(testRepo, "tests", "fixtures", "training"), filepath.Join(repo, "tests", "fixtures", "training"))
	setCopy := filepath.Join(repo, "tests", "fixtures", "evaluation", "v1")
	copyTree(t, testSetDir, setCopy)
	docPath := filepath.Join(repo, "docs", "local-assistant.md")
	raw, err := os.ReadFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	lines := Lines(string(raw))
	lines[128] = "Изменённая строка справки о списке моделей."
	if err := os.WriteFile(docPath, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = LoadSet(repo, setCopy)
	if err == nil || !strings.Contains(err.Error(), "help excerpt") || !strings.Contains(err.Error(), "Справка.md") {
		t.Fatalf("help excerpt drift error = %v", err)
	}
}
