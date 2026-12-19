package vault

import "context"

// BrokenLink is one indexed link whose target could not be resolved.
type BrokenLink struct {
	SourcePath string `json:"sourcePath"`
	Revision   string `json:"revision"`
	Line       int    `json:"line"`
	Raw        string `json:"raw"`
	Anchor     string `json:"anchor,omitempty"`
	Label      string `json:"label,omitempty"`
	Relation   string `json:"relation"`
	Wiki       bool   `json:"wiki"`
	State      string `json:"state"`
}

// TaggedFile is a note carrying a normalized tag in the index.
type TaggedFile struct {
	Path     string `json:"path"`
	Revision string `json:"revision"`
}

// AnchorLink is one indexed link carrying an explicit fragment on a target file.
type AnchorLink struct {
	SourcePath string `json:"sourcePath"`
	Revision   string `json:"revision"`
	Raw        string `json:"raw"`
	Anchor     string `json:"anchor"`
	Relation   string `json:"relation"`
	Wiki       bool   `json:"wiki"`
	Line       int    `json:"line"`
}

// RefactorIndex supplies index-backed candidates for bulk refactoring.
type RefactorIndex interface {
	IncomingForRewrite(context.Context, string) ([]IncomingLink, error)
	BrokenLinks(context.Context) ([]BrokenLink, error)
	FilesWithTag(context.Context, string) ([]TaggedFile, error)
	AnchorLinks(context.Context, string) ([]AnchorLink, error)
	TextCandidates(context.Context, string) ([]string, error)
}
