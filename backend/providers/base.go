package providers

import "context"

type ToolCallRequest struct {
    ID        string         `json:"id"`
    Name      string         `json:"name"`
    Arguments map[string]any `json:"arguments"`
}

type LLMResponse struct {
    Content      string           `json:"content"`
    ToolCalls    []ToolCallRequest `json:"tool_calls"`
    FinishReason string           `json:"finish_reason"`
    Usage        map[string]int   `json:"usage"`
}

func (r LLMResponse) HasToolCalls() bool {
    return len(r.ToolCalls) > 0
}

type LLMProvider interface {
    Chat(
        ctx context.Context,
        messages []map[string]any,
        tools []map[string]any,
        model string,
        maxTokens int,
        temperature float64,
    ) (*LLMResponse, error)

    DefaultModel() string
}
