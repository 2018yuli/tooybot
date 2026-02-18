package channels

import (
	"context"
	"strings"
	"sync/atomic"
	"time"

	"toybot/bus"
)

type Channel interface {
	Name() string
	Start(context.Context) error
	Stop() error
	Send(context.Context, bus.OutboundMessage) error
	IsRunning() bool
}

type BaseChannel struct {
	name      string
	bus       *bus.MessageBus
	allowFrom []string
	running   atomic.Bool
}

func NewBaseChannel(name string, bus *bus.MessageBus, allowFrom []string) BaseChannel {
	return BaseChannel{name: name, bus: bus, allowFrom: allowFrom}
}

func (b *BaseChannel) Name() string { return b.name }

func (b *BaseChannel) IsRunning() bool { return b.running.Load() }

func (b *BaseChannel) setRunning(v bool) { b.running.Store(v) }

func (b *BaseChannel) IsAllowed(senderID string) bool {
	if len(b.allowFrom) == 0 {
		return true
	}
	senderID = strings.TrimSpace(senderID)
	for _, allow := range b.allowFrom {
		if senderID == allow {
			return true
		}
	}
	if strings.Contains(senderID, "|") {
		parts := strings.Split(senderID, "|")
		for _, part := range parts {
			part = strings.TrimSpace(part)
			for _, allow := range b.allowFrom {
				if part != "" && part == allow {
					return true
				}
			}
		}
	}
	return false
}

func (b *BaseChannel) HandleMessage(ctx context.Context, senderID, chatID, content string, media []string, metadata map[string]any) error {
	if !b.IsAllowed(senderID) {
		return nil
	}
	msg := bus.InboundMessage{
		Channel:   b.name,
		SenderID:  senderID,
		ChatID:    chatID,
		Content:   content,
		Media:     media,
		Metadata:  metadata,
		Timestamp: time.Now(),
	}
	return b.bus.PublishInbound(ctx, msg)
}
