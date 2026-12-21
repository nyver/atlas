package app

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"atlas/internal/render"
	"atlas/internal/testutil"
	"github.com/google/uuid"
)

func TestPDFBridgeValidationRevisionAndFailures(t *testing.T) {
	root, home := t.TempDir(), testutil.TempProfile(t)
	writeDeleteFixture(t, root, "00.md", "# База\n")
	writeDeleteFixture(t, root, "doc.pdf", "%PDF-1.4\n% minimal placeholder\n")
	writeDeleteFixture(t, root, "bad.pdf", "not a pdf")
	writeDeleteFixture(t, root, "text.txt", "not a pdf")
	a := New(t.Context(), home, &testDialogs{directory: root}, false)
	t.Cleanup(func() { Shutdown(a) })
	session := require(t, a.ChooseVault(ChooseRequest{})).Session
	ref := SessionRef{session.SessionID}
	doc := deleteNodeNamed(t, a, ref, session.RootID, "doc.pdf")
	bad := deleteNodeNamed(t, a, ref, session.RootID, "bad.pdf")
	text := deleteNodeNamed(t, a, ref, session.RootID, "text.txt")

	info := require(t, a.PreparePDF(PDFInfoRequest{SessionRef: ref, FileID: doc.ID}))
	if info.FileID != doc.ID || info.Path != "doc.pdf" || len(info.Revision) != 71 {
		t.Fatalf("PDF info: %+v", info)
	}
	expectCode(t, a.PreparePDF(PDFInfoRequest{SessionRef: ref, FileID: bad.ID}), "PDF_FORMAT")
	expectCode(t, a.PreparePDF(PDFInfoRequest{SessionRef: ref, FileID: text.ID}), "UNSUPPORTED")
	expectCode(t, a.PreparePDF(PDFInfoRequest{SessionRef: ref, FileID: "invalid"}), "INVALID_OPERATION")

	badData, err := os.ReadFile(filepath.Join(root, "bad.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	badSum := sha256.Sum256(badData)
	badRevision := "sha256:" + hex.EncodeToString(badSum[:])
	base := PDFRequest{SessionRef: ref, FileID: doc.ID, Revision: info.Revision, Page: 1, JobID: uuid.NewString()}
	for _, scenario := range []struct {
		code string
		edit func(*PDFRequest)
	}{
		{"INVALID_OPERATION", func(req *PDFRequest) { req.JobID = "bad" }},
		{"INVALID_OPERATION", func(req *PDFRequest) { req.FileID = "invalid" }},
		{"INVALID_OPERATION", func(req *PDFRequest) { req.Page = 0 }},
		{"INVALID_OPERATION", func(req *PDFRequest) { req.Page = 100001 }},
		{"INVALID_OPERATION", func(req *PDFRequest) { req.Revision = "old" }},
		{"PDF_FORMAT", func(req *PDFRequest) { req.FileID = bad.ID; req.Revision = badRevision }},
		{"UNSUPPORTED", func(req *PDFRequest) { req.FileID = text.ID }},
		{"REVISION_CONFLICT", func(req *PDFRequest) { req.Revision = "sha256:" + strings.Repeat("0", 64) }},
	} {
		request := base
		scenario.edit(&request)
		if response := a.RenderPDF(request); response.OK || response.Error.Code != scenario.code {
			t.Fatalf("expected %s, got %+v", scenario.code, response)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "doc.pdf"), []byte("%PDF-1.4\nchanged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if response := a.RenderPDF(base); response.OK || response.Error.Code != "REVISION_CONFLICT" {
		t.Fatalf("changed PDF revision accepted: %+v", response)
	}
	expectCode(t, a.CancelPDF(JobRequest{SessionRef: ref, JobID: "bad"}), "INVALID_OPERATION")
	expectCode(t, a.CancelPDF(JobRequest{SessionRef: SessionRef{"other"}, JobID: uuid.NewString()}), "SESSION_CLOSED")

	if failure := failureFor(render.ErrPassword); failure.Code != "PDF_PASSWORD" || failure.Retryable {
		t.Fatalf("password failure: %+v", failure)
	}
	if failure := failureFor(render.ErrFormat); failure.Code != "PDF_FORMAT" {
		t.Fatalf("format failure: %+v", failure)
	}
	if failure := failureFor(render.ErrPage); failure.Code != "PDF_PAGE" {
		t.Fatalf("page failure: %+v", failure)
	}
	if failure := failureFor(render.ErrLimit); failure.Code != "LIMIT" {
		t.Fatalf("limit failure: %+v", failure)
	}
}
