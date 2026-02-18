package tools

import (
	"fmt"
	"os"
	"strings"
	"time"

	"toybot/cron"
	"toybot/utils"
)

type CronTool struct {
	service *cron.CronService
	channel string
	chatID  string
}

func NewCronTool(service *cron.CronService) *CronTool {
	return &CronTool{service: service}
}

func (t *CronTool) Name() string { return "cron" }
func (t *CronTool) Description() string {
	return "Schedule reminders, recurring tasks, and executable jobs. Actions: add, list, remove."
}
func (t *CronTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action": map[string]any{
				"type": "string",
				"enum": []any{"add", "list", "remove"},
			},
			"message": map[string]any{
				"type": "string",
			},
			"exec_command": map[string]any{
				"type":        "string",
				"description": "Optional: command to execute for job-style cron entries.",
			},
			"working_dir": map[string]any{
				"type":        "string",
				"description": "Optional working directory for exec/stone jobs.",
			},
			"proxy": map[string]any{
				"type":        "string",
				"description": "Optional proxy URL applied to HTTP(S)_PROXY for exec/stone jobs.",
			},
			"http_proxy": map[string]any{
				"type":        "string",
				"description": "Optional HTTP proxy for exec/stone jobs.",
			},
			"https_proxy": map[string]any{
				"type":        "string",
				"description": "Optional HTTPS proxy for exec/stone jobs.",
			},
			"all_proxy": map[string]any{
				"type":        "string",
				"description": "Optional ALL_PROXY for exec/stone jobs.",
			},
			"no_proxy": map[string]any{
				"type":        "string",
				"description": "Optional NO_PROXY for exec/stone jobs.",
			},
			"timeout_seconds": map[string]any{
				"type":        "integer",
				"description": "Optional timeout for exec/stone jobs (defaults to 120s).",
			},
			"stone_skill": map[string]any{
				"type":        "string",
				"description": "Optional Stone script name (workspace/scripts/<name>.stone) or script path.",
			},
			"stone_bin": map[string]any{
				"type":        "string",
				"description": "Optional custom stone/cli binary path for stone_skill jobs.",
			},
			"name": map[string]any{
				"type": "string",
			},
			"every_seconds": map[string]any{
				"type": "integer",
			},
			"cron_expr": map[string]any{
				"type": "string",
			},
			"at": map[string]any{
				"type": "string",
			},
			"delete_after_run": map[string]any{
				"type": "boolean",
			},
			"direct": map[string]any{
				"type":        "boolean",
				"description": "If true, send message directly without LLM processing.",
			},
			"job_id": map[string]any{
				"type": "string",
			},
		},
		"required": []any{"action"},
	}
}

func (t *CronTool) SetContext(channel, chatID string) {
	t.channel = channel
	t.chatID = chatID
}

func (t *CronTool) Execute(params map[string]any) (string, error) {
	action, _ := params["action"].(string)
	switch action {
	case "add":
		return t.addJob(params)
	case "list":
		return t.listJobs(), nil
	case "remove":
		return t.removeJob(params)
	default:
		return "Unknown action", nil
	}
}

