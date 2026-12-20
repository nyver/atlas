package gitversion

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func mergedBytes(t *testing.T, base, local, remote string, choices ...string) (string, int, int) {
	t.Helper()
	pieces, blocks := mergeLines(splitLines([]byte(base)), splitLines([]byte(local)), splitLines([]byte(remote)))
	out, unresolved := renderPieces(pieces, blocks, choices)
	return string(out), len(blocks), unresolved
}

func TestMergeLinesIndependentInsertions(t *testing.T) {
	base := "one\ntwo\nthree\nfour\n"
	local := "one\nlocal insert\ntwo\nthree\nfour\n"
	remote := "one\ntwo\nthree\nremote insert\nfour\n"
	out, blocks, unresolved := mergedBytes(t, base, local, remote)
	if blocks != 0 || unresolved != 0 {
		t.Fatalf("blocks=%d unresolved=%d out=%q", blocks, unresolved, out)
	}
	want := "one\nlocal insert\ntwo\nthree\nremote insert\nfour\n"
	if out != want {
		t.Fatalf("got %q want %q", out, want)
	}
}

func TestMergeLinesIdenticalChangesAppliedOnce(t *testing.T) {
	base := "a\nb\nc\n"
	local := "a\nB\nc\n"
	remote := "a\nB\nc\n"
	out, blocks, _ := mergedBytes(t, base, local, remote)
	if blocks != 0 || out != "a\nB\nc\n" {
		t.Fatalf("blocks=%d out=%q", blocks, out)
	}
}

func TestMergeLinesTwoConflictsInOneDocument(t *testing.T) {
	base := "title\npara one old\nmiddle\npara two old\nend\n"
	local := "title\nlocal extra\npara one local\nmiddle\npara two local\nend\n"
	remote := "title\npara one remote\nmiddle\npara two remote\nend\n"
	pieces, blocks := mergeLines(splitLines([]byte(base)), splitLines([]byte(local)), splitLines([]byte(remote)))
	if len(blocks) != 2 {
		t.Fatalf("expected 2 blocks, got %d: %+v", len(blocks), blocks)
	}
	// Block 1 local has the independent insertion plus local paragraph edit;
	// resolving block 1 locally keeps the insertion.
	out, unresolved := renderPieces(pieces, blocks, []string{"local", "remote"})
	if unresolved != 0 {
		t.Fatalf("unresolved=%d", unresolved)
	}
	want := "title\nlocal extra\npara one local\nmiddle\npara two remote\nend\n"
	if string(out) != want {
		t.Fatalf("got %q want %q", out, want)
	}
	out, unresolved = renderPieces(pieces, blocks, []string{"", ""})
	if unresolved != 2 || !strings.Contains(string(out), "Не выбран блок 1") || !strings.Contains(string(out), "Не выбран блок 2") {
		t.Fatalf("unexpected unresolved preview: %d %q", unresolved, out)
	}
}

func TestMergeLinesIndependentInsertionsAtSamePositionDiffer(t *testing.T) {
	base := "a\nb\n"
	local := "a\nL\nb\n"
	remote := "a\nR\nb\n"
	_, blocks := mergeLines(splitLines([]byte(base)), splitLines([]byte(local)), splitLines([]byte(remote)))
	if len(blocks) != 1 {
		t.Fatalf("different insertions at the same position must form one block, got %d", len(blocks))
	}
}

func TestMergeLinesPreservesBOMAndCRLF(t *testing.T) {
	bom := "\xef\xbb\xbf"
	base := bom + "line1\r\nline2\r\nline3\r\n"
	local := bom + "line1 local\r\nline2\r\nline3\r\n"
	remote := bom + "line1\r\nline2\r\nline3 remote\r\n"
	out, blocks, _ := mergedBytes(t, base, local, remote)
	if blocks != 0 {
		t.Fatalf("blocks=%d", blocks)
	}
	want := bom + "line1 local\r\nline2\r\nline3 remote\r\n"
	if out != want {
		t.Fatalf("got %q want %q", out, want)
	}
}

func TestMergeLinesFinalNewlinePreserved(t *testing.T) {
	out, blocks, _ := mergedBytes(t, "a\nb", "a\nb\n", "x\na\nb")
	if blocks != 0 {
		t.Fatalf("blocks=%d", blocks)
	}
	if out != "x\na\nb\n" {
		t.Fatalf("got %q", out)
	}
	if !bytes.HasSuffix([]byte(out), []byte("\n")) {
		t.Fatalf("final newline lost: %q", out)
	}
}

func TestMergeLinesFallbackForLargeRegions(t *testing.T) {
	var base, local, remote strings.Builder
	for i := 0; i < 2100; i++ {
		fmt.Fprintf(&base, "line %d\n", i)
		fmt.Fprintf(&local, "local %d\n", i)
		fmt.Fprintf(&remote, "remote %d\n", i)
	}
	_, blocks := mergeLines(splitLines([]byte(base.String())), splitLines([]byte(local.String())), splitLines([]byte(remote.String())))
	if len(blocks) == 0 {
		t.Fatal("large rewrite should surface as a conflict block instead of silently applying")
	}
}
