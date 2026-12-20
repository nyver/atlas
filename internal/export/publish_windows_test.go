package exporter

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"

	"atlas/internal/platform"
	"golang.org/x/sys/windows"
)

func TestPublishFileCollisionDestinationChangeAndOnlyOwnTempCleanup(t *testing.T) {
	root, profile, outDir := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, root, "Doc.md", "# Doc\n\nТекст.\n")
	renderer := newFakeRenderer()
	service := newTestService(t, root, profile, renderer, nil)

	// Existing target is never overwritten by publishFile.
	target := filepath.Join(outDir, "already.html")
	writeFile(t, outDir, "already.html", "foreign-sentinel")
	parent, err := platform.OpenDirectory(outDir)
	if err != nil {
		t.Fatal(err)
	}
	parentInfo := parent.Info
	parent.Close()
	record := destinationRecord{destination: destination{ID: "dest", Kind: "file", ParentPath: outDir,
		ParentIdentity: parentInfo.ID, TargetName: "already.html"}, FilePath: target}
	if _, err := publishFile(t.Context(), root, profile, record, []byte("new"), 1024, nil); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("existing target accepted: %v", err)
	}
	if string(outputBytes(t, target)) != "foreign-sentinel" {
		t.Fatal("foreign target was overwritten")
	}
	// A foreign temp-looking file survives a successful publish.
	writeFile(t, outDir, ".atlas-export-foreign.tmp", "foreign-temp")
	freshRecord := record
	freshRecord.TargetName = "ok.html"
	freshRecord.FilePath = filepath.Join(outDir, "ok.html")
	if _, err := publishFile(t.Context(), root, profile, freshRecord, []byte("prepared"), 1024, nil); err != nil {
		t.Fatalf("publish file: %v", err)
	}
	if string(outputBytes(t, filepath.Join(outDir, ".atlas-export-foreign.tmp"))) != "foreign-temp" {
		t.Fatal("foreign temp file was removed or changed")
	}
	if string(outputBytes(t, freshRecord.FilePath)) != "prepared" {
		t.Fatal("published file content differs")
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".atlas-export-") && entry.Name() != ".atlas-export-foreign.tmp" {
			t.Fatalf("own temp file was not cleaned: %s", entry.Name())
		}
	}

	// Service confirmation catches a target name occupied after preview.
	occupied := filepath.Join(outDir, "occupied.html")
	writeFile(t, outDir, "occupied.html", "keep-me")
	destID := registerFileDest(t, service, occupied)
	_, plan, _ := prepareNote(t, service, root, profile, "Doc.md", FormatHTML, destID, false)
	if plan.Plan == nil {
		t.Fatalf("prepare occupied: %+v", plan)
	}
	confirm, err := service.Confirm(plan.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	failed := awaitTask(t, service, confirm.ID)
	if failed.State != StateFailed || !errors.Is(failed.Err, fs.ErrExist) {
		t.Fatalf("occupied target not rejected: %+v", failed)
	}
	if string(outputBytes(t, occupied)) != "keep-me" {
		t.Fatal("occupied target was modified")
	}

	// Parent directory replacement (different identity) is rejected.
	parentDir := filepath.Join(t.TempDir(), "dest")
	if err := os.Mkdir(parentDir, 0700); err != nil {
		t.Fatal(err)
	}
	replacedTarget := filepath.Join(parentDir, "note.html")
	replacedID := registerFileDest(t, service, replacedTarget)
	_, replacedPlan, _ := prepareNote(t, service, root, profile, "Doc.md", FormatHTML, replacedID, false)
	if replacedPlan.Plan == nil {
		t.Fatalf("prepare replace: %+v", replacedPlan)
	}
	moved := parentDir + "-old"
	if err := os.Rename(parentDir, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(parentDir, 0700); err != nil {
		t.Fatal(err)
	}
	replaceConfirm, err := service.Confirm(replacedPlan.Plan.ID)
	if err == nil {
		replacedDone := awaitTask(t, service, replaceConfirm.ID)
		if replacedDone.State != StateFailed || !errors.Is(replacedDone.Err, ErrDestinationChanged) {
			t.Fatalf("replaced parent accepted: %+v", replacedDone)
		}
	} else if !errors.Is(err, ErrDestinationChanged) {
		t.Fatalf("unexpected error for replaced parent: %v", err)
	}
	if _, err := os.Stat(replacedTarget); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("output was written into the replaced parent")
	}
}

