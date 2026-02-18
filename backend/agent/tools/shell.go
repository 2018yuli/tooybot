package tools

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

type ExecTool struct {
	Timeout             time.Duration
	WorkingDir          string
	DenyPatterns        []string
	AllowPatterns       []string
	RestrictToWorkspace bool
}

func NewExecTool(timeout time.Duration, workingDir string, restrictToWorkspace bool) *ExecTool {
	return &ExecTool{
		Timeout:             timeout,
		WorkingDir:          workingDir,
		RestrictToWorkspace: restrictToWorkspace,
		DenyPatterns: []string{
			`\brm\s+-[rf]{1,2}\b`,
			`\bdel\s+/[fq]\b`,
			`\brmdir\s+/s\b`,
			`\b(format|mkfs|diskpart)\b`,
			`\bdd\s+if=`,
			`>\s*/dev/sd`,
			`\b(shutdown|reboot|poweroff)\b`,
			`:\(\)\s*\{.*\};\s*:`,
		},
	}
}

func (t *ExecTool) Name() string { return "exec" }
func (t *ExecTool) Description() string {
	return "Execute a shell command and return its output. Use with caution."
}
func (t *ExecTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"command": map[string]any{
				"type":        "string",
				"description": "The shell command to execute",
			},
			"working_dir": map[string]any{
				"type":        "string",
				"description": "Optional working directory for the command",
			},
		},
		"required": []any{"command"},
	}
}

func (t *ExecTool) Execute(params map[string]any) (string, error) {
	cmdStr, _ := params["command"].(string)
	if cmdStr == "" {
		return "Error: command is required", nil
	}
	workingDir, _ := params["working_dir"].(string)
	if workingDir == "" {
		workingDir = t.WorkingDir
	}

	if err := t.guardCommand(cmdStr, workingDir); err != nil {
		return err.Error(), nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), t.Timeout)
	defer cancel()

	cmd := buildShellCommand(ctx, cmdStr)
	if workingDir != "" {
		cmd.Dir = workingDir
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	out := stdout.String()
	errOut := strings.TrimSpace(stderr.String())

	if errOut != "" {
		out = out + "\nSTDERR:\n" + errOut
	}
	if err != nil {
		if out == "" {
			out = err.Error()
		} else {
			out = out + "\n" + err.Error()
		}
	}

	if out == "" {
		out = "(no output)"
	}
	if len(out) > 10000 {
		out = out[:10000] + "\n... (truncated)"
	}
	return out, nil
}

func (t *ExecTool) guardCommand(cmd string, workingDir string) error {
	lower := strings.ToLower(strings.TrimSpace(cmd))
	for _, pattern := range t.DenyPatterns {
		if regexp.MustCompile(pattern).FindStringIndex(lower) != nil {
			return errors.New("Error: Command blocked by safety guard (dangerous pattern detected)")
		}
	}
	if len(t.AllowPatterns) > 0 {
		allowed := false
		for _, pattern := range t.AllowPatterns {
			if regexp.MustCompile(pattern).FindStringIndex(lower) != nil {
				allowed = true
				break
			}
		}
		if !allowed {
			return errors.New("Error: Command blocked by safety guard (not in allowlist)")
		}
	}
	if t.RestrictToWorkspace {
		if strings.Contains(cmd, "..\\") || strings.Contains(cmd, "../") {
			return errors.New("Error: Command blocked by safety guard (path traversal detected)")
		}
		base := workingDir
		if base == "" {
			if cwd, err := os.Getwd(); err == nil {
				base = cwd
			}
		}
		if base != "" {
			baseAbs, err := filepath.Abs(base)
			if err != nil {
				return errors.New("Error: Command blocked by safety guard (invalid working dir)")
			}
			paths := extractAbsolutePaths(cmd)
			for _, raw := range paths {
				clean := filepath.Clean(raw)
				if !strings.HasPrefix(clean, baseAbs+string(os.PathSeparator)) && clean != baseAbs {
					return errors.New("Error: Command blocked by safety guard (path outside working dir)")
				}
			}
		}
	}
	return nil
}

func extractAbsolutePaths(cmd string) []string {
	paths := []string{}
	winRe := regexp.MustCompile(`[A-Za-z]:\\\\[^\\s\"']+`)
	posixRe := regexp.MustCompile(`/[^\\s\"']+`)
	paths = append(paths, winRe.FindAllString(cmd, -1)...)
	paths = append(paths, posixRe.FindAllString(cmd, -1)...)
	return paths
}

func buildShellCommand(ctx context.Context, cmd string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.CommandContext(ctx, "cmd", "/C", cmd)
	}
	return exec.CommandContext(ctx, "sh", "-c", cmd)
}
