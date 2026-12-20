package exporter

import (
	"image/color"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestSiteLargeBuildPerformance(t *testing.T) {
	if os.Getenv("ATLAS_SITE_PERF") == "" {
		t.Skip("set ATLAS_SITE_PERF=1 to measure a large offline-site build")
	}
	const pages = 1000
	root, profile := t.TempDir(), t.TempDir()
	writeFile(t, root, "Корпус/00.md", "# Главная страница корпуса\n\nОбщий текст и [[Корпус/01|следующая страница]].\n")
	for index := 1; index < pages; index++ {
		next := index + 1
		if next >= pages {
			next = 0
		}
		content := "# Страница " + itoa(index) +
			"\n\n## Раздел страницы\n\nТекст страницы " + itoa(index) + " для локального поиска и перехода к [[Корпус/" +
			pad3(next) + "|следующей странице]].\n"
		if index%100 == 0 {
			content += "\n![[pic.png]]\n"
		}
		writeFile(t, root, "Корпус/"+pad3(index)+".md", content)
	}
	// Markdown link target names use the zero-padded file names.
	writeFile(t, root, "Корпус/00.md", "# Главная страница корпуса\n\nОбщий текст и [[Корпус/001|следующая страница]].\n")
	writeBytes(t, root, "Корпус/pic.png", makePNG(t, 8, 8, color.RGBA{20, 40, 60, 255}))

	service := newTestService(t, root, profile, newFakeRenderer(), nil)
	destID := registerFolderDest(t, service, t.TempDir())
	startedAt := time.Now()
	start, err := service.BeginSiteExport(SiteSelection{IncludeDirs: []string{"Корпус"}}, destID)
	if err != nil {
		t.Fatal(err)
	}
	prepared := awaitTask(t, service, start.ID)
	buildTime := time.Since(startedAt)
	if prepared.State != StateCompleted || prepared.Plan == nil || len(prepared.Plan.Summary.Documents) != pages {
		t.Fatalf("large site prepare: %+v", prepared)
	}
	runtime.GC()
	var afterBuild runtime.MemStats
	runtime.ReadMemStats(&afterBuild)
	writeStarted := time.Now()
	confirm, err := service.Confirm(prepared.Plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	written := awaitTask(t, service, confirm.ID)
	writeTime := time.Since(writeStarted)
	if written.State != StateCompleted || written.Result == nil {
		t.Fatalf("large site write: %+v", written)
	}
	var afterWrite runtime.MemStats
	runtime.ReadMemStats(&afterWrite)
	t.Logf("pages=%d build=%s write=%s files=%d bytes=%d heapAfterBuild=%d MiB heapAfterWrite=%d MiB runtimeSys=%d MiB",
		pages, buildTime.Round(time.Millisecond), writeTime.Round(time.Millisecond), written.Result.Files, written.Result.Bytes,
		afterBuild.HeapAlloc>>20, afterWrite.HeapAlloc>>20, afterWrite.Sys>>20)
}

func pad3(value int) string {
	result := itoa(value)
	for len(result) < 3 {
		result = "0" + result
	}
	return result
}
