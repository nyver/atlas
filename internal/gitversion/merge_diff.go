package gitversion

import (
	"bytes"
	"fmt"
	"slices"
	"sort"
)

const maxLineDiffCells = 4_000_000

type diffHunk struct {
	start, end int
	lines      [][]byte
}

type textPiece struct {
	kind  byte // 'u' unchanged, 'a' automatic replacement, 'b' conflict block
	lines [][]byte
	block int
}

type conflictBlock struct {
	baseLines, localLines, remoteLines [][]byte
	startLine                          int
}

type sideHunk struct {
	diffHunk
	side byte // 'L', 'R', 'B' (identical on both sides)
}

func splitLines(raw []byte) [][]byte {
	if len(raw) == 0 {
		return nil
	}
	lines := make([][]byte, 0, bytes.Count(raw, []byte{'\n'})+1)
	start := 0
	for i, b := range raw {
		if b == '\n' {
			lines = append(lines, raw[start:i+1])
			start = i + 1
		}
	}
	if start < len(raw) {
		lines = append(lines, raw[start:])
	}
	return lines
}

func linesEqual(a, b [][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !bytes.Equal(a[i], b[i]) {
			return false
		}
	}
	return true
}

func lineIDsPair(a, b [][]byte) ([]int, []int) {
	seen := make(map[string]int, len(a)+len(b))
	idsA := make([]int, len(a))
	idsB := make([]int, len(b))
	for i, line := range a {
		key := string(line)
		id, ok := seen[key]
		if !ok {
			id = len(seen)
			seen[key] = id
		}
		idsA[i] = id
	}
	for i, line := range b {
		key := string(line)
		id, ok := seen[key]
		if !ok {
			id = len(seen)
			seen[key] = id
		}
		idsB[i] = id
	}
	return idsA, idsB
}

// diffHunks computes replacement hunks that turn base into side. Line bytes
// (including BOM and EOL) are never altered. If the middle region is too large
// for a bounded LCS table, one whole-region replacement is returned.
func diffHunks(base, side [][]byte) []diffHunk {
	n, m := len(base), len(side)
	prefix := 0
	for prefix < n && prefix < m && bytes.Equal(base[prefix], side[prefix]) {
		prefix++
	}
	suffix := 0
	for suffix < n-prefix && suffix < m-prefix && bytes.Equal(base[n-1-suffix], side[m-1-suffix]) {
		suffix++
	}
	a := base[prefix : n-suffix]
	b := side[prefix : m-suffix]
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	if len(a) == 0 {
		return []diffHunk{{start: prefix, end: prefix, lines: b}}
	}
	if len(b) == 0 {
		return []diffHunk{{start: prefix, end: n - suffix, lines: nil}}
	}
	if len(a)*len(b) > maxLineDiffCells {
		return []diffHunk{{start: prefix, end: n - suffix, lines: b}}
	}
	idsA, idsB := lineIDsPair(a, b)
	an, bm := len(a), len(b)
	width := bm + 1
	dp := make([]int32, (an+1)*width)
	for i := an - 1; i >= 0; i-- {
		for j := bm - 1; j >= 0; j-- {
			if idsA[i] == idsB[j] {
				dp[i*width+j] = dp[(i+1)*width+j+1] + 1
			} else if dp[(i+1)*width+j] >= dp[i*width+j+1] {
				dp[i*width+j] = dp[(i+1)*width+j]
			} else {
				dp[i*width+j] = dp[i*width+j+1]
			}
		}
	}
	var hunks []diffHunk
	i, j, pos := 0, 0, prefix
	for i < an || j < bm {
		if i < an && j < bm && idsA[i] == idsB[j] {
			pos++
			i++
			j++
			continue
		}
		start := pos
		var replacement [][]byte
		for i < an || j < bm {
			if i < an && j < bm && idsA[i] == idsB[j] {
				break
			}
			if i < an && (j >= bm || dp[(i+1)*width+j] >= dp[i*width+j+1]) {
				i++
				pos++
			} else {
				replacement = append(replacement, b[j])
				j++
			}
		}
		hunks = append(hunks, diffHunk{start: start, end: pos, lines: replacement})
	}
	return hunks
}

func hunkConflict(a, b sideHunk) bool {
	aInsert := a.start == a.end
	bInsert := b.start == b.end
	switch {
	case aInsert && bInsert:
		return a.start == b.start
	case aInsert:
		return b.start < a.start && a.start < b.end
	case bInsert:
		return a.start < b.start && b.start < a.end
	default:
		return a.start < b.end && b.start < a.end
	}
}

func applyHunks(base [][]byte, hunks []sideHunk, start, end int) [][]byte {
	sorted := slices.Clone(hunks)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].start != sorted[j].start {
			return sorted[i].start < sorted[j].start
		}
		return sorted[i].end < sorted[j].end
	})
	out := make([][]byte, 0, end-start)
	pos := start
	for _, h := range sorted {
		if h.start < start || h.end > end || h.start < pos {
			continue
		}
		out = append(out, base[pos:h.start]...)
		out = append(out, h.lines...)
		pos = h.end
	}
	out = append(out, base[pos:end]...)
	return out
}

