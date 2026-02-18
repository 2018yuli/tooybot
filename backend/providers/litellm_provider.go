package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const (
	ProviderUnknown     = "unknown"
	ProviderOpenRouter  = "openrouter"
	ProviderAnthropic   = "anthropic"
	ProviderOpenAI      = "openai"
	ProviderDeepSeek    = "deepseek"
	ProviderGroq        = "groq"
	ProviderZhipu       = "zhipu"
	ProviderGemini      = "gemini"
	ProviderVLLM        = "vllm"
	ProviderBedrock     = "bedrock"
	ProviderSiliconFlow = "siliconflow"
)

var providerDefaultBase = map[string]string{
	ProviderOpenRouter:  "https://openrouter.ai/api/v1",
	ProviderOpenAI:      "https://api.openai.com/v1",
	ProviderGroq:        "https://api.groq.com/openai/v1",
	ProviderDeepSeek:    "https://api.deepseek.com/v1",
	ProviderSiliconFlow: "https://api.siliconflow.cn/v1",
}

type LiteLLMProvider struct {
	APIKey           string
	APIBase          string
	DefaultModelName string
	Provider         string
}

func NewLiteLLMProvider(providerName, apiKey, apiBase, defaultModel string) *LiteLLMProvider {
	if defaultModel == "" {
		defaultModel = "anthropic/claude-opus-4-5"
	}
	p := &LiteLLMProvider{
		APIKey:           apiKey,
		APIBase:          apiBase,
		DefaultModelName: defaultModel,
		Provider:         normalizeProviderName(providerName),
	}
	if p.Provider == "" {
		p.Provider = detectProvider(apiKey, apiBase, defaultModel)
	}
	return p
}

