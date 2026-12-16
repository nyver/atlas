package index

import (
	"path/filepath"
	"testing"
)

func TestProbeFTS5(t *testing.T) {
	version, err := Probe(t.Context(), filepath.Join(t.TempDir(), "probe.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("SQLite %s supports FTS5 with Cyrillic token matching", version)
}
