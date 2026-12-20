package exporter

import (
	"context"
	"errors"
	"time"
)

var (
	ErrPlanUnavailable    = errors.New("export plan unavailable or expired")
	ErrPlanStale          = errors.New("export plan is stale")
	ErrIssuesPending      = errors.New("export plan has unresolved issues")
	ErrScanIncomplete     = errors.New("vault scan incomplete")
	ErrEmptySelection     = errors.New("site selection is empty")
	ErrDestinationChanged = errors.New("export destination changed")
	ErrUncertainPublish   = errors.New("export publish outcome uncertain")
	ErrLimit              = errors.New("export limit exceeded")
	ErrCancelled          = errors.New("export cancelled")
	ErrExternal           = errors.New("external target is not exported")
	ErrPrivateTarget      = errors.New("selected note is inside a private folder")
	ErrPrintUnavailable   = errors.New("print dialog unavailable")
	ErrPDFUnavailable     = errors.New("PDF generation unavailable")
	ErrBusy               = errors.New("export plan is busy")
	ErrSiteIntegrity      = errors.New("site internal address validation failed")
)

const (
	FormatHTML  = "html"
	FormatPDF   = "pdf"
	FormatPrint = "print"
	FormatSite  = "site"

	TaskPrepareNote = "prepare_note"
	TaskPrepareSite = "prepare_site"
	TaskRetry       = "retry"
	TaskWrite       = "write"
	TaskPrint       = "print"

	StateRunning   = "running"
	StateCompleted = "completed"
	StateFailed    = "failed"
	StateCancelled = "cancelled"
	StateUncertain = "uncertain"

	PlanReady       = "ready"
	PlanNeedsReview = "needs_review"

	ExclusionPrivate     = "private"
	ExclusionNotSelected = "not_selected"
	ExclusionExternal    = "external"
	ExclusionMissing     = "missing"
	ExclusionAmbiguous   = "ambiguous"
	ExclusionBrokenLink  = "missing_anchor"
	ExclusionBlocked     = "blocked"
	ExclusionUnsupported = "unsupported"
	ExclusionUnsafe      = "unsafe"
	IssueRenderFailed    = "render_failed"
	IssueMissingImage    = "missing_image"
	IssueUnsafeImage     = "unsafe_image"
	IssueLimit           = "limit"
)

type Exclusion struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Target  string `json:"target,omitempty"`
}

type Issue struct {
	ID        string `json:"id"`
	Code      string `json:"code"`
	Message   string `json:"message"`
	Path      string `json:"path"`
	Line      int    `json:"line"`
	Target    string `json:"target,omitempty"`
	Retryable bool   `json:"retryable"`
	Status    string `json:"status"` // pending | skipped
}

type DocumentSummary struct {
	Path     string `json:"path"`
	Title    string `json:"title"`
	Revision string `json:"revision"`
	Unsaved  bool   `json:"unsaved,omitempty"`
}

type AssetSummary struct {
	Key      string   `json:"key"`
	Kind     string   `json:"kind"` // image, svg, mermaid, plantuml
	Path     string   `json:"path,omitempty"`
	Width    int      `json:"width,omitempty"`
	Height   int      `json:"height,omitempty"`
	Caption  string   `json:"caption,omitempty"`
	UsedBy   []string `json:"usedBy,omitempty"`
	Skipped  bool     `json:"skipped,omitempty"`
	Source   string   `json:"source,omitempty"`
	Excluded bool     `json:"excluded,omitempty"`
}

type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
	Line    int    `json:"line,omitempty"`
	Target  string `json:"target,omitempty"`
}

type Summary struct {
	Documents  []DocumentSummary `json:"documents"`
	Assets     []AssetSummary    `json:"assets"`
	Exclusions []Exclusion       `json:"exclusions"`
	Warnings   []Warning         `json:"warnings"`
	Unsaved    bool              `json:"unsaved,omitempty"`
}

type DestinationView struct {
	Kind      string `json:"kind"` // file, folder, print
	Path      string `json:"path,omitempty"`
	Name      string `json:"name,omitempty"`
	Directory string `json:"directory,omitempty"`
}

type Plan struct {
	ID          string           `json:"id"`
	Kind        string           `json:"kind"` // note, site
	Format      string           `json:"format"`
	State       string           `json:"state"`
	CanConfirm  bool             `json:"canConfirm"`
	CreatedAt   time.Time        `json:"createdAt"`
	ExpiresAt   time.Time        `json:"expiresAt"`
	Destination *DestinationView `json:"destination,omitempty"`
	Summary     Summary          `json:"summary"`
	Issues      []Issue          `json:"issues"`
	Expired     bool             `json:"expired,omitempty"`
}

type WriteResult struct {
	Status     string `json:"status"` // completed | cancelled | uncertain
	Kind       string `json:"kind"`   // file, folder, print
	Path       string `json:"path,omitempty"`
	Files      int    `json:"files,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
	PrintState string `json:"printState,omitempty"`
	Message    string `json:"message,omitempty"`
}

type TaskSnapshot struct {
	ID      string
	Kind    string
	State   string
	Phase   string
	Done    int
	Total   int
	Message string
	Plan    *Plan
	Result  *WriteResult
	Err     error
}

type NoteRequest struct {
	FileID      string
	Format      string
	Destination string // opaque destination ID from app dialogs; required for html/pdf
	Dirty       bool
	Unsaved     bool
}

type SiteSelection struct {
	Root         bool
	IncludeDirs  []string
	ExcludeDirs  []string
	IncludeNotes []string
	ExcludeNotes []string
}

type SiteRequest struct {
	Selection   SiteSelection
	Destination string
}

type SelectionNode struct {
	ID      string `json:"id"`
	Path    string `json:"path"`
	Name    string `json:"name"`
	Kind    string `json:"kind"` // directory, note
	Private bool   `json:"private"`
}

// Renderer isolates the export pipeline from the concrete local engines.
type Renderer interface {
	Identity(ctx context.Context) (string, error)
	Render(ctx context.Context, engine, source string) ([]byte, int, int, error)
}

type Options struct {
	Root         string
	RootIdentity string
	ProfileDir   string
	Renderer     Renderer
	Now          func() time.Time
	PlanTTL      time.Duration
	// ScanHook is a test seam: returning a non-nil error for a relative path
	// marks that branch as inaccessible.
	ScanHook func(relative string) error
	// PublishHook is a test seam called before each filesystem publish step.
	PublishHook func(phase, target string) error
	// Limits are zero for production defaults.
	MaxPages       int
	MaxOutputBytes int64
	MaxAssetBytes  int64
	MaxSiteText    int
	// ToPDF and ShowPrint are injected by the Wails layer. They receive the
	// isolated print HTML and must never touch the vault.
	ToPDF     func(ctx context.Context, html []byte) ([]byte, error)
	ShowPrint func(ctx context.Context, html []byte) (string, error)
}