type chatRequest struct {
	Model       string           `json:"model"`
	Messages    []map[string]any `json:"messages"`
	Tools       []map[string]any `json:"tools,omitempty"`
	ToolChoice  string           `json:"tool_choice,omitempty"`
	MaxTokens   int              `json:"max_tokens,omitempty"`
	Temperature float64          `json:"temperature,omitempty"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content   string `json:"content"`
			ToolCalls []struct {
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Code    any    `json:"code"`
	} `json:"error"`
}

func (p *LiteLLMProvider) DefaultModel() string {
	return p.DefaultModelName
}

func (p *LiteLLMProvider) Chat(
	ctx context.Context,
	messages []map[string]any,
	tools []map[string]any,
	model string,
	maxTokens int,
	temperature float64,
) (*LLMResponse, error) {
	if model == "" {
		model = p.DefaultModelName
	}
	normalizedModel := p.normalizeModel(model)

	if p.APIKey == "" && !isBedrockModel(normalizedModel) {
		return nil, errors.New("API key not configured")
	}
	if maxTokens <= 0 {
		maxTokens = 4096
	}

	apiBase, err := p.resolveBase(normalizedModel)
	if err != nil {
		return nil, err
	}

	reqBody := chatRequest{
		Model:       normalizedModel,
		Messages:    messages,
		MaxTokens:   maxTokens,
		Temperature: temperature,
	}
	if len(tools) > 0 {
		reqBody.Tools = tools
		reqBody.ToolChoice = "auto"
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, err
	}

	endpoint := buildEndpoint(apiBase)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	if p.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.APIKey)
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	var parsed chatResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("invalid response: %w", err)
	}

	if parsed.Error != nil && parsed.Error.Message != "" {
		return nil, errors.New(parsed.Error.Message)
	}

	if len(parsed.Choices) == 0 {
		return nil, errors.New("no choices returned")
	}

	choice := parsed.Choices[0]
	toolCalls := []ToolCallRequest{}
	for _, tc := range choice.Message.ToolCalls {
		args := map[string]any{}
		if len(tc.Function.Arguments) > 0 {
			if err := json.Unmarshal(tc.Function.Arguments, &args); err != nil {
				// Some providers return JSON-encoded strings for tool args; try to unwrap once.
				var encoded string
				if err := json.Unmarshal(tc.Function.Arguments, &encoded); err == nil && encoded != "" {
					if err := json.Unmarshal([]byte(encoded), &args); err != nil {
						args = map[string]any{"raw": encoded}
					}
				} else {
					args = map[string]any{"raw": string(tc.Function.Arguments)}
				}
			}
		}
		toolCalls = append(toolCalls, ToolCallRequest{
			ID:        tc.ID,
			Name:      tc.Function.Name,
			Arguments: args,
		})
	}

	usage := map[string]int{}
	if parsed.Usage.TotalTokens > 0 {
		usage["prompt_tokens"] = parsed.Usage.PromptTokens
		usage["completion_tokens"] = parsed.Usage.CompletionTokens
		usage["total_tokens"] = parsed.Usage.TotalTokens
	}

	return &LLMResponse{
		Content:      stripThinkTags(choice.Message.Content),
		ToolCalls:    toolCalls,
		FinishReason: choice.FinishReason,
		Usage:        usage,
	}, nil
}

var thinkBlockRegex = regexp.MustCompile(`(?is)<think>.*?</think>`)
var thinkOpenRegex = regexp.MustCompile(`(?is)<think>.*$`)

func stripThinkTags(content string) string {
	cleaned := thinkBlockRegex.ReplaceAllString(content, "")
	cleaned = thinkOpenRegex.ReplaceAllString(cleaned, "")
	return strings.TrimSpace(cleaned)
}

func (p *LiteLLMProvider) normalizeModel(model string) string {
	out := model
	if out == "" {
		out = p.DefaultModelName
	}

	if p.isOpenRouter(out) && !strings.HasPrefix(out, "openrouter/") {
		out = "openrouter/" + out
	}

	lower := strings.ToLower(out)
	if (strings.Contains(lower, "glm") || strings.Contains(lower, "zhipu") || strings.Contains(lower, "zai")) &&
		!strings.HasPrefix(out, "zhipu/") && !strings.HasPrefix(out, "zai/") && !strings.HasPrefix(out, "openrouter/") {
		out = "zai/" + out
	}

	if p.isVLLM() && !strings.HasPrefix(out, "hosted_vllm/") {
		out = "hosted_vllm/" + out
	}

	lower = strings.ToLower(out)
	if strings.Contains(lower, "gemini") && !strings.HasPrefix(out, "gemini/") && !strings.HasPrefix(out, "openrouter/") {
		out = "gemini/" + out
	}

	return out
}

func (p *LiteLLMProvider) resolveBase(model string) (string, error) {
	if p.APIBase != "" {
		return p.APIBase, nil
	}
	if p.isOpenRouter(model) {
		return providerDefaultBase[ProviderOpenRouter], nil
	}

	if base, ok := providerDefaultBase[p.Provider]; ok {
		return base, nil
	}

	switch p.Provider {
	case ProviderAnthropic, ProviderGemini, ProviderZhipu, ProviderVLLM, ProviderBedrock:
		return "", fmt.Errorf("api_base is required for provider %s", p.Provider)
	default:
		return "", fmt.Errorf("api_base not configured")
	}
}

func (p *LiteLLMProvider) isOpenRouter(model string) bool {
	if p.Provider == ProviderOpenRouter {
		return true
	}
	if strings.HasPrefix(strings.ToLower(model), "openrouter/") {
		return true
	}
	if strings.HasPrefix(p.APIKey, "sk-or-") {
		return true
	}
	if strings.Contains(strings.ToLower(p.APIBase), "openrouter") {
		return true
	}
	return false
}

func (p *LiteLLMProvider) isVLLM() bool {
	return p.Provider == ProviderVLLM
}

func buildEndpoint(apiBase string) string {
	base := strings.TrimRight(apiBase, "/")
	if strings.HasSuffix(base, "/v1") {
		return base + "/chat/completions"
	}
	if strings.HasSuffix(base, "/v1/chat/completions") {
		return base
	}
	return base + "/v1/chat/completions"
}

func normalizeProviderName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func detectProvider(apiKey, apiBase, model string) string {
	lowerModel := strings.ToLower(model)
	if strings.HasPrefix(lowerModel, "bedrock/") {
		return ProviderBedrock
	}
	if strings.HasPrefix(lowerModel, "openrouter/") || strings.HasPrefix(apiKey, "sk-or-") || strings.Contains(strings.ToLower(apiBase), "openrouter") {
		return ProviderOpenRouter
	}
	if apiBase != "" {
		return ProviderVLLM
	}
	if strings.Contains(lowerModel, "anthropic") {
		return ProviderAnthropic
	}
	if strings.Contains(lowerModel, "deepseek") {
		return ProviderDeepSeek
	}
	if strings.Contains(lowerModel, "groq") {
		return ProviderGroq
	}
	if strings.Contains(strings.ToLower(apiBase), "siliconflow") {
		return ProviderSiliconFlow
	}
	if strings.Contains(lowerModel, "zhipu") || strings.Contains(lowerModel, "glm") || strings.Contains(lowerModel, "zai") {
		return ProviderZhipu
	}
	if strings.Contains(lowerModel, "gemini") {
		return ProviderGemini
	}
	if strings.Contains(lowerModel, "openai") || strings.Contains(lowerModel, "gpt") || strings.HasPrefix(apiKey, "sk-") {
		return ProviderOpenAI
	}
	return ProviderUnknown
}

func isBedrockModel(model string) bool {
	return strings.HasPrefix(strings.ToLower(model), "bedrock/")
}