func (t *CronTool) addJob(params map[string]any) (string, error) {
	if t.service == nil {
		return "Error: cron service not configured", nil
	}
	message, _ := params["message"].(string)
	execCommand, _ := params["exec_command"].(string)
	stoneSkill, _ := params["stone_skill"].(string)
	messageMode := strings.TrimSpace(message) != ""
	execMode := strings.TrimSpace(execCommand) != ""
	stoneMode := strings.TrimSpace(stoneSkill) != ""
	if !messageMode && !execMode && !stoneMode {
		return "Error: one of message, exec_command, or stone_skill is required for add", nil
	}
	modeCount := 0
	if messageMode {
		modeCount++
	}
	if execMode {
		modeCount++
	}
	if stoneMode {
		modeCount++
	}
	if modeCount > 1 {
		return "Error: message, exec_command, and stone_skill are mutually exclusive", nil
	}
	name, _ := params["name"].(string)
	if strings.TrimSpace(name) == "" {
		base := message
		if base == "" {
			base = execCommand
		}
		if base == "" {
			base = stoneSkill
		}
		oneLine := strings.Join(strings.Fields(strings.ReplaceAll(base, "\n", " ")), " ")
		if oneLine == "" {
			oneLine = "cron job"
		}
		name = utils.TruncateString(oneLine, 40, "...")
	}
	if t.channel == "" || t.chatID == "" {
		return "Error: no session context (channel/chat_id)", nil
	}
	var schedule cron.CronSchedule
	if v, ok := params["every_seconds"].(float64); ok && v > 0 {
		schedule = cron.CronSchedule{Kind: cron.ScheduleEvery, EveryMS: int64(v * 1000)}
	} else if expr, ok := params["cron_expr"].(string); ok && expr != "" {
		schedule = cron.CronSchedule{Kind: cron.ScheduleCron, Expr: expr}
	} else if atRaw, ok := params["at"].(string); ok && strings.TrimSpace(atRaw) != "" {
		atTime, err := parseAtTime(atRaw)
		if err != nil {
			return "Error: invalid at time", nil
		}
		schedule = cron.CronSchedule{Kind: cron.ScheduleAt, AtMS: atTime.UnixMilli()}
	} else {
		return "Error: either every_seconds, cron_expr, or at is required", nil
	}
	workingDir, _ := params["working_dir"].(string)
	timeoutSeconds := 120
	if v, ok := params["timeout_seconds"].(float64); ok && v > 0 {
		timeoutSeconds = int(v)
	}
	proxyEnv := extractCronProxyEnv(params)

	deleteAfterRun := false
	if v, ok := params["delete_after_run"].(bool); ok {
		deleteAfterRun = v
	} else if schedule.Kind == cron.ScheduleAt {
		deleteAfterRun = true
	}

	direct := false
	if v, ok := params["direct"].(bool); ok {
		direct = v
	} else {
		direct = isReminderMessage(message)
	}

	var job cron.CronJob
	var err error
	if stoneMode {
		stoneBin, _ := params["stone_bin"].(string)
		job, err = t.service.AddStoneScriptJobWithEnv(name, schedule, stoneSkill, nil, stoneBin, workingDir, timeoutSeconds, true, t.channel, t.chatID, deleteAfterRun, proxyEnv)
	} else if execMode {
		job, err = t.service.AddExecJobWithEnv(name, schedule, execCommand, nil, workingDir, timeoutSeconds, true, t.channel, t.chatID, deleteAfterRun, proxyEnv)
	} else if direct {
		job, err = t.service.AddJobWithKind(name, schedule, message, true, t.channel, t.chatID, deleteAfterRun, string(cron.PayloadKindMessage))
	} else {
		job, err = t.service.AddJob(name, schedule, message, true, t.channel, t.chatID, deleteAfterRun)
	}
	if err != nil {
		return fmt.Sprintf("Error: failed to add job: %s", err.Error()), nil
	}
	store := ""
	if t.service != nil {
		store = t.service.StorePath
	}
	if store != "" {
		return fmt.Sprintf("Created job '%s' (id: %s, store: %s)", job.Name, job.ID, store), nil
	}
	return fmt.Sprintf("Created job '%s' (id: %s)", job.Name, job.ID), nil
}

func isReminderMessage(message string) bool {
	msg := strings.ToLower(message)
	// English reminders
	if strings.Contains(msg, "remind me") || strings.Contains(msg, "remember") || strings.Contains(msg, "don't forget") || strings.Contains(msg, "dont forget") {
		return true
	}
	// Chinese reminders
	if strings.Contains(message, "提醒") || strings.Contains(message, "记得") || strings.Contains(message, "别忘") || strings.Contains(message, "不要忘") {
		return true
	}
	return false
}