func TestPublishRejectsBoundaryJunctionAndServicePaths(t *testing.T) {
	root, profile := t.TempDir(), t.TempDir()
	writeFile(t, root, "Doc.md", "# Doc\n")
	service := newTestService(t, root, profile, newFakeRenderer(), nil)
	for _, target := range []string{
		filepath.Join(root, "inside.html"),
		filepath.Join(profile, "profile.html"),
	} {
		if _, _, err := service.RegisterFileDestination(target); !errors.Is(err, platform.ErrBoundary) {
			t.Fatalf("service path accepted %q: %v", target, err)
		}
	}
	if _, _, err := service.RegisterFolderDestination(root); !errors.Is(err, platform.ErrBoundary) {
		t.Fatalf("vault folder accepted as destination: %v", err)
	}
	// Junction as destination parent must be rejected.
	outside, base := t.TempDir(), t.TempDir()
	writeFile(t, outside, "target.html", "outside")
	junctionDir := filepath.Join(base, "junction-parent")
	makeJunction(t, junctionDir, outside)
	if _, _, err := service.RegisterFileDestination(filepath.Join(junctionDir, "note.html")); !errors.Is(err, platform.ErrBoundary) && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("junction parent accepted: %v", err)
	}
	// Target name with Windows device name or invalid characters.
	for _, name := range []string{"CON.html", "bad:name.html", "trailing."} {
		if _, _, err := service.RegisterFileDestination(filepath.Join(base, name)); err == nil {
			t.Fatalf("invalid destination name accepted: %q", name)
		}
	}
}

