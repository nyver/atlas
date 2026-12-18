package render

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

var plantBoundary = regexp.MustCompile(`(?i)^\s*@(?:start|end)[a-z0-9]+\b`)
var plantErrorLine = regexp.MustCompile(`(?im)^(?:lineNumber=|Error line\s+|ERROR\r?\n)(\d+)`)
var plantDot = regexp.MustCompile(`(?im)^\s*(?:@startdot\b|(?:strict\s+)?digraph\b)`)
var plantToolOverride = regexp.MustCompile(`(?i)^!pragma\s+(?:graphviz_dot|svek_trace)\b`)

// PlantVersion also checks for replaced tools before a persisted preview can be used.
func PlantVersion(ctx context.Context, root string, tools Tools) (string, error) {
	tools, err := checkedTools(root, tools)
	if err != nil {
		return "", err
	}
	if tools.JARHash == "" || tools.JARVersion == "" {
		return "", ErrJAR
	}
	hash, err := jarChecksum(ctx, tools.JAR)
	if err != nil {
		return "", err
	}
	if hash != tools.JARHash {
		return "", ErrJAR
	}
	version := tools.JARVersion + "|" + hash + "|" + tools.SelectedMode() + "|" + tools.BundleID
	for _, candidate := range []string{tools.Java, tools.Graphviz} {
		if candidate == "" {
			continue
		}
		info, err := os.Stat(candidate)
		if err != nil {
			return "", ErrToolPath
		}
		version += fmt.Sprintf("|%s|%d|%d", candidate, info.Size(), info.ModTime().UnixNano())
	}
	return version, nil
}

func PlantUML(ctx context.Context, root string, tools Tools, source string) (Picture, error) {
	if len(source) > MaxSource {
		return Picture{}, ErrLimit
	}
	if !utf8.ValidString(source) || strings.TrimSpace(source) == "" {
		return Picture{}, ErrSyntax
	}
	input, added, err := plantSource(source)
	if err != nil {
		return Picture{}, err
	}
	tools, err = checkedTools(root, tools)
	if err != nil {
		return Picture{}, err
	}
	if tools.Graphviz == "" && plantDot.MatchString(source) {
		return Picture{}, ErrGraphviz
	}
	dir, err := os.MkdirTemp("", "atlas-plantuml-")
	if err != nil {
		return Picture{}, err
	}
	defer removeRunDir(dir)
	args := append(plantArguments(tools.JAR), "-pipe", "-tpng", "-charset", "UTF-8", "-stdrpt:1", "-nometadata")
	child, err := runChild(ctx, tools.Java, dir, args, graphvizEnv(dir, tools.Graphviz), []byte(input), MaxPNG, 64<<10)
	if err != nil {
		if errors.Is(err, ErrLimit) || ctx.Err() != nil {
			return Picture{}, err
		}
		return Picture{}, ErrJava
	}
	diagnostic := string(child.stderr)
	lower := strings.ToLower(diagnostic)
	if strings.Contains(lower, "graphviz-unconfigured.exe") || strings.Contains(lower, "cannot find graphviz") ||
		strings.Contains(lower, "cannot execute graphviz") || strings.Contains(lower, "dot executable") {
		return Picture{}, ErrGraphviz
	}
	if child.exitCode != 0 || strings.Contains(diagnostic, "status=ERROR") {
		if strings.Contains(lower, "unable to access jarfile") || strings.Contains(lower, "invalid or corrupt jarfile") {
			return Picture{}, ErrJAR
		}
		line := 0
		if match := plantErrorLine.FindStringSubmatch(diagnostic); len(match) == 2 {
			line, _ = strconv.Atoi(match[1])
			// With -pipe the bare ERROR report uses a zero-based offset into the block.
			if strings.HasPrefix(match[0], "ERROR") {
				line++
			}
			line = max(0, line-added)
			if line > strings.Count(source, "\n")+1 {
				line = 0
			}
		}
		return Picture{}, Diagnostic{ErrSyntax, line}
	}
	return checkedPNG(child.stdout)
}

func plantSource(source string) (string, int, error) {
	starts, ends := 0, 0
	for index, line := range strings.Split(source, "\n") {
		trimmed := strings.ToLower(strings.TrimSpace(line))
		if strings.HasPrefix(trimmed, "!include") || strings.HasPrefix(trimmed, "!import") || plantToolOverride.MatchString(trimmed) ||
			(strings.HasPrefix(trimmed, "!theme ") && strings.Contains(trimmed, " from ")) {
			return "", 0, Diagnostic{ErrSyntax, index + 1}
		}
		if plantBoundary.MatchString(trimmed) {
			if strings.HasPrefix(trimmed, "@start") {
				starts++
			} else {
				ends++
			}
		}
	}
	if starts == 0 && ends == 0 {
		return "@startuml\n" + source + "\n@enduml\n", 1, nil
	}
	if starts != 1 || ends != 1 {
		return "", 0, ErrSyntax
	}
	return source, 0, nil
}