func extractCronProxyEnv(params map[string]any) map[string]string {
	env := map[string]string{}

	if proxy, _ := params["proxy"].(string); strings.TrimSpace(proxy) != "" {
		addProxyEnvPair(env, "HTTP_PROXY", proxy)
		addProxyEnvPair(env, "HTTPS_PROXY", proxy)
		addProxyEnvPair(env, "http_proxy", proxy)
		addProxyEnvPair(env, "https_proxy", proxy)
	}
	if proxy, _ := params["http_proxy"].(string); strings.TrimSpace(proxy) != "" {
		addProxyEnvPair(env, "HTTP_PROXY", proxy)
		addProxyEnvPair(env, "http_proxy", proxy)
	}
	if proxy, _ := params["https_proxy"].(string); strings.TrimSpace(proxy) != "" {
		addProxyEnvPair(env, "HTTPS_PROXY", proxy)
		addProxyEnvPair(env, "https_proxy", proxy)
	}
	if proxy, _ := params["all_proxy"].(string); strings.TrimSpace(proxy) != "" {
		addProxyEnvPair(env, "ALL_PROXY", proxy)
		addProxyEnvPair(env, "all_proxy", proxy)
	}
	if proxy, _ := params["no_proxy"].(string); strings.TrimSpace(proxy) != "" {
		addProxyEnvPair(env, "NO_PROXY", proxy)
		addProxyEnvPair(env, "no_proxy", proxy)
	}

	// If caller didn't set anything explicitly, persist current process proxy env.
	if len(env) == 0 {
		copyProxyVarIfSet(env, "HTTP_PROXY")
		copyProxyVarIfSet(env, "HTTPS_PROXY")
		copyProxyVarIfSet(env, "ALL_PROXY")
		copyProxyVarIfSet(env, "NO_PROXY")
		copyProxyVarIfSet(env, "http_proxy")
		copyProxyVarIfSet(env, "https_proxy")
		copyProxyVarIfSet(env, "all_proxy")
		copyProxyVarIfSet(env, "no_proxy")
	}

	if len(env) == 0 {
		return nil
	}
	return env
}

func addProxyEnvPair(env map[string]string, key, value string) {
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	if key == "" || value == "" {
		return
	}
	env[key] = value
}

func copyProxyVarIfSet(env map[string]string, key string) {
	val := strings.TrimSpace(os.Getenv(key))
	if val == "" {
		return
	}
	env[key] = val
}

func (t *CronTool) listJobs() string {
	if t.service == nil {
		return "Error: cron service not configured"
	}
	jobs := t.service.ListJobs(false)
	if len(jobs) == 0 {
		return "No scheduled jobs."
	}
	lines := []string{"Scheduled jobs:"}
	for _, job := range jobs {
		status := "enabled"
		if !job.Enabled {
			status = "disabled"
		}
		lines = append(lines, fmt.Sprintf("- %s (id: %s, %s, %s, next: %s)", job.Name, job.ID, job.Schedule.Kind, status, formatNextRun(job.State.NextRunAtMS)))
	}
	return strings.Join(lines, "\n")
}

func parseAtTime(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, fmt.Errorf("empty time")
	}
	layouts := []string{
		time.RFC3339,
		"2006-01-02T15:04:05",
		"2006-01-02T15:04",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04",
	}
	for _, layout := range layouts {
		if t, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported time format")
}

func formatNextRun(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).In(time.Local).Format("2006-01-02 15:04")
}

func (t *CronTool) removeJob(params map[string]any) (string, error) {
	if t.service == nil {
		return "Error: cron service not configured", nil
	}
	jobID, _ := params["job_id"].(string)
	if jobID == "" {
		return "Error: job_id is required for remove", nil
	}
	if t.service.RemoveJob(jobID) {
		return "Removed job " + jobID, nil
	}
	return "Job not found", nil
}
