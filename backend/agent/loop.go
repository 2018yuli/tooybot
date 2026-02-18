package agent

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"toybot/agent/tools"
	"toybot/bus"
	"toybot/config"
	"toybot/cron"
	"toybot/providers"
	"toybot/session"
	"toybot/utils"
)

type AgentLoop struct {
	Bus           *bus.MessageBus
	Provider      providers.LLMProvider
	Workspace     string
	Model         string
	MaxIterations int
	ExecConfig    config.ExecToolConfig
	WebSearchKey  string
	WebSearchMax  int
	CronService   *cron.CronService

	Context   *ContextBuilder
	Sessions  *session.SessionManager
	Tools     *tools.Registry
	Subagents *SubagentManager

	running bool
}

func NewAgentLoop(bus *bus.MessageBus, provider providers.LLMProvider, workspace string, model string, maxIterations int, execConfig config.ExecToolConfig, webSearchKey string, webSearchMax int, cronService *cron.CronService) (*AgentLoop, error) {
	if provider != nil && model == "" {
		model = provider.DefaultModel()
	}
	if maxIterations <= 0 {
		maxIterations = 20
	}
	sessions, err := session.NewSessionManager(workspace)
	if err != nil {
		return nil, err
	}
	loop := &AgentLoop{
		Bus:           bus,
		Provider:      provider,
		Workspace:     workspace,
		Model:         model,
		MaxIterations: maxIterations,
		ExecConfig:    execConfig,
		WebSearchKey:  webSearchKey,
		WebSearchMax:  webSearchMax,
		CronService:   cronService,
		Context:       NewContextBuilder(workspace),
		Sessions:      sessions,
		Tools:         tools.NewRegistry(),
	}
	loop.Subagents = NewSubagentManager(provider, workspace, bus, model, execConfig, webSearchKey, webSearchMax)
	loop.registerDefaultTools()
	return loop, nil
}

func (a *AgentLoop) registerDefaultTools() {
	a.Tools.Register(&tools.ReadFileTool{})
	a.Tools.Register(&tools.WriteFileTool{})
	a.Tools.Register(&tools.EditFileTool{})
	a.Tools.Register(&tools.ListDirTool{})

	a.Tools.Register(tools.NewExecTool(time.Duration(a.ExecConfig.Timeout)*time.Second, a.Workspace, a.ExecConfig.RestrictToWorkspace))
	a.Tools.Register(&tools.WebSearchTool{APIKey: a.WebSearchKey, MaxResults: a.WebSearchMax})
	a.Tools.Register(&tools.WebFetchTool{})

	msgTool := tools.NewMessageTool(func(ctx context.Context, msg bus.OutboundMessage) error {
		return a.Bus.PublishOutbound(ctx, msg)
	})
	a.Tools.Register(msgTool)

	spawnTool := tools.NewSpawnTool(a.Subagents)
	a.Tools.Register(spawnTool)

	if a.CronService != nil {
		a.Tools.Register(tools.NewCronTool(a.CronService))
	}
}

func (a *AgentLoop) Run(ctx context.Context) error {
	a.running = true
	for a.running {
		msg, err := a.Bus.ConsumeInbound(ctx)
		if err != nil {
			return err
		}
		resp, err := a.processMessage(ctx, msg)
		if err != nil {
			_ = a.Bus.PublishOutbound(ctx, bus.OutboundMessage{
				Channel: msg.Channel,
				ChatID:  msg.ChatID,
				Content: fmt.Sprintf("Sorry, I encountered an error: %s", err.Error()),
			})
			continue
		}
		if resp != nil {
			_ = a.Bus.PublishOutbound(ctx, *resp)
		}
	}
	return nil
}

func (a *AgentLoop) Stop() {
	a.running = false
}

func (a *AgentLoop) processMessage(ctx context.Context, msg bus.InboundMessage) (*bus.OutboundMessage, error) {
	if msg.Channel == "system" {
		return a.processSystemMessage(ctx, msg)
	}

	log.Printf("Agent: processing message channel=%s chat=%s content=%s", msg.Channel, msg.ChatID, utils.TruncateString(msg.Content, 200, "..."))

	if isNewSessionCommand(msg.Content) {
		_ = a.Sessions.Delete(msg.SessionKey())
		return &bus.OutboundMessage{
			Channel: msg.Channel,
			ChatID:  msg.ChatID,
			Content: "Session cleared. Start a new conversation anytime.",
		}, nil
	}

	session := a.Sessions.GetOrCreate(msg.SessionKey())

	if tool := a.Tools.Get("message"); tool != nil {
		if t, ok := tool.(*tools.MessageTool); ok {
			t.SetContext(msg.Channel, msg.ChatID)
		}
	}
	if tool := a.Tools.Get("spawn"); tool != nil {
		if t, ok := tool.(*tools.SpawnTool); ok {
			t.SetContext(msg.Channel, msg.ChatID)
		}
	}
	if tool := a.Tools.Get("cron"); tool != nil {
		if t, ok := tool.(*tools.CronTool); ok {
			t.SetContext(msg.Channel, msg.ChatID)
		}
	}

	messages := a.Context.BuildMessages(session.GetHistory(50), msg.Content, nil, msg.Media, msg.Channel, msg.ChatID)

	final := ""
	for i := 0; i < a.MaxIterations; i++ {
		if a.Provider == nil {
			final = "No provider configured."
			break
		}
		resp, err := a.Provider.Chat(ctx, messages, a.Tools.Definitions(), a.Model, 4096, 0.7)
		if err != nil {
			return nil, err
		}
		if resp.HasToolCalls() {
			toolCalls := []map[string]any{}
			for _, tc := range resp.ToolCalls {
				toolCalls = append(toolCalls, map[string]any{
					"id":   tc.ID,
					"type": "function",
					"function": map[string]any{
						"name":      tc.Name,
						"arguments": mustJSON(tc.Arguments),
					},
				})
			}
			messages = a.Context.AddAssistantMessage(messages, resp.Content, toolCalls)
			for _, tc := range resp.ToolCalls {
				log.Printf("Agent: executing tool=%s args=%s", tc.Name, utils.TruncateString(mustJSON(tc.Arguments), 200, "..."))
				result, _ := a.Tools.Execute(tc.Name, tc.Arguments)
				messages = a.Context.AddToolResult(messages, tc.ID, tc.Name, result)
			}
		} else {
			final = resp.Content
			break
		}
	}

	if final == "" {
		final = "I've completed processing but have no response to give."
	}

	session.AddMessage("user", msg.Content, nil)
	session.AddMessage("assistant", final, nil)
	_ = a.Sessions.Save(session)

	return &bus.OutboundMessage{
		Channel: msg.Channel,
		ChatID:  msg.ChatID,
		Content: final,
	}, nil
}

