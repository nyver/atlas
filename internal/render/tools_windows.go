package render

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"atlas/internal/vault"
	"golang.org/x/sys/windows"
)

var (
	ErrJava          = errors.New("java unavailable")
	ErrJAR           = errors.New("plantuml jar unavailable")
	ErrGraphviz      = errors.New("graphviz unavailable")
	ErrConfig        = errors.New("renderer configuration version unsupported")
	ErrToolPath      = errors.New("renderer tool path invalid")
	plantVersion     = regexp.MustCompile(`(?i)PlantUML version ([0-9][0-9.a-z-]{0,40})`)
	javaVersion      = regexp.MustCompile(`(?i)version "([0-9][0-9.a-z+_-]{0,40})"`)
	graphvizVersion  = regexp.MustCompile(`(?i)graphviz version ([0-9][0-9.a-z+_-]{0,40})`)
	validToolVersion = regexp.MustCompile(`(?i)^[0-9][0-9.a-z+_-]{0,40}$`)
)

type Tools struct {
	Mode            string `json:"mode,omitempty"`
	Java            string `json:"java,omitempty"`
	JAR             string `json:"jar,omitempty"`
	Graphviz        string `json:"graphviz,omitempty"`
	JARVersion      string `json:"jarVersion,omitempty"`
	JARHash         string `json:"jarHash,omitempty"`
	JavaVersion     string `json:"javaVersion,omitempty"`
	GraphvizVersion string `json:"graphvizVersion,omitempty"`
	BundleID        string `json:"-"`
}

const (
	Bundled  = "bundled"
	External = "external"
)

func (t Tools) SelectedMode() string {
	if t.Mode != "" {
		return t.Mode
	}
	if t.Java != "" || t.JAR != "" || t.Graphviz != "" {
		return External
	}
	return Bundled
}

func VerifyTools(ctx context.Context, root string, tools Tools) (Tools, error) {
	tools, err := checkedTools(root, tools)
	if err != nil {
		return Tools{}, err
	}
	dir, err := os.MkdirTemp("", "atlas-tool-check-")
	if err != nil {
		return Tools{}, err
	}
	defer removeRunDir(dir)
	version, err := runChild(ctx, tools.Java, dir, []string{"-version"}, nil, nil, 64<<10, 64<<10)
	if err != nil || version.exitCode != 0 {
		return Tools{}, toolFailure(ctx, ErrJava)
	}
	tools.JavaVersion = parsedVersion(javaVersion, string(version.stderr)+"\n"+string(version.stdout))
	tools.JARHash, err = jarChecksum(ctx, tools.JAR)
	if err != nil {
		return Tools{}, err
	}
	args := append(plantArguments(tools.JAR), "-version")
	version, err = runChild(ctx, tools.Java, dir, args, graphvizEnv(dir, tools.Graphviz), nil, 64<<10, 64<<10)
	match := plantVersion.FindSubmatch(version.stdout)
	missingOptional := tools.Graphviz == "" && strings.Contains(string(version.stdout)+string(version.stderr), "Dot executable does not exist")
	if err != nil || (version.exitCode != 0 && !missingOptional) || len(match) != 2 {
		return Tools{}, toolFailure(ctx, ErrJAR)
	}
	tools.JARVersion = string(match[1])
	tools.GraphvizVersion = ""
	if tools.Graphviz != "" {
		version, err = runChild(ctx, tools.Graphviz, dir, []string{"-V"}, nil, nil, 64<<10, 64<<10)
		if err != nil || version.exitCode != 0 || !strings.Contains(string(version.stderr)+string(version.stdout), "graphviz version") {
			return Tools{}, toolFailure(ctx, ErrGraphviz)
		}
		tools.GraphvizVersion = parsedVersion(graphvizVersion, string(version.stderr)+"\n"+string(version.stdout))
	}
	return tools, nil
}

func parsedVersion(pattern *regexp.Regexp, output string) string {
	if match := pattern.FindStringSubmatch(output); len(match) == 2 {
		return match[1]
	}
	return ""
}

func toolFailure(ctx context.Context, fallback error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return fallback
}

func plantArguments(jar string) []string {
	return []string{"-DPLANTUML_SECURITY_PROFILE=SANDBOX", "-Djava.awt.headless=true", "-Xmx256m", "-jar", jar}
}

func graphvizEnv(dir, dot string) []string {
	if dot == "" {
		dot = filepath.Join(dir, "graphviz-unconfigured.exe")
	}
	return []string{"GRAPHVIZ_DOT=" + dot, "SERVER_NAME=atlas", "GVBINDIR=" + filepath.Dir(dot)}
}

