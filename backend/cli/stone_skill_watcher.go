package cli

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	stoneTableStart = "<!-- STONE_TABLE_START -->"
	stoneTableEnd   = "<!-- STONE_TABLE_END -->"
)

func startStoneSkillAutoSync(ctx context.Context, workspacePath string, interval time.Duration) {
	scriptsDir, template, outputs := resolveStoneSkillPaths(workspacePath)
	if template == "" || scriptsDir == "" || len(outputs) == 0 {
		return
	}
	if _, err := os.Stat(template); err != nil {
		return
	}
	_ = os.MkdirAll(scriptsDir, 0o755)

	if interval < 500*time.Millisecond {
		interval = 500 * time.Millisecond
	}

	go func() {
		var last string
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			fp := stoneFingerprint(stoneTrackedPaths(scriptsDir, template))
			if fp != last {
				if err := renderStoneSkillTable(scriptsDir, template, outputs); err != nil {
					log.Printf("stone-skill sync error: %v", err)
				}
				last = fp
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
}

func resolveStoneSkillPaths(workspacePath string) (scriptsDir string, template string, outputs []string) {
	wsTemplate := filepath.Join(workspacePath, "stone_skill.md")
	wsScripts := filepath.Join(workspacePath, "scripts")
	wsSkillOut := filepath.Join(workspacePath, "skills", "stone-cli-scripts", "SKILL.md")

	repoRoot := guessRepoRoot()
	repoTemplate := filepath.Join(repoRoot, "workspace", "stone_skill.md")
	repoScripts := filepath.Join(repoRoot, "workspace", "scripts")

	// Prefer repo-local template/scripts when present (dev workflow); fallback to runtime workspace.
	if fileExists(repoTemplate) {
		template = repoTemplate
		if dirExists(repoScripts) {
			scriptsDir = repoScripts
		} else {
			scriptsDir = wsScripts
		}
		outputs = []string{repoTemplate, wsSkillOut}
		return
	}

	if fileExists(wsTemplate) {
		template = wsTemplate
		scriptsDir = wsScripts
		outputs = []string{wsTemplate, wsSkillOut}
		return
	}

	return "", "", nil
}

func guessRepoRoot() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return ""
	}
	// backend/cli/stone_skill_watcher.go -> repo root
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func stoneTrackedPaths(scriptsDir, template string) []string {
	out := []string{template, scriptsDir}
	files, _ := filepath.Glob(filepath.Join(scriptsDir, "*.stone"))
	sort.Strings(files)
	out = append(out, files...)
	return out
}

func stoneFingerprint(paths []string) string {
	h := sha256.New()
	for _, p := range paths {
		_, _ = h.Write([]byte(p))
		if st, err := os.Stat(p); err == nil {
			_, _ = h.Write([]byte(fmt.Sprintf("%d:%d", st.ModTime().UnixNano(), st.Size())))
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

func renderStoneSkillTable(scriptsDir, template string, outputs []string) error {
	table := buildStoneTable(scriptsDir, template)
	raw, err := os.ReadFile(template)
	if err != nil {
		return err
	}
	rendered := injectStoneTable(string(raw), table)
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

func buildStoneTable(scriptsDir, template string) string {
	root := filepath.Dir(filepath.Dir(template)) // .../workspace/stone_skill.md -> repo root
	files, _ := filepath.Glob(filepath.Join(scriptsDir, "*.stone"))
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
		desc := stoneFirstLine(path)
		absPath, _ := filepath.Abs(path)
		rel, err := filepath.Rel(root, absPath)
		displayPath := absPath
		if err == nil && !strings.HasPrefix(rel, "..") {
			displayPath = rel
		}
		displayPath = filepath.ToSlash(displayPath)
		lines = append(lines, fmt.Sprintf("| `%s` | %s | `%s` |", name, desc, displayPath))
	}

	return strings.Join(lines, "\n")
}

func stoneFirstLine(path string) string {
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

func injectStoneTable(content, table string) string {
	block := stoneTableStart + "\n" + table + "\n" + stoneTableEnd
	start := strings.Index(content, stoneTableStart)
	end := strings.Index(content, stoneTableEnd)
	if start >= 0 && end > start {
		end += len(stoneTableEnd)
		return content[:start] + block + content[end:]
	}
	content = strings.TrimRight(content, "\n")
	return content + "\n\n## Script Table\n\n" + block + "\n"
}

func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}
