package utils

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func EnsureDir(path string) (string, error) {
	if path == "" {
		return "", errors.New("path is empty")
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		return "", err
	}
	return path, nil
}

func GetDataPath() (string, error) {
	if env := strings.TrimSpace(os.Getenv("TOYBOT_HOME")); env != "" {
		return EnsureDir(expandUser(env))
	}
	if env := strings.TrimSpace(os.Getenv("TOYBOT_DATA_DIR")); env != "" {
		return EnsureDir(expandUser(env))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return EnsureDir(filepath.Join(home, ".toybot"))
}

func GetWorkspacePath(workspace string) (string, error) {
	if workspace != "" {
		p := expandUser(workspace)
		return EnsureDir(p)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return EnsureDir(filepath.Join(home, ".toybot", "workspace"))
}

func GetSessionsPath() (string, error) {
	data, err := GetDataPath()
	if err != nil {
		return "", err
	}
	return EnsureDir(filepath.Join(data, "sessions"))
}

func GetMemoryPath(workspace string) (string, error) {
	ws, err := GetWorkspacePath(workspace)
	if err != nil {
		return "", err
	}
	return EnsureDir(filepath.Join(ws, "memory"))
}

func GetSkillsPath(workspace string) (string, error) {
	ws, err := GetWorkspacePath(workspace)
	if err != nil {
		return "", err
	}
	return EnsureDir(filepath.Join(ws, "skills"))
}

func TodayDate() string {
	return time.Now().Format("2006-01-02")
}

func Timestamp() string {
	return time.Now().Format(time.RFC3339)
}

func TruncateString(s string, maxLen int, suffix string) string {
	if maxLen <= 0 {
		return ""
	}
	if suffix == "" {
		suffix = "..."
	}
	if len(s) <= maxLen {
		return s
	}
	if maxLen <= len(suffix) {
		return suffix[:maxLen]
	}
	return s[:maxLen-len(suffix)] + suffix
}

func SafeFilename(name string) string {
	unsafe := `<>:"/\\|?*`
	for _, ch := range unsafe {
		name = strings.ReplaceAll(name, string(ch), "_")
	}
	return strings.TrimSpace(name)
}

func ParseSessionKey(key string) (string, string, error) {
	parts := strings.SplitN(key, ":", 2)
	if len(parts) != 2 {
		return "", "", errors.New("invalid session key")
	}
	return parts[0], parts[1], nil
}

func expandUser(path string) string {
	if path == "" || path[0] != '~' {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	if path == "~" {
		return home
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~\\") {
		return filepath.Join(home, path[2:])
	}
	return path
}