// mergeLines performs a line-based three-way merge over exact byte lines.
// Identical edits are applied once, independent edits automatically, and
// overlapping edits become blocks that require an explicit local/remote choice.
func mergeLines(base, local, remote [][]byte) ([]textPiece, []conflictBlock) {
	localHunks := diffHunks(base, local)
	remoteHunks := diffHunks(base, remote)
	usedRemote := make([]bool, len(remoteHunks))
	all := make([]sideHunk, 0, len(localHunks)+len(remoteHunks))
	for _, l := range localHunks {
		matched := -1
		for j, r := range remoteHunks {
			if !usedRemote[j] && l.start == r.start && l.end == r.end && linesEqual(l.lines, r.lines) {
				matched = j
				break
			}
		}
		if matched >= 0 {
			usedRemote[matched] = true
			all = append(all, sideHunk{l, 'B'})
		} else {
			all = append(all, sideHunk{l, 'L'})
		}
	}
	for j, r := range remoteHunks {
		if !usedRemote[j] {
			all = append(all, sideHunk{r, 'R'})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].start != all[j].start {
			return all[i].start < all[j].start
		}
		if all[i].end != all[j].end {
			return all[i].end < all[j].end
		}
		return all[i].side < all[j].side
	})

	type group struct {
		items      []sideHunk
		start, end int
	}
	var groups []group
	for _, h := range all {
		joined := false
		if len(groups) > 0 {
			current := &groups[len(groups)-1]
			for _, item := range current.items {
				if hunkConflict(item, h) {
					joined = true
					break
				}
			}
			if joined {
				current.items = append(current.items, h)
				current.start = min(current.start, h.start)
				current.end = max(current.end, h.end)
			}
		}
		if !joined {
			groups = append(groups, group{items: []sideHunk{h}, start: h.start, end: h.end})
		}
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].start != groups[j].start {
			return groups[i].start < groups[j].start
		}
		return groups[i].end < groups[j].end
	})

	var pieces []textPiece
	var blocks []conflictBlock
	pos := 0
	outputLine := 0
	appendPiece := func(kind byte, lines [][]byte, block int) {
		pieces = append(pieces, textPiece{kind: kind, lines: lines, block: block})
		if kind != 'b' {
			outputLine += len(lines)
		}
	}
	for _, g := range groups {
		if g.start < pos {
			// Defensive: overlapping groups must have been merged above.
			continue
		}
		if g.start > pos {
			appendPiece('u', base[pos:g.start], 0)
		}
		var localPart, remotePart []sideHunk
		hasLocal, hasRemote, identical := false, false, false
		for _, item := range g.items {
			switch item.side {
			case 'L':
				hasLocal = true
				localPart = append(localPart, item)
			case 'R':
				hasRemote = true
				remotePart = append(remotePart, item)
			case 'B':
				hasLocal, hasRemote, identical = true, true, true
				localPart = append(localPart, sideHunk{item.diffHunk, 'L'})
				remotePart = append(remotePart, sideHunk{item.diffHunk, 'R'})
			}
		}
		localLines := applyHunks(base, localPart, g.start, g.end)
		remoteLines := applyHunks(base, remotePart, g.start, g.end)
		switch {
		case !hasRemote || !hasLocal || identical || linesEqual(localLines, remoteLines):
			lines := localLines
			if !hasLocal {
				lines = remoteLines
			}
			appendPiece('a', lines, 0)
		default:
			blockIndex := len(blocks)
			blocks = append(blocks, conflictBlock{
				baseLines:   slices.Clone(base[g.start:g.end]),
				localLines:  localLines,
				remoteLines: remoteLines,
				startLine:   outputLine,
			})
			pieces = append(pieces, textPiece{kind: 'b', block: blockIndex})
		}
		pos = g.end
	}
	if pos < len(base) {
		appendPiece('u', base[pos:], 0)
	}
	return pieces, blocks
}

func renderPieces(pieces []textPiece, blocks []conflictBlock, choices []string) ([]byte, int) {
	var out bytes.Buffer
	unresolved := 0
	for _, piece := range pieces {
		switch piece.kind {
		case 'u', 'a':
			for _, line := range piece.lines {
				out.Write(line)
			}
		case 'b':
			block := blocks[piece.block]
			choice := ""
			if piece.block < len(choices) {
				choice = choices[piece.block]
			}
			switch choice {
			case "local":
				for _, line := range block.localLines {
					out.Write(line)
				}
			case "remote":
				for _, line := range block.remoteLines {
					out.Write(line)
				}
			default:
				unresolved++
				fmt.Fprintf(&out, "<<<<<<< Не выбран блок %d >>>>>>>\n", piece.block+1)
			}
		}
	}
	return out.Bytes(), unresolved
}
