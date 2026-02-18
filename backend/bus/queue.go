package bus

import (
    "context"
    "sync"
)

type OutboundHandler func(context.Context, OutboundMessage) error

type MessageBus struct {
    inbound  chan InboundMessage
    outbound chan OutboundMessage

    mu           sync.RWMutex
    subscribers  map[string][]OutboundHandler
    running      bool
}

func NewMessageBus() *MessageBus {
    return &MessageBus{
        inbound:     make(chan InboundMessage, 100),
        outbound:    make(chan OutboundMessage, 100),
        subscribers: make(map[string][]OutboundHandler),
    }
}

func (b *MessageBus) PublishInbound(ctx context.Context, msg InboundMessage) error {
    select {
    case b.inbound <- msg:
        return nil
    case <-ctx.Done():
        return ctx.Err()
    }
}

func (b *MessageBus) ConsumeInbound(ctx context.Context) (InboundMessage, error) {
    select {
    case msg := <-b.inbound:
        return msg, nil
    case <-ctx.Done():
        return InboundMessage{}, ctx.Err()
    }
}

func (b *MessageBus) PublishOutbound(ctx context.Context, msg OutboundMessage) error {
    select {
    case b.outbound <- msg:
        return nil
    case <-ctx.Done():
        return ctx.Err()
    }
}

func (b *MessageBus) ConsumeOutbound(ctx context.Context) (OutboundMessage, error) {
    select {
    case msg := <-b.outbound:
        return msg, nil
    case <-ctx.Done():
        return OutboundMessage{}, ctx.Err()
    }
}

func (b *MessageBus) SubscribeOutbound(channel string, handler OutboundHandler) {
    b.mu.Lock()
    defer b.mu.Unlock()
    b.subscribers[channel] = append(b.subscribers[channel], handler)
}

func (b *MessageBus) DispatchOutbound(ctx context.Context) {
    b.running = true
    for b.running {
        select {
        case msg := <-b.outbound:
            b.mu.RLock()
            handlers := append([]OutboundHandler{}, b.subscribers[msg.Channel]...)
            b.mu.RUnlock()
            for _, handler := range handlers {
                _ = handler(ctx, msg)
            }
        case <-ctx.Done():
            b.running = false
            return
        }
    }
}

func (b *MessageBus) Stop() {
    b.running = false
}

func (b *MessageBus) InboundSize() int {
    return len(b.inbound)
}

func (b *MessageBus) OutboundSize() int {
    return len(b.outbound)
}
