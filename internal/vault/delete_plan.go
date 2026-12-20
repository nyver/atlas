package vault

import (
	"context"
	"errors"
	"io/fs"
	"sort"
	"strconv"
	"strings"
	"time"

	"atlas/internal/platform"
	"github.com/google/uuid"
)

var (
	ErrDeletePlan = errors.New("delete plan unavailable")
	ErrDeleteRisk = errors.New("delete confirmation required")
)

const deletePlanTTL = 10 * time.Minute

type deleteObject struct {
	Path      string `json:"path"`
	ID        string `json:"id"`
	Directory bool   `json:"directory"`
	ReadOnly  bool   `json:"readOnly"`
	Links     uint32 `json:"links"`
	Size      int64  `json:"size"`
	Modified  int64  `json:"modified"`
}

type deletePlan struct {
	id                     string
	nodeID                 string
	path                   string
	kind                   string
	identity               string
	permanent              bool
	composition            []deleteObject
	compositionFingerprint string
	linksFingerprint       string
	bufferFingerprint      string
	linkCount              int
	partial                bool
	createdAt              time.Time
}

type DeletePreviewInput struct {
	NodeID    string           `json:"nodeId"`
	Permanent bool             `json:"permanent,omitempty"`
	Buffers   []OpenNoteBuffer `json:"buffers,omitempty"`
}

type DeleteConfirmedInput struct {
	DeleteInput
	PlanID     string           `json:"planId"`
	AcceptRisk bool             `json:"acceptRisk,omitempty"`
	Buffers    []OpenNoteBuffer `json:"buffers,omitempty"`
}

func objectFromInfo(relative string, info platform.Info) deleteObject {
	return deleteObject{Path: relative, ID: info.ID, Directory: info.Directory, ReadOnly: info.ReadOnly,
		Links: info.Links, Size: info.Size, Modified: info.Modified}
}

func sortDeleteObjects(objects []deleteObject) []deleteObject {
	sort.Slice(objects, func(i, j int) bool {
		return strings.ToLower(objects[i].Path) < strings.ToLower(objects[j].Path)
	})
	return objects
}

func (w *Workspace) deleteComposition(node Node, info platform.Info, dir *platform.Directory) ([]deleteObject, error) {
	if !info.Directory {
		return []deleteObject{objectFromInfo(node.Path, info)}, nil
	}
	stats := walkStats{counts: map[string]int{}}
	if err := w.walkNode(dir, node, &stats); err != nil {
		return nil, err
	}
	objects := make([]deleteObject, 0, len(stats.objects)+1)
	objects = append(objects, objectFromInfo(node.Path, info))
	objects = append(objects, stats.objects...)
	return sortDeleteObjects(objects), nil
}

type bufferFingerprintRecord struct {
	Path         string `json:"path"`
	TabID        string `json:"tabId,omitempty"`
	BaseRevision string `json:"baseRevision,omitempty"`
	EditSeq      int    `json:"editSeq,omitempty"`
	TextRevision string `json:"textRevision"`
}

func (w *Workspace) bufferFingerprint(buffers []OpenNoteBuffer) (string, error) {
	valid, err := validateOpenBuffers(w, buffers)
	if err != nil {
		return "", err
	}
	records := make([]bufferFingerprintRecord, 0, len(valid))
	for _, item := range valid {
		records = append(records, bufferFingerprintRecord{Path: item.path, TabID: item.buffer.TabID,
			BaseRevision: item.buffer.BaseRevision, EditSeq: item.buffer.EditSeq,
			TextRevision: revision([]byte(item.buffer.Text))})
	}
	sort.Slice(records, func(i, j int) bool { return strings.ToLower(records[i].Path) < strings.ToLower(records[j].Path) })
	return fingerprint(records), nil
}

