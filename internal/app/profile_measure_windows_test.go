package app

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"atlas/internal/testutil"
	"atlas/internal/vault"
	"github.com/google/uuid"
)

// TestProfileOverheadMeasurement records comparable save/profile measurements
// for the workflow features on the same generated documents. The generous
// bounds are regression guards, not benchmark thresholds for CI hardware.
func TestProfileOverheadMeasurement(t *testing.T) {
	root := t.TempDir()
	home := testutil.TempProfile(t)
	files := map[string]string{}
	paragraph := strings.Repeat("Одинаковый абзац для замера профиля и сохранения. ", 32)
	for index := 0; index < 20; index++ {
		body := fmt.Sprintf("# Заметка %02d\n\n%s\n\n## Раздел\n\n%s\n", index, paragraph, paragraph)
		files[fmt.Sprintf("measure-%02d.md", index)] = body
	}
	writeAppFiles(t, root, files)
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	page := require(t, a.ListDir(ListRequest{SessionRef: ref, DirID: session.RootID, Limit: 50}))
	var nodes []vault.Node
	for _, item := range page.Items {
		if strings.HasPrefix(item.Path, "measure-") {
			nodes = append(nodes, item)
		}
	}
	if len(nodes) != 20 {
		t.Fatalf("measurement notes: %d", len(nodes))
	}
	catalog := require(t, a.Dictionary(ref))
	letters := []rune("абвгдежзийклмнопрстуфхцчшщыэюя")
	for index := 0; index < 200; index++ {
		word := "термин" + string(letters[index%len(letters)]) + string(letters[(index/len(letters))%len(letters)])
		catalog = require(t, a.AddDictionaryWord(DictionaryWordRequest{SessionRef: ref,
			Word: word, ExpectedRevision: catalog.Revision}))
	}
	profileDir := filepath.Join(home, "vaults", session.VaultID)
	beforeBytes := directoryBytes(t, filepath.Join(profileDir, "history"))
	latencies := make([]time.Duration, 0, 40)
	for round := 0; round < 2; round++ {
		for index, node := range nodes {
			doc := require(t, a.ReadFile(FileRequest{SessionRef: ref, FileID: node.ID}))
			started := time.Now()
			require(t, a.SaveFile(SaveRequest{SessionRef: ref, Auto: round == 1, SaveInput: vault.SaveInput{
				FileID: node.ID, ExpectedRevision: doc.Revision,
				Text:    fmt.Sprintf("%s\nПравка раунда %d заметки %02d.\n", doc.Text, round, index),
				EditSeq: round + 1, OperationID: uuid.NewString(),
			}}))
			latencies = append(latencies, time.Since(started))
		}
	}
	historyBytesWith := directoryBytes(t, filepath.Join(profileDir, "history"))
	require(t, a.ClearHistory(ref))
	historyBytesCleared := directoryBytes(t, filepath.Join(profileDir, "history"))
	var total time.Duration
	var maxLatency time.Duration
	for _, value := range latencies {
		total += value
		if value > maxLatency {
			maxLatency = value
		}
	}
	average := total / time.Duration(len(latencies))
	t.Logf("measurement: saves=%d avg=%s max=%s historyBefore=%d historyAfter=%d historyCleared=%d profile=%d",
		len(latencies), average, maxLatency, beforeBytes, historyBytesWith, historyBytesCleared, directoryBytes(t, profileDir))
	if average > 2*time.Second || maxLatency > 5*time.Second {
		t.Fatalf("save latency regression: avg=%s max=%s", average, maxLatency)
	}
	if historyBytesWith <= beforeBytes || historyBytesCleared > historyBytesWith {
		t.Fatalf("history size measurement unexpected: before=%d with=%d cleared=%d",
			beforeBytes, historyBytesWith, historyBytesCleared)
	}
}

func directoryBytes(t *testing.T, root string) int64 {
	t.Helper()
	var total int64
	err := filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return total
}
