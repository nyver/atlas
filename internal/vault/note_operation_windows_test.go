package vault

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestCreateOperationReplayFingerprintAndRevision(t *testing.T) {
	w, _ := workspace(t, "base")
	opID := uuid.NewString()
	input := CreateInput{ParentID: w.RootID, Name: "Отчёт", OperationID: opID}
	node, err := w.Create(t.Context(), input, false)
	if err != nil || node.Path != "Отчёт.md" {
		t.Fatalf("create: %+v, %v", node, err)
	}
	status := w.Operation(opID)
	if status.Status != "saved" || status.Receipt == nil || status.Receipt.FileID != node.ID ||
		status.Receipt.Path != "Отчёт.md" || status.Receipt.Revision != revision(nil) || !status.Receipt.Created {
		t.Fatalf("operation receipt: %+v", status)
	}
	replay, err := w.Create(t.Context(), input, false)
	if err != nil || replay.ID != node.ID {
		t.Fatalf("replay: %+v, %v", replay, err)
	}
	changed := input
	changed.Name = "Другой"
	if _, err := w.Create(t.Context(), changed, false); !errors.Is(err, ErrOperation) {
		t.Fatalf("changed request under same ID accepted: %v", err)
	}
	if _, err := os.Stat(filepath.Join(w.RootPath, "Другой.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("changed request created a file: %v", err)
	}
	entries, err := os.ReadDir(w.RootPath)
	if err != nil || len(entries) != 2 {
		t.Fatalf("duplicate or temporary objects: %v, %v", entries, err)
	}

	// A non-empty publish returns its confirmed content revision.
	root, err := w.ensureDirectory(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := w.publishNew(t.Context(), root, "Текст.md", []byte("готовый текст"))
	root.Close()
	if err != nil || receipt.FileID == "" || receipt.Path != "Текст.md" || !receipt.Created ||
		receipt.Revision != revision([]byte("готовый текст")) {
		t.Fatalf("publish receipt: %+v, %v", receipt, err)
	}
	if got := readDisk(t, w, Node{Path: "Текст.md"}); got != "готовый текст" {
		t.Fatalf("published text: %q", got)
	}
}

func TestCreateOperationReconcilesLostResponse(t *testing.T) {
	w, _ := workspace(t, "base")
	injected := errors.New("response lost")
	w.afterPublish = func(string) error { return injected }
	opID := uuid.NewString()
	input := CreateInput{ParentID: w.RootID, Name: "Сверка", OperationID: opID}
	if _, err := w.Create(t.Context(), input, false); !errors.Is(err, ErrUncertain) {
		t.Fatalf("lost response not uncertain: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(w.RootPath, "Сверка.md")); err != nil || len(data) != 0 {
		t.Fatalf("published file lost: %q, %v", data, err)
	}
	status := w.Operation(opID)
	if status.Status != "saved" || status.Receipt == nil || status.Receipt.Path != "Сверка.md" ||
		status.Receipt.Revision != revision(nil) || status.Receipt.FileID == "" {
		t.Fatalf("reconciled operation: %+v", status)
	}
	w.afterPublish = nil
	replay, err := w.Create(t.Context(), input, false)
	if err != nil || replay.Path != "Сверка.md" || replay.ID != status.Receipt.FileID {
		t.Fatalf("repeat after reconciliation: %+v, %v", replay, err)
	}
	entries, err := os.ReadDir(w.RootPath)
	if err != nil || len(entries) != 2 {
		t.Fatalf("reconciled repeat created duplicates: %v, %v", entries, err)
	}

	// A different on-disk revision stays ambiguous and shows the path to check.
	ambiguousID := uuid.NewString()
	w.afterPublish = func(string) error { return injected }
	if _, err := w.Create(t.Context(), CreateInput{ParentID: w.RootID, Name: "Проверить", OperationID: ambiguousID}, false); !errors.Is(err, ErrUncertain) {
		t.Fatalf("second lost response not uncertain: %v", err)
	}
	w.afterPublish = nil
	putFile(t, filepath.Join(w.RootPath, "Проверить.md"), "другой текст")
	ambiguous := w.Operation(ambiguousID)
	if ambiguous.Status != "uncertain" || ambiguous.Receipt == nil || ambiguous.Receipt.Path != "Проверить.md" ||
		ambiguous.Receipt.Revision != revision(nil) {
		t.Fatalf("ambiguous operation: %+v", ambiguous)
	}
	if _, err := w.Create(t.Context(), CreateInput{ParentID: w.RootID, Name: "Проверить", OperationID: ambiguousID}, false); !errors.Is(err, ErrUncertain) {
		t.Fatalf("ambiguous repeat rewrote the file: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(w.RootPath, "Проверить.md")); err != nil || string(data) != "другой текст" {
		t.Fatalf("ambiguous repeat changed disk: %q, %v", data, err)
	}
}
