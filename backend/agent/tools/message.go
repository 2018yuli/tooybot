package tools

import (
    "context"

    "toybot/bus"
)

type SendFunc func(context.Context, bus.OutboundMessage) error

type MessageTool struct {
    send     SendFunc
    channel  string
    chatID   string
}

func NewMessageTool(send SendFunc) *MessageTool {
    return &MessageTool{send: send}
}

func (t *MessageTool) Name() string { return "message" }
func (t *MessageTool) Description() string { return "Send a message to the user. Use this when you want to communicate something." }
func (t *MessageTool) Parameters() map[string]any {
    return map[string]any{
        "type": "object",
        "properties": map[string]any{
            "content": map[string]any{
                "type":        "string",
                "description": "The message content to send",
            },
            "channel": map[string]any{
                "type":        "string",
                "description": "Optional: target channel",
            },
            "chat_id": map[string]any{
                "type":        "string",
                "description": "Optional: target chat/user ID",
            },
        },
        "required": []any{"content"},
    }
}

func (t *MessageTool) SetContext(channel, chatID string) {
    t.channel = channel
    t.chatID = chatID
}

func (t *MessageTool) SetSend(send SendFunc) {
    t.send = send
}

func (t *MessageTool) Execute(params map[string]any) (string, error) {
    content, _ := params["content"].(string)
    if content == "" {
        return "Error: content is required", nil
    }
    channel, _ := params["channel"].(string)
    chatID, _ := params["chat_id"].(string)
    if channel == "" {
        channel = t.channel
    }
    if chatID == "" {
        chatID = t.chatID
    }
    if channel == "" || chatID == "" {
        return "Error: no target channel/chat specified", nil
    }
    if t.send == nil {
        return "Error: message sending not configured", nil
    }

    msg := bus.OutboundMessage{Channel: channel, ChatID: chatID, Content: content}
    if err := t.send(context.Background(), msg); err != nil {
        return "Error sending message", nil
    }
    return "Message sent", nil
}
