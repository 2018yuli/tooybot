package session

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"toybot/utils"
)

type Session struct {
	Key       string           `json:"key"`
	Messages  []map[string]any `json:"messages"`
	CreatedAt time.Time        `json:"created_at"`
	UpdatedAt time.Time        `json:"updated_at"`
	Metadata  map[string]any   `json:"metadata"`
}

func NewSession(key string) *Session {
	return &Session{
		Key:       key,
		Messages:  []map[string]any{},
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
		Metadata:  map[string]any{},
	}
}

func (s *Session) AddMessage(role, content string, extra map[string]any) {
	msg := map[string]any{
		"role":      role,
		"content":   content,
		"timestamp": time.Now().Format(time.RFC3339),
	}
	for k, v := range extra {
		msg[k] = v
	}
	s.Messages = append(s.Messages, msg)
	s.UpdatedAt = time.Now()
}

func (s *Session) GetHistory(maxMessages int) []map[string]any {
	if maxMessages <= 0 {
		maxMessages = 50
	}
	start := 0
	if len(s.Messages) > maxMessages {
		start = len(s.Messages) - maxMessages
	}
	recent := s.Messages[start:]
	history := make([]map[string]any, 0, len(recent))
	for _, m := range recent {
		history = append(history, map[string]any{
			"role":    m["role"],
			"content": m["content"],
		})
	}
	return history
}

func (s *Session) Clear() {
	s.Messages = []map[string]any{}
	s.UpdatedAt = time.Now()
}

type SessionManager struct {
	sessionsDir string
	cache       map[string]*Session
	mu          sync.Mutex
}

func NewSessionManager(workspace string) (*SessionManager, error) {
	dir, err := utils.GetSessionsPath()
	if err != nil {
		return nil, err
	}
	return &SessionManager{
		sessionsDir: dir,
		cache:       make(map[string]*Session),
	}, nil
}

func (m *SessionManager) sessionPath(key string) string {
	safe := utils.SafeFilename(strings.ReplaceAll(key, ":", "_"))
	return filepath.Join(m.sessionsDir, safe+".jsonl")
}

func (m *SessionManager) GetOrCreate(key string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()

	if s, ok := m.cache[key]; ok {
		return s
	}

	if s := m.load(key); s != nil {
		m.cache[key] = s
		return s
	}

	s := NewSession(key)
	m.cache[key] = s
	return s
}

func (m *SessionManager) load(key string) *Session {
	path := m.sessionPath(key)
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	session := NewSession(key)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var data map[string]any
		if err := json.Unmarshal([]byte(line), &data); err != nil {
			continue
		}
		if t, ok := data["_type"].(string); ok && t == "metadata" {
			if v, ok := data["created_at"].(string); ok {
				if ts, err := time.Parse(time.RFC3339, v); err == nil {
					session.CreatedAt = ts
				}
			}
			if v, ok := data["updated_at"].(string); ok {
				if ts, err := time.Parse(time.RFC3339, v); err == nil {
					session.UpdatedAt = ts
				}
			}
			if meta, ok := data["metadata"].(map[string]any); ok {
				session.Metadata = meta
			}
			continue
		}
		session.Messages = append(session.Messages, data)
	}
	return session
}

func (m *SessionManager) Save(session *Session) error {
	path := m.sessionPath(session.Key)
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	writer := bufio.NewWriter(f)
	meta := map[string]any{
		"_type":      "metadata",
		"created_at": session.CreatedAt.Format(time.RFC3339),
		"updated_at": session.UpdatedAt.Format(time.RFC3339),
		"metadata":   session.Metadata,
	}
	if b, err := json.Marshal(meta); err == nil {
		_, _ = writer.WriteString(string(b) + "\n")
	}
	for _, msg := range session.Messages {
		if b, err := json.Marshal(msg); err == nil {
			_, _ = writer.WriteString(string(b) + "\n")
		}
	}
	_ = writer.Flush()

	m.mu.Lock()
	m.cache[session.Key] = session
	m.mu.Unlock()
	return nil
}

func (m *SessionManager) Delete(key string) bool {
	m.mu.Lock()
	delete(m.cache, key)
	m.mu.Unlock()

	path := m.sessionPath(key)
	if _, err := os.Stat(path); err == nil {
		_ = os.Remove(path)
		return true
	}
	return false
}

func (m *SessionManager) ListSessions() []map[string]any {
	entries, err := os.ReadDir(m.sessionsDir)
	if err != nil {
		return nil
	}

	sessions := []map[string]any{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		path := filepath.Join(m.sessionsDir, entry.Name())
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		if scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			var data map[string]any
			if err := json.Unmarshal([]byte(line), &data); err == nil {
				if t, ok := data["_type"].(string); ok && t == "metadata" {
					key := strings.TrimSuffix(entry.Name(), ".jsonl")
					key = strings.ReplaceAll(key, "_", ":")
					sessions = append(sessions, map[string]any{
						"key":        key,
						"created_at": data["created_at"],
						"updated_at": data["updated_at"],
						"path":       path,
					})
				}
			}
		}
		_ = f.Close()
	}

	sort.Slice(sessions, func(i, j int) bool {
		a, _ := sessions[i]["updated_at"].(string)
		b, _ := sessions[j]["updated_at"].(string)
		return a > b
	})
	return sessions
}
