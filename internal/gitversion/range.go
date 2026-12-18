package gitversion

import (
	"context"
	"errors"
	"strings"

	"atlas/internal/vault"
)

// FileDiff is one file's part of a commit..commit range diff.
type FileDiff struct {
	Path  string `json:"path"`
	Diff  string `json:"diff"`
	Bytes int    `json:"bytes"`
}

// Range describes the composition of a version range. Total counts every
// changed file; Files carries at most maxRangeFiles entries with diffs while
// the cumulative diff stays within MaxDiff. Truncated means the range must be
// narrowed before analysis.
type Range struct {
	Files     []FileDiff `json:"files"`
	Total     int        `json:"total"`
	Truncated bool       `json:"truncated"`
}

const maxRangeFiles = 200

// RangeDiff reads the diff between two commits with local read-only git calls.
// It never touches the worktree, the index or the network.
func (r *Repository) RangeDiff(ctx context.Context, from, to string) (Range, error) {
	if err := r.requireTrusted(ctx); err != nil {
		return Range{}, err
	}
	if !oid(from) || !oid(to) || from == to {
		return Range{}, vault.ErrOperation
	}
	for _, commit := range []string{from, to} {
		raw, err := r.run(ctx, 1<<10, "cat-file", "-t", commit)
		if err != nil || strings.TrimSpace(string(raw)) != "commit" {
			return Range{}, ErrStale
		}
	}
	raw, err := r.run(ctx, MaxDiff, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--name-status", "-z", from+".."+to)
	if err != nil {
		return Range{}, err
	}
	paths, total, err := rangePaths(raw)
	if err != nil {
		return Range{}, err
	}
	result := Range{Total: total, Files: []FileDiff{}}
	budget := int64(MaxDiff)
	for i, name := range paths {
		if i >= maxRangeFiles {
			result.Truncated = true
			break
		}
		if budget <= 0 {
			result.Truncated = true
			result.Files = append(result.Files, FileDiff{Path: name})
			continue
		}
		diff, err := r.run(ctx, budget, "diff", "--no-ext-diff", "--no-textconv", "--no-color", from+".."+to, "--", name)
		if err != nil {
			if errors.Is(err, vault.ErrExceeded) {
				result.Truncated = true
				budget = 0
				result.Files = append(result.Files, FileDiff{Path: name})
				continue
			}
			if ctx.Err() != nil {
				return Range{}, ctx.Err()
			}
			return Range{}, err
		}
		text := strings.ToValidUTF8(string(diff), "")
		budget -= int64(len(diff))
		result.Files = append(result.Files, FileDiff{Path: name, Diff: text, Bytes: len(diff)})
	}
	return result, nil
}

// rangePaths parses --name-status -z output, keeping the new side of renames.
func rangePaths(raw []byte) ([]string, int, error) {
	records := strings.Split(string(raw), "\x00")
	var paths []string
	total := 0
	for i := 0; i < len(records); i++ {
		status := records[i]
		if status == "" {
			continue
		}
		total++
		renamed := strings.HasPrefix(status, "R") || strings.HasPrefix(status, "C")
		if i+1 >= len(records) {
			return nil, 0, ErrRepository
		}
		name := records[i+1]
		i++
		if renamed {
			if i+1 >= len(records) {
				return nil, 0, ErrRepository
			}
			name = records[i+1]
			i++
		}
		if safePath(name) && !containsPath(paths, name) {
			paths = append(paths, name)
		}
	}
	return paths, total, nil
}

func containsPath(paths []string, name string) bool {
	for _, existing := range paths {
		if strings.EqualFold(existing, name) {
			return true
		}
	}
	return false
}
