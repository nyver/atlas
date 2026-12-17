package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"atlas/internal/platform"
	"github.com/google/uuid"
)

type diagnosticModule uint8
type diagnosticOutcome uint8

const (
	indexModule diagnosticModule = iota
	renderModule
	assistantModule
)

const (
	diagnosticOK diagnosticOutcome = iota
	diagnosticFailed
	diagnosticCancelled
	diagnosticCorrupt
	diagnosticBusy
)

type diagnosticLog struct {
	profile string
	mu      sync.Mutex
	limit   int64
}

func (l *diagnosticLog) write(module diagnosticModule, outcome diagnosticOutcome, duration time.Duration, queue, processed int) error {
	modules := [...]string{"index", "render", "assistant"}
	outcomes := [...]string{"OK", "FAILED", "CANCELLED", "INDEX_CORRUPT", "BUSY"}
	if int(module) >= len(modules) || int(outcome) >= len(outcomes) {
		return nil
	}
	level := "info"
	if outcome != diagnosticOK && outcome != diagnosticCancelled {
		level = "warning"
	}
	entry := struct {
		Time      time.Time `json:"time"`
		Level     string    `json:"level"`
		Module    string    `json:"module"`
		Operation string    `json:"operationId"`
		Duration  int64     `json:"durationMs"`
		Queue     int       `json:"queue"`
		Processed int       `json:"processed"`
		Code      string    `json:"code"`
	}{time.Now().UTC(), level, modules[module], uuid.NewString(), duration.Milliseconds(), queue, processed, outcomes[outcome]}
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if int64(len(data)) > l.limit {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	parent, err := platform.OpenDirectory(l.profile)
	if err != nil {
		return err
	}
	defer parent.Close()
	if err := parent.CreateDir("logs"); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	dir, err := platform.OpenDirectory(filepath.Join(l.profile, "logs"))
	if err != nil {
		return err
	}
	defer dir.Close()
	file, err := dir.AppendFile("atlas.log")
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err != nil {
		return errors.Join(err, file.Close())
	}
	if info.Size()+int64(len(data)) > l.limit {
		if err := file.Close(); err != nil {
			return err
		}
		if err := rotateLog(dir); err != nil {
			return err
		}
		file, err = dir.AppendFile("atlas.log")
		if err != nil {
			return err
		}
	}
	_, err = file.Write(data)
	return errors.Join(err, file.Close())
}

func rotateLog(dir *platform.Directory) error {
	logName := func(i int) string {
		if i == 0 {
			return "atlas.log"
		}
		return fmt.Sprintf("atlas.%d.log", i)
	}
	for i := 4; i >= 0; i-- {
		name := logName(i)
		object, err := dir.Stat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if object.Links != 1 || object.Directory {
			return platform.ErrBoundary
		}
		if i == 4 {
			err = dir.Remove(name)
		} else {
			err = os.Rename(filepath.Join(dir.Path, name), filepath.Join(dir.Path, logName(i+1)))
		}
		if err != nil {
			return err
		}
	}
	return nil
}
