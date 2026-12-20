package vault

import (
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestImageMarkersPreservedOnRename(t *testing.T) {
	source := "[ссылка](Image.png)\n\n![План](Image.png)<!--atlas-image {\"width\":480,\"caption\":\"Этаж 1\"}-->\n\n![[Image.png|320]]<!--atlas-image {\"caption\":\"Старый\"}-->\n"
	w, note := workspaceFile(t, "Заметка.md", source)
	putTree(t, w, map[string]string{"Image.png": "png"})
	target := mustLookup(t, w, "Image.png")
	w.Incoming = func(string) ([]IncomingLink, error) {
		return []IncomingLink{
			{SourcePath: note.Path, Revision: revision([]byte(source)), Raw: "Image.png", Relation: "markdown", Line: 1},
			{SourcePath: note.Path, Revision: revision([]byte(source)), Raw: "Image.png", Relation: "embed", Line: 3},
			{SourcePath: note.Path, Revision: revision([]byte(source)), Raw: "Image.png", Relation: "embed", Wiki: true, Line: 5},
		}, nil
	}
	if _, err := w.Rename(t.Context(), RenameInput{NodeID: target.ID, Name: "План.png", OperationID: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	got := readDisk(t, w, mustLookup(t, w, "Заметка.md"))
	if !strings.Contains(got, "![План](План.png)<!--atlas-image {\"width\":480,\"caption\":\"Этаж 1\"}-->") ||
		!strings.Contains(got, "![[План.png|320]]<!--atlas-image {\"caption\":\"Старый\"}-->") ||
		!strings.Contains(got, "[ссылка](План.png)") {
		t.Fatalf("markers or targets changed:\n%s", got)
	}
}
