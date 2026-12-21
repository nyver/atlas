package vault

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDictionaryProfileWordsRevisionAndIsolation(t *testing.T) {
	w, _ := workspace(t, "# Note\n")
	catalog, err := w.Dictionary()
	if err != nil || catalog.Revision != "" || len(catalog.Words) != 0 {
		t.Fatalf("initial dictionary: %+v %v", catalog, err)
	}
	if _, err := w.AddDictionaryWord("  ", catalog.Revision); !errors.Is(err, ErrDictionaryWord) {
		t.Fatalf("empty word accepted: %v", err)
	}
	if _, err := w.AddDictionaryWord("bad word", catalog.Revision); !errors.Is(err, ErrDictionaryWord) {
		t.Fatalf("word with space accepted: %v", err)
	}
	catalog, err = w.AddDictionaryWord("  Атласиум ", catalog.Revision)
	if err != nil || len(catalog.Words) != 1 || catalog.Words[0] != "атласиум" || catalog.Revision == "" {
		t.Fatalf("add word: %+v %v", catalog, err)
	}
	if _, err := w.AddDictionaryWord("АТЛАСИУМ", "stale"); !errors.Is(err, ErrDictionaryStale) {
		t.Fatalf("stale add accepted: %v", err)
	}
	again, err := w.AddDictionaryWord("атласиум", catalog.Revision)
	if err != nil || again.Revision != catalog.Revision || len(again.Words) != 1 {
		t.Fatalf("duplicate word changed catalog: %+v %v", again, err)
	}
	catalog, err = w.AddDictionaryWord("Éclair", catalog.Revision)
	if err != nil || len(catalog.Words) != 2 {
		t.Fatalf("second word: %+v %v", catalog, err)
	}
	reopened, err := Open(w.RootPath, w.VaultID, w.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := reopened.Dictionary()
	if err != nil || reloaded.Revision != catalog.Revision || len(reloaded.Words) != 2 {
		t.Fatalf("restart dictionary: %+v %v", reloaded, err)
	}
	if _, err := w.RemoveDictionaryWord("атласиум", "stale"); !errors.Is(err, ErrDictionaryStale) {
		t.Fatalf("stale remove accepted: %v", err)
	}
	if _, err := w.RemoveDictionaryWord("missing", reloaded.Revision); !errors.Is(err, ErrDictionaryMissing) {
		t.Fatalf("missing remove accepted: %v", err)
	}
	removed, err := w.RemoveDictionaryWord("Атласиум", reloaded.Revision)
	if err != nil || len(removed.Words) != 1 || removed.Words[0] != "éclair" || removed.Revision == reloaded.Revision {
		t.Fatalf("remove word: %+v %v", removed, err)
	}
	raw, err := os.ReadFile(filepath.Join(w.DataDir, "dictionary.json"))
	if err != nil || !strings.Contains(string(raw), `"schemaVersion":1`) {
		t.Fatalf("dictionary file: %q %v", raw, err)
	}
	// Another profile has its own independent dictionary.
	other, _ := workspace(t, "# Other\n")
	otherCatalog, err := other.Dictionary()
	if err != nil || len(otherCatalog.Words) != 0 {
		t.Fatalf("profile isolation: %+v %v", otherCatalog, err)
	}
	if _, err := other.AddDictionaryWord("термин", otherCatalog.Revision); err != nil {
		t.Fatal(err)
	}
	if own, err := w.Dictionary(); err != nil || len(own.Words) != 1 {
		t.Fatalf("own dictionary changed by another profile: %+v %v", own, err)
	}
}
