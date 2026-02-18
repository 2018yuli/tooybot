package tools

type SubagentSpawner interface {
	Spawn(task, label, originChannel, originChatID string) (string, error)
}

type SpawnTool struct {
	manager       SubagentSpawner
	originChannel string
	originChatID  string
}

func NewSpawnTool(manager SubagentSpawner) *SpawnTool {
	return &SpawnTool{manager: manager, originChannel: "cli", originChatID: "direct"}
}

func (t *SpawnTool) Name() string { return "spawn" }
func (t *SpawnTool) Description() string {
	return "Spawn a subagent to handle a task in the background."
}
func (t *SpawnTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"task": map[string]any{
				"type":        "string",
				"description": "The task for the subagent to complete",
			},
			"label": map[string]any{
				"type":        "string",
				"description": "Optional short label for the task",
			},
		},
		"required": []any{"task"},
	}
}

func (t *SpawnTool) SetContext(channel, chatID string) {
	t.originChannel = channel
	t.originChatID = chatID
}

func (t *SpawnTool) Execute(params map[string]any) (string, error) {
	task, _ := params["task"].(string)
	label, _ := params["label"].(string)
	if task == "" {
		return "Error: task is required", nil
	}
	if t.manager == nil {
		return "Error: spawn manager not configured", nil
	}
	return t.manager.Spawn(task, label, t.originChannel, t.originChatID)
}