func ReadTools(dir string) (Tools, error) {
	fields, err := toolConfig(dir)
	if err != nil {
		return Tools{}, err
	}
	var result Tools
	if raw := fields["renderers"]; raw != nil {
		var parsed *Tools
		if json.Unmarshal(raw, &parsed) != nil || parsed == nil {
			return Tools{}, ErrConfig
		}
		result = *parsed
	}
	if result.Mode != "" && result.Mode != Bundled && result.Mode != External {
		return Tools{}, ErrConfig
	}
	for _, version := range []*string{&result.JARVersion, &result.JavaVersion, &result.GraphvizVersion} {
		if !validToolVersion.MatchString(*version) {
			*version = ""
		}
	}
	return result, nil
}

func WriteTools(dir string, tools Tools) error {
	fields, err := toolConfig(dir)
	if err != nil {
		return err
	}
	renderers := make(map[string]json.RawMessage)
	if raw := fields["renderers"]; raw != nil && (json.Unmarshal(raw, &renderers) != nil || renderers == nil) {
		return ErrConfig
	}
	if tools.Mode != "" && tools.Mode != Bundled && tools.Mode != External {
		return ErrConfig
	}
	for key, value := range map[string]string{"mode": tools.Mode, "java": tools.Java, "jar": tools.JAR, "graphviz": tools.Graphviz,
		"jarVersion": tools.JARVersion, "jarHash": tools.JARHash, "javaVersion": tools.JavaVersion, "graphvizVersion": tools.GraphvizVersion} {
		if value == "" {
			delete(renderers, key)
		} else {
			renderers[key], _ = json.Marshal(value)
		}
	}
	fields["renderers"], _ = json.Marshal(renderers)
	return vault.WriteConfig(dir, fields)
}

func toolConfig(dir string) (map[string]json.RawMessage, error) {
	fields, err := vault.ReadConfig(dir)
	if err != nil {
		return nil, ErrConfig
	}
	return fields, nil
}

func ToolPath(root, candidate, kind string) (string, error) {
	if !filepath.IsAbs(candidate) || strings.HasPrefix(candidate, `\\`) || len(filepath.VolumeName(candidate)) != 2 {
		return "", ErrToolPath
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil || !filepath.IsAbs(resolved) || len(filepath.VolumeName(resolved)) != 2 || vault.Overlaps(root, resolved) {
		return "", ErrToolPath
	}
	volume, err := windows.UTF16PtrFromString(filepath.VolumeName(resolved) + `\`)
	if err != nil || windows.GetDriveType(volume) != windows.DRIVE_FIXED {
		return "", ErrToolPath
	}
	fileInfo, err := os.Stat(resolved)
	if err != nil || !fileInfo.Mode().IsRegular() {
		return "", ErrToolPath
	}
	name := strings.ToLower(filepath.Base(resolved))
	switch kind {
	case "java":
		if name != "java.exe" {
			return "", ErrToolPath
		}
	case "jar":
		if filepath.Ext(name) != ".jar" || fileInfo.Size() < 4 || fileInfo.Size() > 128<<20 {
			return "", ErrToolPath
		}
	case "graphviz":
		if name != "dot.exe" {
			return "", ErrToolPath
		}
	default:
		return "", ErrToolPath
	}
	return resolved, nil
}

func checkedTools(root string, tools Tools) (Tools, error) {
	java, err := ToolPath(root, tools.Java, "java")
	if err != nil {
		return Tools{}, ErrJava
	}
	jar, err := ToolPath(root, tools.JAR, "jar")
	if err != nil {
		return Tools{}, ErrJAR
	}
	tools.Java, tools.JAR = java, jar
	if tools.Graphviz != "" {
		tools.Graphviz, err = ToolPath(root, tools.Graphviz, "graphviz")
		if err != nil {
			return Tools{}, ErrGraphviz
		}
	}
	return tools, nil
}

func jarChecksum(ctx context.Context, filename string) (string, error) {
	input, err := os.Open(filename)
	if err != nil {
		return "", ErrJAR
	}
	defer input.Close()
	hash := sha256.New()
	var total int64
	buffer := make([]byte, 64<<10)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := input.Read(buffer)
		total += int64(n)
		if total > 128<<20 {
			return "", ErrLimit
		}
		_, _ = hash.Write(buffer[:n])
		if errors.Is(err, io.EOF) {
			return hex.EncodeToString(hash.Sum(nil)), nil
		}
		if err != nil {
			return "", ErrJAR
		}
	}
}
