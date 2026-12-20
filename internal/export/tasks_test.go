package exporter

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"atlas/internal/render"
)

func TestPrintHandoffIsIdempotentNeutralAndCancellableBeforeHandoff(t *testing.T) {
	root, profile := t.TempDir(), t.TempDir()
	writeFile(t, root, "Doc.md", "# Doc\n\nТекст.\n")
	var calls atomic.Int32
	var capturedHTML string
	service := newTestService(t, root, profile, newFakeRenderer(), func(opts *Options) {
		opts.ShowPrint = func(ctx context.Context, html []byte) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			calls.Add(1)
			capturedHTML = string(html)
			return "dialog_opened", nil
		}
	})
	start, err := service.BeginNoteExport("Doc.md", NoteRequest{Format: FormatPrint})
	if err != nil {
		t.Fatal(err)
	}
	prepared := awaitTask(t, service, start.ID)
	if prepared.State != StateCompleted || prepared.Plan == nil {
		t.Fatalf("print prepare: %+v", prepared)
	}
	first, err := service.Confirm(prepared.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := awaitTask(t, service, first.ID)
	if done.State != StateCompleted || done.Result == nil || done.Result.Kind != "print" ||
		done.Result.PrintState != "dialog_opened" || !strings.Contains(done.Result.Message, "не подтверждает") {
		t.Fatalf("print handoff: %+v", done)
	}
	if calls.Load() != 1 || !strings.Contains(capturedHTML, "Content-Security-Policy") || strings.Contains(capturedHTML, "<script") {
		t.Fatalf("print html/calls: calls=%d", calls.Load())
	}
	second, err := service.Confirm(prepared.Plan.ID)
	if err != nil || second.ID != first.ID {
		t.Fatalf("repeat print confirm: %+v, %v", second, err)
	}
	if calls.Load() != 1 {
		t.Fatal("repeated print confirmation reopened the dialog")
	}

	// Unavailable print environment reports an explicit failure.
	unavailable := newTestService(t, root, profile, newFakeRenderer(), func(opts *Options) {
		opts.ShowPrint = func(context.Context, []byte) (string, error) { return "", ErrPrintUnavailable }
	})
	startUnavailable, _ := unavailable.BeginNoteExport("Doc.md", NoteRequest{Format: FormatPrint})
	planUnavailable := awaitTask(t, unavailable, startUnavailable.ID)
	confirmUnavailable, err := unavailable.Confirm(planUnavailable.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	failed := awaitTask(t, unavailable, confirmUnavailable.ID)
	if failed.State != StateFailed || !errors.Is(failed.Err, ErrPrintUnavailable) || failed.Result != nil {
		t.Fatalf("unavailable print result: %+v", failed)
	}

	// Cancellation before hand-off never reports success.
	entered, release := make(chan struct{}), make(chan struct{})
	cancelService := newTestService(t, root, profile, newFakeRenderer(), func(opts *Options) {
		opts.ShowPrint = func(ctx context.Context, _ []byte) (string, error) {
			close(entered)
			select {
			case <-release:
				return "dialog_opened", nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
	})
	startCancel, _ := cancelService.BeginNoteExport("Doc.md", NoteRequest{Format: FormatPrint})
	planCancel := awaitTask(t, cancelService, startCancel.ID)
	confirmCancel, err := cancelService.Confirm(planCancel.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("print handoff did not start")
	}
	cancelService.CancelTask(confirmCancel.ID)
	cancelled := awaitTask(t, cancelService, confirmCancel.ID)
	if cancelled.State == StateCompleted || cancelled.Result != nil && cancelled.Result.PrintState == "dialog_opened" {
		t.Fatalf("cancelled print reported handoff: %+v", cancelled)
	}
}

func TestPDFConversionFailureFormatValidationAndIdempotence(t *testing.T) {
	root, profile, outDir := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, root, "Doc.md", "# Doc\n\nТекст.\n")
	var calls atomic.Int32
	service := newTestService(t, root, profile, newFakeRenderer(), func(opts *Options) {
		opts.ToPDF = func(ctx context.Context, html []byte) ([]byte, error) {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			calls.Add(1)
			if !strings.Contains(string(html), "Content-Security-Policy") {
				return nil, ErrPDFUnavailable
			}
			return []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n%%EOF\n"), nil
		}
	})
	target := filepath.Join(outDir, "note.pdf")
	destID := registerFileDest(t, service, target)
	_, prepared, _ := prepareNote(t, service, root, profile, "Doc.md", FormatPDF, destID, false)
	if prepared.State != StateCompleted || prepared.Plan == nil {
		t.Fatalf("pdf prepare: %+v", prepared)
	}
	first, err := service.Confirm(prepared.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	done := awaitTask(t, service, first.ID)
	if done.State != StateCompleted || done.Result == nil || done.Result.Path != target {
		t.Fatalf("pdf write: %+v", done)
	}
	if data, err := os.ReadFile(target); err != nil || !strings.HasPrefix(string(data), "%PDF-") {
		t.Fatalf("pdf output invalid: %v", err)
	}
	second, err := service.Confirm(prepared.Plan.ID)
	if err != nil || second.ID != first.ID {
		t.Fatalf("repeat pdf confirm: %+v, %v", second, err)
	}
	if calls.Load() != 1 {
		t.Fatalf("repeated pdf confirmation regenerated document: %d", calls.Load())
	}

	invalidService := newTestService(t, root, profile, newFakeRenderer(), func(opts *Options) {
		opts.ToPDF = func(context.Context, []byte) ([]byte, error) { return []byte("not a pdf"), nil }
	})
	invalidDest := registerFileDest(t, invalidService, filepath.Join(t.TempDir(), "bad.pdf"))
	_, invalidPlan, _ := prepareNote(t, invalidService, root, profile, "Doc.md", FormatPDF, invalidDest, false)
	confirmInvalid, err := invalidService.Confirm(invalidPlan.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	invalidDone := awaitTask(t, invalidService, confirmInvalid.ID)
	if invalidDone.State != StateFailed || !errors.Is(invalidDone.Err, render.ErrFormat) {
		t.Fatalf("invalid PDF bytes accepted: %+v", invalidDone)
	}

	unavailableService := newTestService(t, root, profile, newFakeRenderer(), func(opts *Options) {
		opts.ToPDF = func(context.Context, []byte) ([]byte, error) { return nil, ErrPDFUnavailable }
	})
	unavailableDest := registerFileDest(t, unavailableService, filepath.Join(t.TempDir(), "unavailable.pdf"))
	_, unavailablePlan, _ := prepareNote(t, unavailableService, root, profile, "Doc.md", FormatPDF, unavailableDest, false)
	confirmUnavailable, err := unavailableService.Confirm(unavailablePlan.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	unavailableDone := awaitTask(t, unavailableService, confirmUnavailable.ID)
	if unavailableDone.State != StateFailed || !errors.Is(unavailableDone.Err, ErrPDFUnavailable) {
		t.Fatalf("unavailable PDF environment not reported: %+v", unavailableDone)
	}
}

func TestCancelDuringRendererStopsPreparation(t *testing.T) {
	root, profile := t.TempDir(), t.TempDir()
	writeFile(t, root, "Doc.md", "# Doc\n\n```mermaid\nflowchart LR\nSLOW-->WAIT\n```\n")
	renderer := newFakeRenderer()
	started := make(chan struct{})
	renderer.hook = func(ctx context.Context, engine, source string) error {
		close(started)
		<-ctx.Done()
		return ctx.Err()
	}
	service := newTestService(t, root, profile, renderer, nil)
	start, err := service.BeginNoteExport("Doc.md", NoteRequest{Format: FormatPrint})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("render did not start")
	}
	service.CancelTask(start.ID)
	finished := awaitTask(t, service, start.ID)
	if finished.State != StateCancelled || finished.Plan != nil {
		t.Fatalf("cancelled preparation produced state/plan: %+v", finished)
	}
}
