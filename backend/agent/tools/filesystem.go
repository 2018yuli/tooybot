package tools

import (
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type ReadFileTool struct{}

func (t *ReadFileTool) Name() string        { return "read_file" }
func (t *ReadFileTool) Description() string { return "Read the contents of a file at the given path." }
func (t *ReadFileTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "The file path to read",
			},
		},
		"required": []any{"path"},
	}
}

func (t *ReadFileTool) Execute(params map[string]any) (string, error) {
	path, _ := params["path"].(string)
	if path == "" {
		return "Error: path is required", nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return "Error: file not found", nil
	}
	if info.IsDir() {
		return "Error: not a file", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "Error: permission denied", nil
	}
	return string(data), nil
}

type WriteFileTool struct{}

func (t *WriteFileTool) Name() string { return "write_file" }
func (t *WriteFileTool) Description() string {
	return "Write content to a file at the given path. Creates parent directories if needed."
}
func (t *WriteFileTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "The file path to write to",
			},
			"content": map[string]any{
				"type":        "string",
				"description": "The content to write",
			},
		},
		"required": []any{"path", "content"},
	}
}

func (t *WriteFileTool) Execute(params map[string]any) (string, error) {
	path, _ := params["path"].(string)
	content, _ := params["content"].(string)
	if path == "" {
		return "Error: path is required", nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "Error: cannot create parent directory", nil
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "Error: permission denied", nil
	}
	return "Successfully wrote content", nil
}

type EditFileTool struct{}

func (t *EditFileTool) Name() string { return "edit_file" }
func (t *EditFileTool) Description() string {
	return "Edit a file by replacing old_text with new_text. The old_text must exist exactly in the file."
}
func (t *EditFileTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "The file path to edit",
			},
			"old_text": map[string]any{
				"type":        "string",
				"description": "The exact text to find and replace",
			},
			"new_text": map[string]any{
				"type":        "string",
				"description": "The text to replace with",
			},
		},
		"required": []any{"path", "old_text", "new_text"},
	}
}

func (t *EditFileTool) Execute(params map[string]any) (string, error) {
	path, _ := params["path"].(string)
	oldText, _ := params["old_text"].(string)
	newText, _ := params["new_text"].(string)
	if path == "" {
		return "Error: path is required", nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "Error: file not found", nil
	}
	content := string(data)
	if !strings.Contains(content, oldText) {
		return "Error: old_text not found in file", nil
	}
	if strings.Count(content, oldText) > 1 {
		return "Warning: old_text appears multiple times. Provide more context.", nil
	}
	updated := strings.Replace(content, oldText, newText, 1)
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		return "Error: permission denied", nil
	}
	return "Successfully edited file", nil
}

type ListDirTool struct{}

func (t *ListDirTool) Name() string        { return "list_dir" }
func (t *ListDirTool) Description() string { return "List the contents of a directory." }
func (t *ListDirTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "The directory path to list",
			},
		},
		"required": []any{"path"},
	}
}

func (t *ListDirTool) Execute(params map[string]any) (string, error) {
	path, _ := params["path"].(string)
	log.Printf("Tool list_dir: executing ls in %v", path)
	if path == "" {
		return "Error: path is required", nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return "Error: directory not found", nil
	}
	if !info.IsDir() {
		return "Error: not a directory", nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return "Error: permission denied", nil
	}
	if len(entries) == 0 {
		return "Directory is empty", nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		prefix := "FILE "
		if entry.IsDir() {
			prefix = "DIR  "
		}
		names = append(names, prefix+entry.Name())
	}
	sort.Strings(names)
	return strings.Join(names, "\n"), nil
}