func makeJunction(t *testing.T, name, target string) {
	t.Helper()
	if err := os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(name) })
	ptr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	handle, err := windows.CreateFile(ptr, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(handle)
	substitute := utf16.Encode([]rune(`\??\` + target))
	printed := utf16.Encode([]rune(target))
	data := make([]byte, 16+2*(len(substitute)+len(printed)+2))
	binary.LittleEndian.PutUint32(data, windows.IO_REPARSE_TAG_MOUNT_POINT)
	binary.LittleEndian.PutUint16(data[4:], uint16(len(data)-8))
	binary.LittleEndian.PutUint16(data[10:], uint16(2*len(substitute)))
	binary.LittleEndian.PutUint16(data[12:], uint16(2*(len(substitute)+1)))
	binary.LittleEndian.PutUint16(data[14:], uint16(2*len(printed)))
	for i, unit := range append(append(substitute, 0), printed...) {
		binary.LittleEndian.PutUint16(data[16+i*2:], unit)
	}
	var returned uint32
	if err := windows.DeviceIoControl(handle, windows.FSCTL_SET_REPARSE_POINT, &data[0], uint32(len(data)), nil, 0, &returned, nil); err != nil {
		t.Fatal(err)
	}
}

func TestPublishCancelAndReconcileAfterLostResponse(t *testing.T) {
	root, profile, outDir := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, root, "Doc.md", "# Doc\n\nТекст.\n")
	writeFile(t, root, "A/one.md", "# Один\n")

	// Cancel while publishing a file: no partial output, own temp cleaned.
	var hookReached, release chan struct{}
	var hookOnce sync.Once
	service := newTestService(t, root, profile, newFakeRenderer(), func(opts *Options) {
		opts.PublishHook = func(phase, target string) error {
			if phase == "before-publish" {
				hookOnce.Do(func() { close(hookReached) })
				<-release
			}
			return nil
		}
	})
	hookReached, release = make(chan struct{}), make(chan struct{})
	target := filepath.Join(outDir, "cancelled.html")
	destID := registerFileDest(t, service, target)
	_, plan, _ := prepareNote(t, service, root, profile, "Doc.md", FormatHTML, destID, false)
	if plan.Plan == nil {
		t.Fatalf("prepare cancel: %+v", plan)
	}
	confirm, err := service.Confirm(plan.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	<-hookReached
	service.CancelTask(confirm.ID)
	close(release)
	cancelled := awaitTask(t, service, confirm.ID)
	if cancelled.State != StateCancelled || cancelled.Result == nil || cancelled.Result.Status != StateCancelled {
		t.Fatalf("cancelled write: %+v", cancelled)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("cancelled write produced output")
	}
	entries, _ := os.ReadDir(outDir)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".atlas-export-") {
			t.Fatalf("cancelled write left temp data: %s", entry.Name())
		}
	}

	// Lost completion signal: actual target matches plan, so result reconciles
	// to completed without a duplicate file or temp entry.
	reconciledDir := t.TempDir()
	reconciledService := newTestService(t, root, profile, newFakeRenderer(), func(opts *Options) {
		opts.PublishHook = func(phase, target string) error {
			if phase == "after-publish" {
				return errors.New("lost completion event")
			}
			return nil
		}
	})
	reconciledTarget := filepath.Join(reconciledDir, "reconciled.html")
	reconciledID := registerFileDest(t, reconciledService, reconciledTarget)
	_, reconciledPlan, _ := prepareNote(t, reconciledService, root, profile, "Doc.md", FormatHTML, reconciledID, false)
	confirmReconciled, err := reconciledService.Confirm(reconciledPlan.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	reconciledDone := awaitTask(t, reconciledService, confirmReconciled.ID)
	if reconciledDone.State != StateCompleted || reconciledDone.Result == nil || !strings.Contains(reconciledDone.Result.Message, "сверен") {
		t.Fatalf("reconciled result: %+v", reconciledDone)
	}
	entries, _ = os.ReadDir(reconciledDir)
	if len(entries) != 1 || entries[0].Name() != "reconciled.html" {
		t.Fatalf("reconciliation left extra files: %v", entries)
	}

	// Uncertain outcome: foreign target replaced after publish; it is never
	// deleted or overwritten by recovery.
	uncertainDir := t.TempDir()
	uncertainService := newTestService(t, root, profile, newFakeRenderer(), func(opts *Options) {
		opts.PublishHook = func(phase, target string) error {
			if phase == "after-publish" && strings.HasSuffix(target, "uncertain.html") {
				path := strings.TrimPrefix(target, "file:")
				if err := os.WriteFile(path, []byte("foreign-after-publish"), 0600); err != nil {
					return err
				}
				return errors.New("lost completion event with changed target")
			}
			return nil
		}
	})
	uncertainTarget := filepath.Join(uncertainDir, "uncertain.html")
	uncertainID := registerFileDest(t, uncertainService, uncertainTarget)
	_, uncertainPlan, _ := prepareNote(t, uncertainService, root, profile, "Doc.md", FormatHTML, uncertainID, false)
	confirmUncertain, err := uncertainService.Confirm(uncertainPlan.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	uncertainDone := awaitTask(t, uncertainService, confirmUncertain.ID)
	if uncertainDone.State != StateUncertain || uncertainDone.Result == nil || uncertainDone.Result.Status != StateUncertain ||
		!errors.Is(uncertainDone.Err, ErrUncertainPublish) {
		t.Fatalf("uncertain result: %+v", uncertainDone)
	}
	if string(outputBytes(t, uncertainTarget)) != "foreign-after-publish" {
		t.Fatal("foreign data was replaced during reconciliation")
	}

	// Cancel a folder (site) publish before publication: no partial directory.
	siteRoot, siteProfile, siteOut := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, siteRoot, "A/one.md", "# Один\n")
	var siteReached, siteRelease chan struct{}
	var siteOnce sync.Once
	siteService := newTestService(t, siteRoot, siteProfile, newFakeRenderer(), func(opts *Options) {
		opts.PublishHook = func(phase, target string) error {
			if phase == "before-publish" {
				siteOnce.Do(func() { close(siteReached) })
				<-siteRelease
			}
			return nil
		}
	})
	siteReached, siteRelease = make(chan struct{}), make(chan struct{})
	siteDest := registerFolderDest(t, siteService, siteOut)
	siteStart, err := siteService.BeginSiteExport(SiteSelection{IncludeDirs: []string{"A"}}, siteDest)
	if err != nil {
		t.Fatal(err)
	}
	sitePlan := awaitTask(t, siteService, siteStart.ID)
	if sitePlan.Plan == nil {
		t.Fatalf("site prepare: %+v", sitePlan)
	}
	siteConfirm, err := siteService.Confirm(sitePlan.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	<-siteReached
	siteService.CancelTask(siteConfirm.ID)
	close(siteRelease)
	siteCancelled := awaitTask(t, siteService, siteConfirm.ID)
	if siteCancelled.State != StateCancelled {
		t.Fatalf("cancelled site write: %+v", siteCancelled)
	}
	siteEntries, _ := os.ReadDir(siteOut)
	if len(siteEntries) != 0 {
		t.Fatalf("cancelled site publish left entries: %v", siteEntries)
	}

	// Occupied site destination is rejected without touching existing data.
	occupiedParent := t.TempDir()
	writeFile(t, occupiedParent, "A/keep.txt", "existing-site-data")
	siteDest2 := registerFolderDest(t, service, occupiedParent)
	siteStart2, err := service.BeginSiteExport(SiteSelection{IncludeDirs: []string{"A"}}, siteDest2)
	if err != nil {
		t.Fatal(err)
	}
	sitePlan2 := awaitTask(t, service, siteStart2.ID)
	if sitePlan2.Plan == nil {
		t.Fatalf("site prepare occupied: %+v", sitePlan2)
	}
	siteConfirm2, err := service.Confirm(sitePlan2.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	siteOccupied := awaitTask(t, service, siteConfirm2.ID)
	if siteOccupied.State != StateFailed || !errors.Is(siteOccupied.Err, fs.ErrExist) {
		t.Fatalf("occupied site folder accepted: %+v", siteOccupied)
	}
	if string(outputBytes(t, filepath.Join(occupiedParent, "A", "keep.txt"))) != "existing-site-data" {
		t.Fatal("occupied site folder was modified")
	}
}

func TestConcurrentConfirmCancelAndStatusAreRaceSafe(t *testing.T) {
	root, profile, outDir := t.TempDir(), t.TempDir(), t.TempDir()
	writeFile(t, root, "Doc.md", "# Doc\n\nТекст.\n")
	renderer := newFakeRenderer()
	// Slight delay in rendering isn't used for text notes; publish is fast, so
	// race the status/cancel calls around confirmation.
	service := newTestService(t, root, profile, renderer, nil)
	destID := registerFileDest(t, service, filepath.Join(outDir, "race.html"))
	_, plan, _ := prepareNote(t, service, root, profile, "Doc.md", FormatHTML, destID, false)
	if plan.Plan == nil {
		t.Fatalf("prepare: %+v", plan)
	}
	const callers = 8
	ids := make(chan string, callers)
	errs := make(chan error, callers)
	var group sync.WaitGroup
	for i := 0; i < callers; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			task, err := service.Confirm(plan.Plan.ID)
			if err != nil {
				errs <- err
				return
			}
			ids <- task.ID
			_, _ = service.Task(task.ID)
			service.CancelTask(task.ID)
		}()
	}
	group.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent confirm error: %v", err)
	}
	seen := map[string]bool{}
	for id := range ids {
		seen[id] = true
	}
	if len(seen) != 1 {
		t.Fatalf("concurrent confirmation created multiple tasks: %v", seen)
	}
	var final TaskSnapshot
	for id := range seen {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			snapshot, _ := service.Task(id)
			if snapshot.State != StateRunning {
				final = snapshot
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	if final.State != StateCompleted && final.State != StateCancelled {
		t.Fatalf("unexpected final state after concurrent confirm/cancel: %+v", final)
	}
}
