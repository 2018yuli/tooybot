package channels

import (
    "context"
    "fmt"
    "sync"

    "toybot/bus"
    "toybot/config"
)

type Manager struct {
    Config   config.Config
    Bus      *bus.MessageBus
    channels map[string]Channel
    mu       sync.RWMutex
}

func NewManager(cfg config.Config, bus *bus.MessageBus) *Manager {
    m := &Manager{
        Config:   cfg,
        Bus:      bus,
        channels: make(map[string]Channel),
    }
    m.initChannels()
    return m
}

func (m *Manager) initChannels() {
    if m.Config.Channels.Telegram.Enabled {
        m.channels["telegram"] = NewTelegramChannel(m.Config.Channels.Telegram, m.Bus)
    }
    if m.Config.Channels.WhatsApp.Enabled {
        m.channels["whatsapp"] = NewWhatsAppChannel(m.Config.Channels.WhatsApp, m.Bus)
    }
    if m.Config.Channels.Feishu.Enabled {
        m.channels["feishu"] = NewFeishuChannel(m.Config.Channels.Feishu, m.Bus)
    }
}

func (m *Manager) StartAll(ctx context.Context) error {
    if len(m.channels) == 0 {
        return fmt.Errorf("no channels enabled")
    }

    go m.Bus.DispatchOutbound(ctx)

    var wg sync.WaitGroup
    for _, ch := range m.channels {
        wg.Add(1)
        go func(c Channel) {
            defer wg.Done()
            _ = c.Start(ctx)
        }(ch)
    }
    wg.Wait()
    return nil
}

func (m *Manager) StopAll() {
    m.mu.RLock()
    defer m.mu.RUnlock()
    for _, ch := range m.channels {
        _ = ch.Stop()
    }
    m.Bus.Stop()
}

func (m *Manager) GetChannel(name string) Channel {
    m.mu.RLock()
    defer m.mu.RUnlock()
    return m.channels[name]
}

func (m *Manager) EnabledChannels() []string {
    m.mu.RLock()
    defer m.mu.RUnlock()
    out := make([]string, 0, len(m.channels))
    for name := range m.channels {
        out = append(out, name)
    }
    return out
}

func (m *Manager) Status() map[string]map[string]any {
    m.mu.RLock()
    defer m.mu.RUnlock()
    out := map[string]map[string]any{}
    for name, ch := range m.channels {
        out[name] = map[string]any{
            "enabled": true,
            "running": ch.IsRunning(),
        }
    }
    return out
}
