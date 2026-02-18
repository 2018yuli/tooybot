package heartbeat

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const DefaultInterval = 30 * time.Minute

const HeartbeatPrompt = "Read HEARTBEAT.md in your workspace (if it exists).\nFollow any instructions or tasks listed there.\nIf nothing needs attention, reply with just: HEARTBEAT_OK"

const HeartbeatOKToken = "HEARTBEAT_OK"

func IsHeartbeatEmpty(content string) bool {
	if strings.TrimSpace(content) == "" {
		return true
	}
	skip := map[string]bool{"- [ ]": true, "* [ ]": true, "- [x]": true, "* [x]": true}
	lines := strings.Split(content, "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "<!--") || skip[trimmed] {
			continue
		}
		return false
	}
	return true
}

type Handler func(context.Context, string) (string, error)

type Service struct {
	Workspace   string
	OnHeartbeat Handler
	Interval    time.Duration
	Enabled     bool

	running bool
	stopCh  chan struct{}
}

func NewService(workspace string, onHeartbeat Handler, interval time.Duration, enabled bool) *Service {
	if interval <= 0 {
		interval = DefaultInterval
	}
	return &Service{
		Workspace:   workspace,
		OnHeartbeat: onHeartbeat,
		Interval:    interval,
		Enabled:     enabled,
		stopCh:      make(chan struct{}),
	}
}

func (s *Service) heartbeatFile() string {
	return filepath.Join(s.Workspace, "HEARTBEAT.md")
}

func (s *Service) readHeartbeatFile() string {
	data, err := os.ReadFile(s.heartbeatFile())
	if err != nil {
		return ""
	}
	return string(data)
}

func (s *Service) Start(ctx context.Context) {
	if !s.Enabled {
		return
	}
	s.running = true
	ticker := time.NewTicker(s.Interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.tick(ctx)
			case <-s.stopCh:
				return
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (s *Service) Stop() {
	if !s.running {
		return
	}
	s.running = false
	close(s.stopCh)
}

func (s *Service) TriggerNow(ctx context.Context) (string, error) {
	if s.OnHeartbeat == nil {
		return "", nil
	}
	return s.OnHeartbeat(ctx, HeartbeatPrompt)
}

func (s *Service) tick(ctx context.Context) {
	content := s.readHeartbeatFile()
	if IsHeartbeatEmpty(content) {
		return
	}
	if s.OnHeartbeat == nil {
		return
	}
	resp, err := s.OnHeartbeat(ctx, HeartbeatPrompt)
	if err != nil {
		return
	}
	cleaned := strings.ToUpper(strings.ReplaceAll(resp, "_", ""))
	if strings.Contains(cleaned, strings.ReplaceAll(HeartbeatOKToken, "_", "")) {
		return
	}
}
