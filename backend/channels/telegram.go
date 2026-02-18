package channels

import (
    "context"

    "toybot/bus"
    "toybot/config"
)

type TelegramChannel struct {
    BaseChannel
    Config config.TelegramConfig
}

func NewTelegramChannel(cfg config.TelegramConfig, bus *bus.MessageBus) *TelegramChannel {
    base := NewBaseChannel("telegram", bus, cfg.AllowFrom)
    return &TelegramChannel{BaseChannel: base, Config: cfg}
}

func (c *TelegramChannel) Start(ctx context.Context) error {
    c.setRunning(true)
    <-ctx.Done()
    c.setRunning(false)
    return nil
}

func (c *TelegramChannel) Stop() error {
    c.setRunning(false)
    return nil
}

func (c *TelegramChannel) Send(ctx context.Context, msg bus.OutboundMessage) error {
    // TODO: integrate with Telegram API
    return nil
}