func sortDeleteLinks(links []AttachmentUsage) []AttachmentUsage {
	sorted := append([]AttachmentUsage(nil), links...)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		if !strings.EqualFold(a.Target, b.Target) {
			return strings.ToLower(a.Target) < strings.ToLower(b.Target)
		}
		if !strings.EqualFold(a.SourcePath, b.SourcePath) {
			return strings.ToLower(a.SourcePath) < strings.ToLower(b.SourcePath)
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Raw != b.Raw {
			return a.Raw < b.Raw
		}
		if a.Unsaved != b.Unsaved {
			return a.Unsaved && !b.Unsaved
		}
		if a.SourceRevision != b.SourceRevision {
			return a.SourceRevision < b.SourceRevision
		}
		if a.TabID != b.TabID {
			return a.TabID < b.TabID
		}
		if a.EditSeq != b.EditSeq {
			return a.EditSeq < b.EditSeq
		}
		return a.State < b.State
	})
	return sorted
}

func deleteLinkCount(links []AttachmentUsage) int {
	seen := map[string]bool{}
	for _, link := range links {
		key := strings.Join([]string{strings.ToLower(link.SourcePath), strconv.Itoa(link.Line), link.Raw,
			strconv.FormatBool(link.Wiki), link.Relation, strconv.FormatBool(link.Unsaved), link.SourceRevision,
			link.TabID, strconv.Itoa(link.EditSeq)}, "\x01")
		seen[key] = true
	}
	return len(seen)
}

func (w *Workspace) cleanupDeletePlans() {
	cutoff := time.Now().Add(-deletePlanTTL)
	for id, plan := range w.deletePlans {
		if plan.createdAt.Before(cutoff) {
			delete(w.deletePlans, id)
		}
	}
	if len(w.deletePlans) >= 200 {
		ids := make([]string, 0, len(w.deletePlans))
		for id := range w.deletePlans {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return w.deletePlans[ids[i]].createdAt.Before(w.deletePlans[ids[j]].createdAt) })
		for _, id := range ids[:len(ids)-199] {
			delete(w.deletePlans, id)
		}
	}
}

// DeletePreviewWith builds a confirmation plan for an exact target and delete
// method. The plan is bound to the session's object identities, folder
// composition, buffer versions and the complete set of references.
func (w *Workspace) DeletePreviewWith(ctx context.Context, input DeletePreviewInput) (DeletePreview, error) {
	if err := ctx.Err(); err != nil {
		return DeletePreview{}, err
	}
	node, dir, info, err := w.operationRoot(input.NodeID)
	if err != nil {
		return DeletePreview{}, err
	}
	defer dir.Close()
	preview := DeletePreview{NodeID: node.ID, Path: node.Path, Kind: node.Kind, Permanent: input.Permanent,
		Counts: map[string]int{}, Busy: []BusyFile{}, Links: []AttachmentUsage{}}
	if !info.Directory {
		if draftID, blocked := w.busyReason(node.Path); draftID != "" || blocked {
			return DeletePreview{}, ErrBusy
		}
		preview.Total = 1
		preview.Counts[node.Kind] = 1
	} else {
		stats := walkStats{counts: map[string]int{}}
		if err := w.walkNode(dir, node, &stats); err != nil {
			return DeletePreview{}, err
		}
		preview.Total = stats.total + 1
		preview.Counts = stats.counts
		preview.Counts["directory"]++
		preview.Busy = stats.busy
	}
	composition, err := w.deleteComposition(node, info, dir)
	if err != nil {
		return DeletePreview{}, err
	}
	preview.Paths = make([]string, 0, len(composition))
	for _, object := range composition {
		preview.Paths = append(preview.Paths, object.Path)
	}
	bufferFP, err := w.bufferFingerprint(input.Buffers)
	if err != nil {
		return DeletePreview{}, err
	}
	analysis, err := w.AnalyzeAttachments(ctx, AttachmentAnalysisInput{
		Buffers: input.Buffers, ReferenceRoots: []string{node.Path},
	}, nil)
	if err != nil {
		return DeletePreview{}, err
	}
	links := sortDeleteLinks(analysis.References)
	preview.Links = links
	preview.LinkCount = deleteLinkCount(links)
	preview.Partial = analysis.Partial || len(analysis.Skipped) != 0
	preview.Skipped = analysis.Skipped
	planID := uuid.NewString()
	preview.PlanID = planID
	w.cleanupDeletePlans()
	if w.deletePlans == nil {
		w.deletePlans = make(map[string]deletePlan)
	}
	w.deletePlans[planID] = deletePlan{
		id: planID, nodeID: node.ID, path: node.Path, kind: node.Kind, identity: node.identity,
		permanent: input.Permanent, composition: composition, compositionFingerprint: fingerprint(composition),
		linksFingerprint: fingerprint(links), bufferFingerprint: bufferFP, linkCount: preview.LinkCount,
		partial: preview.Partial, createdAt: time.Now(),
	}
	return preview, nil
}

