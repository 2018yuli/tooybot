package channels

import (
    "context"

    "toybot/bus"
    "toybot/config"
)

type WhatsAppChannel struct {
    BaseChannel
    Config config.WhatsAppConfig
}

func NewWhatsAppChannel(cfg config.WhatsAppConfig, bus *bus.MessageBus) *WhatsAppChannel {
    base := NewBaseChannel("whatsapp", bus, cfg.AllowFrom)
    return &WhatsAppChannel{BaseChannel: base, Config: cfg}
}

func (c *WhatsAppChannel) Start(ctx context.Context) error {
    c.setRunning(true)
    <-ctx.Done()
    c.setRunning(false)
    return nil
}

func (c *WhatsAppChannel) Stop() error {
    c.setRunning(false)
    return nil
}

func (c *WhatsAppChannel) Send(ctx context.Context, msg bus.OutboundMessage) error {
    // TODO: integrate with WhatsApp bridge
    return nil
}
