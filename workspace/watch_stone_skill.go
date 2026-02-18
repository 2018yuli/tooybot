package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	startMarker = "<!-- STONE_TABLE_START -->"
	endMarker   = "<!-- STONE_TABLE_END -->"
)

type outputsFlag []string

func (o *outputsFlag) String() string {
	return strings.Join(*o, ",")
}

func (o *outputsFlag) Set(v string) error {
	v = strings.TrimSpace(v)
	if v == "" {
		return fmt.Errorf("output must not be empty")
	}
	*o = append(*o, v)
	return nil
}

func readFirstLine(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "(unreadable)"
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	if !sc.Scan() {
		return "(empty first line)"
	}
	line := strings.TrimSpace(sc.Text())
	if line == "" {
		return "(empty first line)"
	}
	return strings.ReplaceAll(line, "|", `\|`)
}

func buildTable(scriptsDir string, repoRoot string) string {
	pattern := filepath.Join(scriptsDir, "*.stone")
	files, _ := filepath.Glob(pattern)
	sort.Strings(files)

	lines := []string{
		"| Script Name | Small Description (first line) | Script Path |",
		"|---|---|---|",
	}

	if len(files) == 0 {
		lines = append(lines, "| _none_ | no `.stone` files found in `workspace/scripts/` | - |")
		return strings.Join(lines, "\n")
	}

	for _, path := range files {
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		desc := readFirstLine(path)

		absPath, _ := filepath.Abs(path)
		rel, relErr := filepath.Rel(repoRoot, absPath)
		displayPath := absPath
		if relErr == nil && !strings.HasPrefix(rel, "..") {
			displayPath = rel
		}
		displayPath = filepath.ToSlash(displayPath)
		lines = append(lines, fmt.Sprintf("| `%s` | %s | `%s` |", name, desc, displayPath))
	}

	return strings.Join(lines, "\n")
}

func injectTable(content string, table string) string {
	block := startMarker + "\n" + table + "\n" + endMarker

	start := strings.Index(content, startMarker)
	end := strings.Index(content, endMarker)
	if start >= 0 && end > start {
		end += len(endMarker)
		return content[:start] + block + content[end:]
	}

	content = strings.TrimRight(content, "\n")
	return content + "\n\n## Script Table\n\n" + block + "\n"
}

func fingerprint(paths []string) string {
	h := sha256.New()
	for _, p := range paths {
		_, _ = h.Write([]byte(p))
		st, err := os.Stat(p)
		if err == nil {
			_, _ = h.Write([]byte(fmt.Sprintf("%d:%d", st.ModTime().UnixNano(), st.Size())))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func trackedPaths(scriptsDir, template string) []string {
	out := []string{template, scriptsDir}
	pattern := filepath.Join(scriptsDir, "*.stone")
	files, _ := filepath.Glob(pattern)
	sort.Strings(files)
	out = append(out, files...)
	return out
}

func renderOnce(scriptsDir, template string, outputs []string, repoRoot string) error {
	table := buildTable(scriptsDir, repoRoot)

	raw, err := os.ReadFile(template)
	if err != nil {
		return err
	}
	rendered := injectTable(string(raw), table)

	for _, out := range outputs {
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(out, []byte(rendered), 0o644); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	var scriptsDir string
	var template string
	var repoRoot string
	var watch bool
	var interval float64
	var outputs outputsFlag

	flag.StringVar(&scriptsDir, "scripts-dir", "", "Directory with *.stone files")
	flag.StringVar(&template, "template", "", "Template skill markdown file")
	flag.Var(&outputs, "output", "Output skill file(s). Pass multiple times.")
	flag.StringVar(&repoRoot, "repo-root", ".", "Repo root for relative path display in table")
	flag.Float64Var(&interval, "interval", 2.0, "Polling interval in seconds for watch mode")
	flag.BoolVar(&watch, "watch", false, "Keep watching for changes")
	flag.Parse()

	if scriptsDir == "" || template == "" || len(outputs) == 0 {
		fmt.Fprintln(os.Stderr, "required: --scripts-dir --template --output")
		os.Exit(2)
	}

	absScriptsDir, _ := filepath.Abs(scriptsDir)
	absTemplate, _ := filepath.Abs(template)
	absRepoRoot, _ := filepath.Abs(repoRoot)

	absOutputs := make([]string, 0, len(outputs))
	for _, o := range outputs {
		abs, _ := filepath.Abs(o)
		absOutputs = append(absOutputs, abs)
	}

	last := ""
	for {
		fp := fingerprint(trackedPaths(absScriptsDir, absTemplate))
		if fp != last {
			if err := renderOnce(absScriptsDir, absTemplate, absOutputs, absRepoRoot); err != nil {
				fmt.Fprintln(os.Stderr, "render error:", err)
			} else {
				fmt.Println("updated skill table")
			}
			last = fp
		}
		if !watch {
			return
		}
		if interval < 0.5 {
			interval = 0.5
		}
		time.Sleep(time.Duration(interval * float64(time.Second)))
	}
}