func (w *Workspace) verifyDeletePlan(ctx context.Context, input DeleteConfirmedInput) (Node, error) {
	w.cleanupDeletePlans()
	plan, ok := w.deletePlans[input.PlanID]
	if !ok || time.Since(plan.createdAt) > deletePlanTTL {
		delete(w.deletePlans, input.PlanID)
		return Node{}, ErrDeletePlan
	}
	if plan.nodeID != input.NodeID || plan.permanent != input.Permanent {
		return Node{}, ErrDeletePlan
	}
	node, dir, info, err := w.operationRoot(input.NodeID)
	if err != nil {
		if errors.Is(err, ErrStaleNode) || errors.Is(err, platform.ErrBoundary) || errors.Is(err, fs.ErrNotExist) {
			return Node{}, ErrDeletePlan
		}
		return Node{}, err
	}
	defer dir.Close()
	if node.Path != plan.path || node.Kind != plan.kind || node.identity != plan.identity {
		return Node{}, ErrDeletePlan
	}
	composition, err := w.deleteComposition(node, info, dir)
	if err != nil {
		if errors.Is(err, ErrTargetLimit) || errors.Is(err, ErrReadOnly) {
			return Node{}, err
		}
		return Node{}, ErrDeletePlan
	}
	if fingerprint(composition) != plan.compositionFingerprint {
		return Node{}, ErrDeletePlan
	}
	bufferFP, err := w.bufferFingerprint(input.Buffers)
	if err != nil {
		return Node{}, err
	}
	if bufferFP != plan.bufferFingerprint {
		return Node{}, ErrDeletePlan
	}
	analysis, err := w.AnalyzeAttachments(ctx, AttachmentAnalysisInput{
		Buffers: input.Buffers, ReferenceRoots: []string{node.Path},
	}, nil)
	if err != nil {
		return Node{}, err
	}
	links := sortDeleteLinks(analysis.References)
	partial := analysis.Partial || len(analysis.Skipped) != 0
	if partial != plan.partial || fingerprint(links) != plan.linksFingerprint ||
		deleteLinkCount(links) != plan.linkCount {
		return Node{}, ErrDeletePlan
	}
	if (plan.linkCount > 0 || plan.partial) && !input.AcceptRisk {
		return Node{}, ErrDeleteRisk
	}
	return node, nil
}

// DeleteConfirmed validates a fresh preview plan again, enforces explicit
// consent for references or incomplete checks, consumes the plan once and only
// then performs the existing verified deletion.
func (w *Workspace) DeleteConfirmed(ctx context.Context, input DeleteConfirmedInput) (DeleteReport, error) {
	var report DeleteReport
	if !validID(input.OperationID) {
		return DeleteReport{}, ErrOperation
	}
	_, err := w.runOperation(input.OperationID,
		fingerprint("delete_confirmed", input.NodeID, input.Permanent, input.PlanID), func() (Receipt, error) {
			if _, err := w.verifyDeletePlan(ctx, input); err != nil {
				return Receipt{}, err
			}
			delete(w.deletePlans, input.PlanID)
			r, err := w.deleteInternal(ctx, input.NodeID, input.Permanent, true)
			report = r
			return Receipt{FileID: input.NodeID}, err
		})
	if err != nil && len(report.Removed) == 0 && len(report.Remaining) == 0 {
		if node, nodeErr := w.node(input.NodeID); nodeErr == nil {
			report.Remaining, _ = w.remainder(node)
		}
	}
	return report, err
}
