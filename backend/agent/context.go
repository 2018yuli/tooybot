package agent

import (
	"encoding/base64"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type ContextBuilder struct {
	Workspace string
	Memory    *MemoryStore
	Skills    *SkillsLoader
}

var BootstrapFiles = []string{"AGENTS.md", "SOUL.md", "USER.md", "TOOLS.md", "IDENTITY.md"}

func NewContextBuilder(workspace string) *ContextBuilder {
	return &ContextBuilder{
		Workspace: workspace,
		Memory:    NewMemoryStore(workspace),
		Skills:    NewSkillsLoader(workspace, ""),
	}
}

func (c *ContextBuilder) BuildSystemPrompt(skillNames []string) string {
	parts := []string{}
	parts = append(parts, c.getIdentity())

	if bootstrap := c.loadBootstrapFiles(); bootstrap != "" {
		parts = append(parts, bootstrap)
	}

	if mem := c.Memory.GetMemoryContext(); mem != "" {
		parts = append(parts, "# Memory\n\n"+mem)
	}

	alwaysSkills := c.Skills.GetAlwaysSkills()
	if len(alwaysSkills) > 0 {
		content := c.Skills.LoadSkillsForContext(alwaysSkills)
		if content != "" {
			parts = append(parts, "# Active Skills\n\n"+content)
		}
	}

	if summary := c.Skills.BuildSkillsSummary(); summary != "" {
		parts = append(parts, "# Skills\n\nThe following skills extend your capabilities. To use a skill, read its SKILL.md file using the read_file tool.\nSkills with available=\"false\" need dependencies installed first.\n\n"+summary)
	}

	if len(skillNames) > 0 {
		if content := c.Skills.LoadSkillsForContext(skillNames); content != "" {
			parts = append(parts, "# Requested Skills\n\n"+content)
		}
	}

	return strings.Join(parts, "\n\n---\n\n")
}

func (c *ContextBuilder) getIdentity() string {
	now := time.Now().Format("2006-01-02 15:04 (Monday)")
	ws := c.Workspace
	return fmt.Sprintf("# toybot\n\nYou are toybot, a helpful AI assistant. You have access to tools that allow you to:\n- Read, write, and edit files\n- Execute shell commands\n- Search the web and fetch web pages\n- Send messages to users on chat channels\n- Spawn subagents for complex background tasks\n\n## Current Time\n%s\n\n## Workspace\nYour workspace is at: %s\n- Memory files: %s/memory/MEMORY.md\n- Daily notes: %s/memory/YYYY-MM-DD.md\n- Custom skills: %s/skills/{skill-name}/SKILL.md\n\nIMPORTANT: When responding to direct questions or conversations, reply directly with your text response.\nOnly use the 'message' tool when you need to send a message to a specific chat channel (like WhatsApp).\nFor normal conversation, just respond with text - do not call the message tool.\n\nAlways be helpful, accurate, and concise. When using tools, explain what you're doing.\nWhen remembering something, write to %s/memory/MEMORY.md", now, ws, ws, ws, ws, ws)
}

func (c *ContextBuilder) loadBootstrapFiles() string {
	parts := []string{}
	for _, filename := range BootstrapFiles {
		path := filepath.Join(c.Workspace, filename)
		if data, err := os.ReadFile(path); err == nil {
			parts = append(parts, fmt.Sprintf("## %s\n\n%s", filename, string(data)))
		}
	}
	return strings.Join(parts, "\n\n")
}

func (c *ContextBuilder) BuildMessages(history []map[string]any, currentMessage string, skillNames []string, media []string, channel string, chatID string) []map[string]any {
	messages := []map[string]any{}
	systemPrompt := c.BuildSystemPrompt(skillNames)
	if channel != "" && chatID != "" {
		systemPrompt += fmt.Sprintf("\n\n## Current Session\nChannel: %s\nChat ID: %s", channel, chatID)
	}
	messages = append(messages, map[string]any{"role": "system", "content": systemPrompt})
	messages = append(messages, history...)

	userContent := c.buildUserContent(currentMessage, media)
	messages = append(messages, map[string]any{"role": "user", "content": userContent})

	return messages
}

func (c *ContextBuilder) buildUserContent(text string, media []string) any {
	if len(media) == 0 {
		return text
	}
	items := []map[string]any{}
	for _, path := range media {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		mimeType := mime.TypeByExtension(filepath.Ext(path))
		if mimeType == "" {
			mimeType = http.DetectContentType(data)
		}
		if !strings.HasPrefix(mimeType, "image/") {
			continue
		}
		b64 := base64.StdEncoding.EncodeToString(data)
		items = append(items, map[string]any{
			"type": "image_url",
			"image_url": map[string]any{
				"url": fmt.Sprintf("data:%s;base64,%s", mimeType, b64),
			},
		})
	}
	if len(items) == 0 {
		return text
	}
	items = append(items, map[string]any{"type": "text", "text": text})
	return items
}

func (c *ContextBuilder) AddToolResult(messages []map[string]any, toolCallID, toolName, result string) []map[string]any {
	messages = append(messages, map[string]any{
		"role":         "tool",
		"tool_call_id": toolCallID,
		"name":         toolName,
		"content":      result,
	})
	return messages
}

func (c *ContextBuilder) AddAssistantMessage(messages []map[string]any, content string, toolCalls []map[string]any) []map[string]any {
	msg := map[string]any{"role": "assistant", "content": content}
	if len(toolCalls) > 0 {
		msg["tool_calls"] = toolCalls
	}
	messages = append(messages, msg)
	return messages
}
