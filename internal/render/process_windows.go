package render

import (
	"context"
	"errors"
	"os"
	"time"

	"atlas/internal/platform"
)

type childOutput struct {
	stdout, stderr []byte
	exitCode       uint32
}

func runChild(ctx context.Context, exe, dir string, args, extraEnv []string, input []byte, stdoutLimit, stderrLimit int64) (childOutput, error) {
	output, err := platform.RunProcess(ctx, exe, dir, args, extraEnv, input, stdoutLimit, stderrLimit)
	if errors.Is(err, platform.ErrProcessLimit) {
		err = ErrLimit
	}
	return childOutput{output.Stdout, output.Stderr, output.ExitCode}, err
}

func removeRunDir(dir string) {
	// Windows can briefly retain directory handles after WebView2 has exited.
	for attempt := 0; attempt < 8; attempt++ {
		if os.RemoveAll(dir) == nil {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
}
