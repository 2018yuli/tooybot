package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"toybot/agent"
	"toybot/bus"
	"toybot/cron"
)

func handleCronJob(ctx context.Context, job cron.CronJob, agentLoop *agent.AgentLoop, messageBus *bus.MessageBus, workspacePath string) (string, error) {
	kind := strings.TrimSpace(job.Payload.Kind)
	if kind == "" {
		kind = string(cron.PayloadKindAgentTurn)
	}

	switch kind {
	case string(cron.PayloadKindMessage):
		return runCronNoticeJob(ctx, job, messageBus)
	case string(cron.PayloadKindExec):
		out, err := executeCronCommandJob(ctx, workspacePath, job.Payload)
		if dErr := deliverCronExecResult(ctx, messageBus, job, out, err); dErr != nil {
			return out, dErr
		}
		return out, err
	case string(cron.PayloadKindStoneScript):
		out, err := executeCronStoneScriptJob(ctx, workspacePath, job.Payload)
		if dErr := deliverCronExecResult(ctx, messageBus, job, out, err); dErr != nil {
			return out, dErr
		}
		return out, err
	case string(cron.PayloadKindAgentTurn):
		fallthrough
	default:
		if shouldSendCronDirect(job.Payload.Message) {
			return runCronNoticeJob(ctx, job, messageBus)
		}
		if agentLoop == nil {
			return "", fmt.Errorf("agent loop not configured")
		}
		resp, err := agentLoop.ProcessDirect(ctx, job.Payload.Message, fmt.Sprintf("cron:%s", job.ID), job.Payload.Channel, job.Payload.To)
		if err == nil {
			if dErr := deliverCronMessage(ctx, messageBus, job, resp); dErr != nil {
				return resp, dErr
			}
		}
		return resp, err
	}
}

func runCronNoticeJob(ctx context.Context, job cron.CronJob, messageBus *bus.MessageBus) (string, error) {
	msg := job.Payload.Message
	if msg == "" {
		msg = "(no message)"
	}
	if err := deliverCronMessage(ctx, messageBus, job, msg); err != nil {
		return msg, err
	}
	return msg, nil
}

func deliverCronMessage(ctx context.Context, messageBus *bus.MessageBus, job cron.CronJob, content string) error {
	if messageBus == nil || !job.Payload.Deliver || strings.TrimSpace(job.Payload.To) == "" {
		return nil
	}
	ch := strings.TrimSpace(job.Payload.Channel)
	if ch == "" {
		ch = "cli"
	}
	return messageBus.PublishOutbound(ctx, bus.OutboundMessage{
		Channel: ch,
		ChatID:  job.Payload.To,
		Content: content,
	})
}

func deliverCronExecResult(ctx context.Context, messageBus *bus.MessageBus, job cron.CronJob, output string, runErr error) error {
	if !job.Payload.Deliver || strings.TrimSpace(job.Payload.To) == "" {
		return nil
	}
	content := output
	if runErr != nil {
		if strings.TrimSpace(output) == "" || output == "(no output)" {
			content = "Cron job failed: " + runErr.Error()
		} else {
			content = "Cron job failed: " + runErr.Error() + "\n" + output
		}
	}
	return deliverCronMessage(ctx, messageBus, job, content)
}

func executeCronCommandJob(ctx context.Context, workspacePath string, payload cron.CronPayload) (string, error) {
	command := strings.TrimSpace(payload.ExecCommand)
	if command == "" {
		return "", fmt.Errorf("exec command is required")
	}

	workingDir, err := resolveCronWorkingDir(workspacePath, payload.ExecWorkingDir)
	if err != nil {
		return "", err
	}

	runCtx, cancel := context.WithTimeout(ctx, cronExecTimeout(payload.ExecTimeoutSec))
	defer cancel()

	var cmd *exec.Cmd
	if len(payload.ExecArgs) > 0 {
		cmd = exec.CommandContext(runCtx, command, payload.ExecArgs...)
	} else {
		cmd = buildCronShellCommand(runCtx, command)
	}
	cmd.Dir = workingDir
	cmd.Env = buildCronExecEnv(payload.ExecEnv)

	out, runErr := cmd.CombinedOutput()
	return normalizeCronCommandOutput(out, runErr)
}

func executeCronStoneScriptJob(ctx context.Context, workspacePath string, payload cron.CronPayload) (string, error) {
	workingDir, err := resolveCronWorkingDir(workspacePath, payload.ExecWorkingDir)
	if err != nil {
		return "", err
	}

	scriptPath, err := resolveStoneScriptPath(payload.StoneScript, workspacePath, workingDir)
	if err != nil {
		return "", err
	}

	stoneBin, err := resolveStoneBinary(payload.StoneBin, workingDir)
	if err != nil {
		return "", err
	}

	runCtx, cancel := context.WithTimeout(ctx, cronExecTimeout(payload.ExecTimeoutSec))
	defer cancel()

	args := append([]string{scriptPath}, payload.StoneArgs...)
	cmd := exec.CommandContext(runCtx, stoneBin, args...)
	cmd.Dir = workingDir
	cmd.Env = buildCronExecEnv(payload.ExecEnv)

	out, runErr := cmd.CombinedOutput()
	return normalizeCronCommandOutput(out, runErr)
}

