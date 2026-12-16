package render

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--render-overflow":
			_, _ = fmt.Fprint(os.Stdout, strings.Repeat("x", 100_000))
			os.Exit(0)
		case "--render-wait":
			time.Sleep(time.Minute)
			os.Exit(0)
		case "--render-child":
			child := exec.Command(os.Args[0], "--render-wait")
			if child.Start() != nil || os.WriteFile(os.Args[2], []byte(strconv.Itoa(child.Process.Pid)), 0600) != nil {
				os.Exit(1)
			}
			_ = child.Wait()
			os.Exit(0)
		}
	}
	os.Exit(m.Run())
}

func TestRenderProcessLimitsAndChildCleanup(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := runChild(t.Context(), exe, dir, []string{"--render-overflow"}, nil, nil, 1024, 1024); !errors.Is(err, ErrLimit) {
		t.Fatalf("Excess output: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	pidFile := filepath.Join(dir, "pid.txt")
	finished := make(chan error, 1)
	go func() {
		_, err := runChild(ctx, exe, dir, []string{"--render-child", pidFile}, nil, nil, 1024, 1024)
		finished <- err
	}()
	deadline := time.Now().Add(4 * time.Second)
	var pid int
	for pid == 0 && time.Now().Before(deadline) {
		data, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(string(data))
		if pid == 0 {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if pid == 0 {
		t.Fatal("No test child started")
	}
	child, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(child)
	cancel()
	if err := <-finished; !errors.Is(err, context.Canceled) {
		t.Fatalf("Process did not cancel: %v", err)
	}
	if state, err := windows.WaitForSingleObject(child, 1000); err != nil || state != windows.WAIT_OBJECT_0 {
		t.Fatalf("Descendant still active: %d %v", state, err)
	}
}

func TestPlantUMLPlantSource(t *testing.T) {
	if given, offset, err := plantSource("Alice -> Bob: Привет"); err != nil || offset != 1 || !strings.Contains(given, "\nAlice -> Bob: Привет\n") {
		t.Fatalf("Unexpected wrapper: %q, %d, %v", given, offset, err)
	}
	for _, source := range []string{"@startuml\n@enduml\n@startuml\n@enduml", "!include extra.puml", "@startuml\nAlice -> Bob"} {
		if _, _, err := plantSource(source); !errors.Is(err, ErrSyntax) {
			t.Fatalf("Expected rejection: %v", err)
		}
	}
}

func TestNativePlantUML(t *testing.T) {
	java, jar := os.Getenv("ATLAS_TEST_JAVA"), os.Getenv("ATLAS_TEST_PLANTUML")
	if java == "" || jar == "" {
		t.Skip("requires Java and trusted PlantUML JAR")
	}
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	tools, err := VerifyTools(ctx, root, Tools{Java: java, JAR: jar})
	if err != nil || tools.JARVersion == "" || len(tools.JARHash) != 64 {
		t.Fatalf("Verify tools: %v", err)
	}
	if pic, err := PlantUML(ctx, root, tools, "Alice -> Bob: Привет"); err != nil || pic.Width < 1 {
		t.Fatalf("Native sequence render: %v", err)
	}
	_, err = PlantUML(ctx, root, tools, "participant Bob\nAlice -> Bob: Привет\ninvalid declaration xx")
	var syntax Diagnostic
	if !errors.As(err, &syntax) || syntax.Line != 3 {
		t.Fatalf("Wrong wrapped error diagnostic: %+v (%v)", syntax, err)
	}
	if _, err := PlantUML(ctx, root, tools, "@startdot\ndigraph G {\nA -> B\n}\n@enddot"); !errors.Is(err, ErrGraphviz) {
		t.Fatalf("Missing Graphviz not reported: %v", err)
	}
	if _, err := PlantUML(ctx, root, Tools{JAR: jar}, "Alice -> Bob"); !errors.Is(err, ErrJava) {
		t.Fatalf("Missing Java not reported: %v", err)
	}
	if _, err := PlantUML(ctx, root, Tools{Java: java}, "Alice -> Bob"); !errors.Is(err, ErrJAR) {
		t.Fatalf("Missing JAR not reported: %v", err)
	}
}
