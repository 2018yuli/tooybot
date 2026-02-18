package agent

import (
    "os"
    "path/filepath"
    "sort"
    "strings"
    "time"

    "toybot/utils"
)

type MemoryStore struct {
    Workspace string
    MemoryDir string
    MemoryFile string
}

func NewMemoryStore(workspace string) *MemoryStore {
    memDir, _ := utils.GetMemoryPath(workspace)
    return &MemoryStore{
        Workspace: workspace,
        MemoryDir: memDir,
        MemoryFile: filepath.Join(memDir, "MEMORY.md"),
    }
}

func (m *MemoryStore) todayFile() string {
    return filepath.Join(m.MemoryDir, utils.TodayDate()+".md")
}

func (m *MemoryStore) ReadToday() string {
    data, err := os.ReadFile(m.todayFile())
    if err != nil {
        return ""
    }
    return string(data)
}

func (m *MemoryStore) AppendToday(content string) error {
    path := m.todayFile()
    if _, err := os.Stat(path); err == nil {
        data, _ := os.ReadFile(path)
        content = string(data) + "\n" + content
    } else {
        header := "# " + utils.TodayDate() + "\n\n"
        content = header + content
    }
    return os.WriteFile(path, []byte(content), 0o644)
}

func (m *MemoryStore) ReadLongTerm() string {
    data, err := os.ReadFile(m.MemoryFile)
    if err != nil {
        return ""
    }
    return string(data)
}

func (m *MemoryStore) WriteLongTerm(content string) error {
    return os.WriteFile(m.MemoryFile, []byte(content), 0o644)
}

func (m *MemoryStore) GetRecentMemories(days int) string {
    if days <= 0 {
        days = 7
    }
    parts := []string{}
    today := time.Now().Truncate(24 * time.Hour)
    for i := 0; i < days; i++ {
        date := today.AddDate(0, 0, -i)
        path := filepath.Join(m.MemoryDir, date.Format("2006-01-02")+".md")
        if data, err := os.ReadFile(path); err == nil {
            parts = append(parts, string(data))
        }
    }
    return strings.Join(parts, "\n\n---\n\n")
}

func (m *MemoryStore) ListMemoryFiles() []string {
    entries, err := os.ReadDir(m.MemoryDir)
    if err != nil {
        return nil
    }
    files := []string{}
    for _, entry := range entries {
        if entry.IsDir() {
            continue
        }
        name := entry.Name()
        if matched, _ := filepath.Match("????-??-??.md", name); matched {
            files = append(files, filepath.Join(m.MemoryDir, name))
        }
    }
    sort.Sort(sort.Reverse(sort.StringSlice(files)))
    return files
}

func (m *MemoryStore) GetMemoryContext() string {
    parts := []string{}
    if longTerm := m.ReadLongTerm(); longTerm != "" {
        parts = append(parts, "## Long-term Memory\n"+longTerm)
    }
    if today := m.ReadToday(); today != "" {
        parts = append(parts, "## Today's Notes\n"+today)
    }
    return strings.Join(parts, "\n\n")
}
