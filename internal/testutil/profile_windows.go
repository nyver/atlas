// Package testutil provides Windows fixtures shared by the desktop tests.
package testutil

import (
	"errors"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// TempProfile retries only transient NTFS directory deletion failures after
// the service has closed. Register service cleanup after creating the profile.
func TempProfile(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Cleanup(func() {
		deadline := time.Now().Add(2 * time.Second)
		for {
			err := os.RemoveAll(home)
			if err == nil {
				return
			}
			// Leave WebView2 locks to the retry loop registered by t.TempDir.
			if errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
				return
			}
			if !errors.Is(err, windows.ERROR_DIR_NOT_EMPTY) || time.Now().After(deadline) {
				t.Errorf("remove temporary profile: %v", err)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	})
	return home
}