func cronExecTimeout(raw int) time.Duration {
	if raw <= 0 {
		raw = 120
	}
	if raw > 3600 {
		raw = 3600
	}
	return time.Duration(raw) * time.Second
}

func resolveCronWorkingDir(workspacePath, configured string) (string, error) {
	workingDir := strings.TrimSpace(configured)
	if workingDir == "" {
		workingDir = strings.TrimSpace(workspacePath)
	}
	if workingDir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		workingDir = cwd
	}

	if !filepath.IsAbs(workingDir) {
		base := strings.TrimSpace(workspacePath)
		if base == "" {
			base, _ = os.Getwd()
		}
		workingDir = filepath.Join(base, workingDir)
	}

	abs, err := filepath.Abs(workingDir)
	if err == nil {
		workingDir = abs
	}

	st, err := os.Stat(workingDir)
	if err != nil {
		return "", fmt.Errorf("working_dir not found: %s", workingDir)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("working_dir is not a directory: %s", workingDir)
	}
	return workingDir, nil
}

func resolveStoneScriptPath(rawScript, workspacePath, workingDir string) (string, error) {
	script := strings.TrimSpace(rawScript)
	if script == "" {
		return "", fmt.Errorf("stone script is required")
	}

	if !filepath.IsAbs(script) {
		hasPathSeparator := strings.Contains(script, "/") || strings.Contains(script, "\\")
		if !hasPathSeparator {
			if filepath.Ext(script) == "" {
				script += ".stone"
			}
			base := strings.TrimSpace(workspacePath)
			if base == "" {
				base = workingDir
			}
			script = filepath.Join(base, "scripts", script)
		} else {
			script = filepath.Join(workingDir, filepath.FromSlash(script))
		}
	}

	abs, err := filepath.Abs(script)
	if err == nil {
		script = abs
	}
	st, err := os.Stat(script)
	if err != nil {
		return "", fmt.Errorf("stone script not found: %s", script)
	}
	if st.IsDir() {
		return "", fmt.Errorf("stone script path is a directory: %s", script)
	}
	return script, nil
}

func resolveStoneBinary(configuredBin, workingDir string) (string, error) {
	candidates := []string{}
	if strings.TrimSpace(configuredBin) != "" {
		candidates = append(candidates, strings.TrimSpace(configuredBin))
	}

	if exePath, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exePath)
		candidates = append(candidates,
			filepath.Join(exeDir, "stone"),
			filepath.Join(exeDir, "cli"),
		)
	}

	if strings.TrimSpace(workingDir) != "" {
		candidates = append(candidates,
			filepath.Join(workingDir, "bin", "stone"),
			filepath.Join(workingDir, "bin", "cli"),
		)
	}

	candidates = append(candidates, "stone", "cli")

	for _, candidate := range candidates {
		if resolved, ok := resolveExecCandidate(candidate, workingDir); ok {
			return resolved, nil
		}
	}
	return "", fmt.Errorf("stone binary not found; checked --stone-bin, packaged bin/, and PATH")
}

func resolveExecCandidate(candidate, workingDir string) (string, bool) {
	candidate = strings.TrimSpace(candidate)
	if candidate == "" {
		return "", false
	}
	if hasPathLike(candidate) {
		path := candidate
		if !filepath.IsAbs(path) {
			path = filepath.Join(workingDir, path)
		}
		if resolved, err := exec.LookPath(path); err == nil {
			return resolved, true
		}
		st, err := os.Stat(path)
		if err == nil && !st.IsDir() {
			return path, true
		}
		return "", false
	}
	resolved, err := exec.LookPath(candidate)
	if err != nil {
		return "", false
	}
	return resolved, true
}

func hasPathLike(value string) bool {
	if filepath.IsAbs(value) {
		return true
	}
	return strings.Contains(value, "/") || strings.Contains(value, "\\")
}

func buildCronShellCommand(ctx context.Context, cmd string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.CommandContext(ctx, "cmd", "/C", cmd)
	}
	return exec.CommandContext(ctx, "sh", "-c", cmd)
}

func normalizeCronCommandOutput(raw []byte, runErr error) (string, error) {
	out := strings.TrimSpace(string(raw))
	if out == "" {
		out = "(no output)"
	}
	out = truncateCronOutput(out, 10000)
	if runErr != nil {
		return out, fmt.Errorf("command failed: %w", runErr)
	}
	return out, nil
}

func truncateCronOutput(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "\n... (truncated)"
}

func buildCronExecEnv(overrides map[string]string) []string {
	base := map[string]string{}
	for _, kv := range os.Environ() {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) != 2 {
			continue
		}
		base[parts[0]] = parts[1]
	}
	for k, v := range overrides {
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		if key == "" || val == "" {
			continue
		}
		base[key] = val
	}
	out := make([]string, 0, len(base))
	for k, v := range base {
		out = append(out, k+"="+v)
	}
	return out
}