func isNewSessionCommand(content string) bool {
	text := strings.TrimSpace(content)
	if text == "" {
		return false
	}
	if strings.HasPrefix(text, "/new") {
		return true
	}
	for _, tok := range strings.Fields(text) {
		if tok == "/new" {
			return true
		}
	}
	return false
}

func (a *AgentLoop) processSystemMessage(ctx context.Context, msg bus.InboundMessage) (*bus.OutboundMessage, error) {
	originChannel := "cli"
	originChatID := msg.ChatID
	if parts := strings.SplitN(msg.ChatID, ":", 2); len(parts) == 2 {
		originChannel = parts[0]
		originChatID = parts[1]
	}

	log.Printf("Agent: processing system message origin_channel=%s origin_chat=%s content=%s", originChannel, originChatID, utils.TruncateString(msg.Content, 200, "..."))

	sessionKey := originChannel + ":" + originChatID
	session := a.Sessions.GetOrCreate(sessionKey)

	if tool := a.Tools.Get("message"); tool != nil {
		if t, ok := tool.(*tools.MessageTool); ok {
			t.SetContext(originChannel, originChatID)
		}
	}
	if tool := a.Tools.Get("spawn"); tool != nil {
		if t, ok := tool.(*tools.SpawnTool); ok {
			t.SetContext(originChannel, originChatID)
		}
	}
	if tool := a.Tools.Get("cron"); tool != nil {
		if t, ok := tool.(*tools.CronTool); ok {
			t.SetContext(originChannel, originChatID)
		}
	}

	messages := a.Context.BuildMessages(session.GetHistory(50), msg.Content, nil, nil, originChannel, originChatID)

	final := ""
	for i := 0; i < a.MaxIterations; i++ {
		if a.Provider == nil {
			final = "No provider configured."
			break
		}
		resp, err := a.Provider.Chat(ctx, messages, a.Tools.Definitions(), a.Model, 4096, 0.7)
		if err != nil {
			return nil, err
		}
		if resp.HasToolCalls() {
			toolCalls := []map[string]any{}
			for _, tc := range resp.ToolCalls {
				toolCalls = append(toolCalls, map[string]any{
					"id":   tc.ID,
					"type": "function",
					"function": map[string]any{
						"name":      tc.Name,
						"arguments": mustJSON(tc.Arguments),
					},
				})
			}
			messages = a.Context.AddAssistantMessage(messages, resp.Content, toolCalls)
			for _, tc := range resp.ToolCalls {
				log.Printf("Agent: executing tool=%s args=%s", tc.Name, utils.TruncateString(mustJSON(tc.Arguments), 200, "..."))
				result, _ := a.Tools.Execute(tc.Name, tc.Arguments)
				messages = a.Context.AddToolResult(messages, tc.ID, tc.Name, result)
			}
		} else {
			final = resp.Content
			break
		}
	}

	if final == "" {
		final = "Background task completed."
	}

	session.AddMessage("user", "[System] "+msg.Content, nil)
	session.AddMessage("assistant", final, nil)
	_ = a.Sessions.Save(session)

	return &bus.OutboundMessage{
		Channel: originChannel,
		ChatID:  originChatID,
		Content: final,
	}, nil
}

func (a *AgentLoop) ProcessDirect(ctx context.Context, content, sessionKey, channel, chatID string) (string, error) {
	if sessionKey != "" {
		if ch, id, err := utils.ParseSessionKey(sessionKey); err == nil {
			channel = ch
			chatID = id
		}
	}
	if channel == "" {
		channel = "cli"
	}
	if chatID == "" {
		chatID = "direct"
	}

	msg := bus.InboundMessage{
		Channel:   channel,
		SenderID:  "user",
		ChatID:    chatID,
		Content:   content,
		Timestamp: time.Now(),
	}
	resp, err := a.processMessage(ctx, msg)
	if err != nil {
		return "", err
	}
	if resp == nil {
		return "", nil
	}
	return resp.Content, nil
}
