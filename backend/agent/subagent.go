package agent

import (
	"context"
	"fmt"
	"sync"
	"time"

	"toybot/agent/tools"
	"toybot/bus"
	"toybot/config"
	"toybot/providers"
)

type SubagentManager struct {
	provider     providers.LLMProvider
	workspace    string
	bus          *bus.MessageBus
	model        string
	execConfig   config.ExecToolConfig
	webSearchKey string
	webSearchMax int

	mu    sync.Mutex
	tasks map[string]context.CancelFunc
}

func NewSubagentManager(provider providers.LLMProvider, workspace string, bus *bus.MessageBus, model string, execConfig config.ExecToolConfig, webSearchKey string, webSearchMax int) *SubagentManager {
	if model == "" && provider != nil {
		model = provider.DefaultModel()
	}
	return &SubagentManager{
		provider:     provider,
		workspace:    workspace,
		bus:          bus,
		model:        model,
		execConfig:   execConfig,
		webSearchKey: webSearchKey,
		webSearchMax: webSearchMax,
		tasks:        make(map[string]context.CancelFunc),
	}
}

func (m *SubagentManager) Spawn(task, label, originChannel, originChatID string) (string, error) {
	if label == "" {
		if len(task) > 30 {
			label = task[:30] + "..."
		} else {
			label = task
		}
	}
	id := randID()
	ctx, cancel := context.WithCancel(context.Background())

	m.mu.Lock()
	m.tasks[id] = cancel
	m.mu.Unlock()

	go func() {
		defer func() {
			m.mu.Lock()
			delete(m.tasks, id)
			m.mu.Unlock()
		}()
		m.runSubagent(ctx, id, task, label, originChannel, originChatID)
	}()

	return fmt.Sprintf("Subagent [%s] started (id: %s). I'll notify you when it completes.", label, id), nil
}

func (m *SubagentManager) runSubagent(ctx context.Context, id, task, label, originChannel, originChatID string) {
	toolsReg := tools.NewRegistry()
	toolsReg.Register(&tools.ReadFileTool{})
	toolsReg.Register(&tools.WriteFileTool{})
	toolsReg.Register(&tools.ListDirTool{})
	toolsReg.Register(tools.NewExecTool(time.Duration(m.execConfig.Timeout)*time.Second, m.workspace, m.execConfig.RestrictToWorkspace))
	toolsReg.Register(&tools.WebSearchTool{APIKey: m.webSearchKey, MaxResults: m.webSearchMax})
	toolsReg.Register(&tools.WebFetchTool{})

	systemPrompt := m.buildSubagentPrompt(task)
	messages := []map[string]any{
		{"role": "system", "content": systemPrompt},
		{"role": "user", "content": task},
	}

	maxIterations := 15
	final := ""

	for i := 0; i < maxIterations; i++ {
		if m.provider == nil {
			final = "No provider configured."
			break
		}
		resp, err := m.provider.Chat(ctx, messages, toolsReg.Definitions(), m.model, 4096, 0.7)
		if err != nil {
			final = "Error calling LLM: " + err.Error()
			break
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
			messages = append(messages, map[string]any{"role": "assistant", "content": resp.Content, "tool_calls": toolCalls})
			for _, tc := range resp.ToolCalls {
				result, _ := toolsReg.Execute(tc.Name, tc.Arguments)
				messages = append(messages, map[string]any{
					"role":         "tool",
					"tool_call_id": tc.ID,
					"name":         tc.Name,
					"content":      result,
				})
			}
		} else {
			final = resp.Content
			break
		}
	}

	if final == "" {
		final = "Task completed but no final response was generated."
	}

	m.announceResult(id, label, task, final, originChannel, originChatID)
}

func (m *SubagentManager) announceResult(id, label, task, result, originChannel, originChatID string) {
	content := fmt.Sprintf("[Subagent '%s' completed]\n\nTask: %s\n\nResult:\n%s\n\nSummarize this naturally for the user. Keep it brief (1-2 sentences). Do not mention technical details like \"subagent\" or task IDs.", label, task, result)
	msg := bus.InboundMessage{
		Channel:   "system",
		SenderID:  "subagent",
		ChatID:    originChannel + ":" + originChatID,
		Content:   content,
		Timestamp: time.Now(),
	}
	_ = m.bus.PublishInbound(context.Background(), msg)
}

func (m *SubagentManager) buildSubagentPrompt(task string) string {
	return fmt.Sprintf("# Subagent\n\nYou are a subagent spawned by the main agent to complete a specific task.\n\n## Your Task\n%s\n\n## Rules\n1. Stay focused - complete only the assigned task, nothing else\n2. Your final response will be reported back to the main agent\n3. Do not initiate conversations or take on side tasks\n4. Be concise but informative in your findings\n\n## What You Can Do\n- Read and write files in the workspace\n- Execute shell commands\n- Search the web and fetch web pages\n- Complete the task thoroughly\n\n## What You Cannot Do\n- Send messages directly to users\n- Spawn other subagents\n- Access the main agent's conversation history\n\n## Workspace\nYour workspace is at: %s\n\nWhen you have completed the task, provide a clear summary of your findings or actions.", task, m.workspace)
}

func (m *SubagentManager) RunningCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.tasks)
}
