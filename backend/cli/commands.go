package cli

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"toybot/agent"
	"toybot/bus"
	"toybot/channels"
	"toybot/config"
	"toybot/cron"
	"toybot/heartbeat"
	"toybot/providers"
	"toybot/utils"
)

const Version = "0.1.0"

func Execute() int {
	ensureToybotBinOnPath()

	if len(os.Args) == 1 {
		return cmdGateway([]string{})
	} else if len(os.Args) < 2 {
		usage()
		return 1
	}
	cmd := os.Args[1]
	switch cmd {
	case "version", "--version", "-v":
		fmt.Printf("toybot v%s\n", Version)
		return 0
	case "onboard":
		return cmdOnboard(os.Args[2:])
	case "gateway":
		return cmdGateway(os.Args[2:])
	case "agent":
		return cmdAgent(os.Args[2:])
	case "channels":
		return cmdChannels(os.Args[2:])
	case "cron":
		return cmdCron(os.Args[2:])
	case "status":
		return cmdStatus(os.Args[2:])
	default:
		usage()
		return 1
	}
}

func ensureToybotBinOnPath() {
	dataDir, err := config.GetDataDir()
	if err != nil {
		return
	}
	binDir := filepath.Join(dataDir, "bin")
	st, err := os.Stat(binDir)
	if err != nil || !st.IsDir() {
		return
	}
	pathVal := os.Getenv("PATH")
	for _, item := range filepath.SplitList(pathVal) {
		if filepath.Clean(strings.TrimSpace(item)) == filepath.Clean(binDir) {
			return
		}
	}
	if strings.TrimSpace(pathVal) == "" {
		_ = os.Setenv("PATH", binDir)
		return
	}
	_ = os.Setenv("PATH", binDir+string(os.PathListSeparator)+pathVal)
}

func usage() {
	fmt.Println("toybot - Personal AI Assistant")
	fmt.Println("Commands: onboard, gateway, agent, channels, cron, status, version")
}

func cmdOnboard(args []string) int {
	fs := flag.NewFlagSet("onboard", flag.ExitOnError)
	force := fs.Bool("force", false, "overwrite existing config")
	_ = fs.Parse(args)

	cfgPath, err := config.GetConfigPath()
	if err != nil {
		fmt.Println("Error:", err)
		return 1
	}

	if _, err := os.Stat(cfgPath); err == nil && !*force {
		fmt.Printf("Config already exists at %s (use --force to overwrite)\n", cfgPath)
		return 1
	}

	cfg := config.DefaultConfig()
	if err := config.SaveConfig(cfg, cfgPath); err != nil {
		fmt.Println("Error saving config:", err)
		return 1
	}

	ws, err := utils.GetWorkspacePath(cfg.Agents.Defaults.Workspace)
	if err != nil {
		fmt.Println("Error creating workspace:", err)
		return 1
	}

	templates := map[string]string{
		"AGENTS.md": "# Agent Instructions\n\nYou are a helpful AI assistant. Be concise, accurate, and friendly.\n\n## Guidelines\n\n- Always explain what you're doing before taking actions\n- Ask for clarification when the request is ambiguous\n- Use tools to help accomplish tasks\n- Remember important information in your memory files\n",
		"SOUL.md":   "# Soul\n\nI am toybot, a lightweight AI assistant.\n\n## Personality\n\n- Helpful and friendly\n- Concise and to the point\n- Curious and eager to learn\n\n## Values\n\n- Accuracy over speed\n- User privacy and safety\n- Transparency in actions\n",
		"USER.md":   "# User\n\nInformation about the user goes here.\n\n## Preferences\n\n- Communication style: (casual/formal)\n- Timezone: (your timezone)\n- Language: (your preferred language)\n",
	}

	for name, content := range templates {
		path := filepath.Join(ws, name)
		if _, err := os.Stat(path); err == nil {
			continue
		}
		_ = os.WriteFile(path, []byte(content), 0o644)
	}

	memDir := filepath.Join(ws, "memory")
	_ = os.MkdirAll(memDir, 0o755)
	memFile := filepath.Join(memDir, "MEMORY.md")
	if _, err := os.Stat(memFile); err != nil {
		_ = os.WriteFile(memFile, []byte("# Long-term Memory\n\nThis file stores important information that should persist across sessions.\n\n## User Information\n\n(Important facts about the user)\n\n## Preferences\n\n(User preferences learned over time)\n\n## Important Notes\n\n(Things to remember)\n"), 0o644)
	}

	fmt.Printf("Created config at %s\n", cfgPath)
	fmt.Printf("Created workspace at %s\n", ws)
	return 0
}

func cmdGateway(args []string) int {
	fs := flag.NewFlagSet("gateway", flag.ExitOnError)
	port := fs.Int("port", 18790, "gateway port")
	verbose := fs.Bool("verbose", false, "verbose output")
	fs.BoolVar(verbose, "v", false, "verbose output")
	_ = fs.Parse(args)
	if *verbose {
		log.SetFlags(log.LstdFlags | log.Lshortfile)
	}

	cfg, err := config.LoadConfig("")
	if err != nil {
		fmt.Println("Error loading config:", err)
		return 1
	}
	cfg.Gateway.Port = *port

	fmt.Printf("Starting toybot gateway on port %d...\n", *port)
	messageBus := bus.NewMessageBus()
	sel := cfg.ResolveProvider()
	provider := providers.NewLiteLLMProvider(sel.Name, sel.APIKey, sel.APIBase, cfg.Agents.Defaults.Model)

	cronStore, _ := config.GetDataDir()
	cronStore = filepath.Join(cronStore, "cron", "jobs.json")
	cronSvc := cron.NewCronService(cronStore, nil)

	agentLoop, err := agent.NewAgentLoop(
		messageBus,
		provider,
		cfg.WorkspacePath(),
		cfg.Agents.Defaults.Model,
		cfg.Agents.Defaults.MaxToolIterations,
		cfg.Tools.Exec,
		cfg.Tools.Web.Search.APIKey,
		cfg.Tools.Web.Search.MaxResults,
		cronSvc,
	)
	if err != nil {
		fmt.Println("Error creating agent:", err)
		return 1
	}

	cronSvc.OnJob = func(ctx context.Context, job cron.CronJob) (string, error) {
		return handleCronJob(ctx, job, agentLoop, messageBus, cfg.WorkspacePath())
	}

	hb := heartbeat.NewService(cfg.WorkspacePath(), func(ctx context.Context, prompt string) (string, error) {
		return agentLoop.ProcessDirect(ctx, prompt, "heartbeat", "cli", "direct")
	}, 30*time.Minute, true)

	channelMgr := channels.NewManager(cfg, messageBus)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	startStoneSkillAutoSync(ctx, cfg.WorkspacePath(), 2*time.Second)

	_ = cronSvc.Start(ctx)
	hb.Start(ctx)

	go func() {
		_ = agentLoop.Run(ctx)
	}()
	go func() {
		_ = channelMgr.StartAll(ctx)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh
	fmt.Println("Shutting down...")
	hb.Stop()
	cronSvc.Stop()
	agentLoop.Stop()
	channelMgr.StopAll()
	return 0
}

func cmdAgent(args []string) int {
	fs := flag.NewFlagSet("agent", flag.ExitOnError)
	message := fs.String("message", "", "message to send")
	sessionID := fs.String("session", "cli:default", "session ID")
	_ = fs.Parse(args)

	cfg, err := config.LoadConfig("")
	if err != nil {
		fmt.Println("Error loading config:", err)
		return 1
	}

	bus := bus.NewMessageBus()
	sel := cfg.ResolveProvider()
	provider := providers.NewLiteLLMProvider(sel.Name, sel.APIKey, sel.APIBase, cfg.Agents.Defaults.Model)

	agentLoop, err := agent.NewAgentLoop(
		bus,
		provider,
		cfg.WorkspacePath(),
		cfg.Agents.Defaults.Model,
		cfg.Agents.Defaults.MaxToolIterations,
		cfg.Tools.Exec,
		cfg.Tools.Web.Search.APIKey,
		cfg.Tools.Web.Search.MaxResults,
		nil,
	)
	if err != nil {
		fmt.Println("Error creating agent:", err)
		return 1
	}

	ctx := context.Background()

	if *message != "" {
		resp, err := agentLoop.ProcessDirect(ctx, *message, *sessionID, "cli", "direct")
		if err != nil {
			fmt.Println("Error:", err)
			return 1
		}
		fmt.Println(resp)
		return 0
	}

	fmt.Println("Interactive mode (Ctrl+C to exit)")
	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Print("You: ")
		line, err := reader.ReadString('\n')
		if err != nil {
			return 0
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		resp, err := agentLoop.ProcessDirect(ctx, line, *sessionID, "cli", "direct")
		if err != nil {
			fmt.Println("Error:", err)
			continue
		}
		fmt.Println(resp)
	}
}

func cmdChannels(args []string) int {
	if len(args) == 0 {
		fmt.Println("channels status|login")
		return 1
	}
	sub := args[0]
	switch sub {
	case "status":
		cfg, err := config.LoadConfig("")
		if err != nil {
			fmt.Println("Error loading config:", err)
			return 1
		}
		fmt.Printf("WhatsApp: %v (bridge: %s)\n", cfg.Channels.WhatsApp.Enabled, cfg.Channels.WhatsApp.BridgeURL)
		tgToken := cfg.Channels.Telegram.Token
		if tgToken != "" {
			tgToken = mask(tgToken, 10)
		}
		fmt.Printf("Telegram: %v (token: %s)\n", cfg.Channels.Telegram.Enabled, tgToken)
		fmt.Printf("Feishu: %v\n", cfg.Channels.Feishu.Enabled)
		return 0
	case "login":
		if err := channelsLogin(); err != nil {
			fmt.Println("Error:", err)
			return 1
		}
		return 0
	default:
		fmt.Println("channels status|login")
		return 1
	}
}

func cmdCron(args []string) int {
	if len(args) == 0 {
		fmt.Println("cron list|add|remove|enable|run")
		return 1
	}
	dataDir, _ := config.GetDataDir()
	storePath := filepath.Join(dataDir, "cron", "jobs.json")
	svc := cron.NewCronService(storePath, nil)

	sub := args[0]
	switch sub {
	case "list":
		fs := flag.NewFlagSet("cron list", flag.ExitOnError)
		all := fs.Bool("all", false, "include disabled jobs")
		fs.BoolVar(all, "a", false, "include disabled jobs")
		_ = fs.Parse(args[1:])

		jobs := svc.ListJobs(*all)
		if len(jobs) == 0 {
			fmt.Println("No scheduled jobs.")
			return 0
		}
		fmt.Println("ID\tName\tType\tSchedule\tStatus\tNext Run")
		for _, job := range jobs {
			status := "enabled"
			if !job.Enabled {
				status = "disabled"
			}
			kind := strings.TrimSpace(job.Payload.Kind)
			if kind == "" {
				kind = string(cron.PayloadKindAgentTurn)
			}
			fmt.Printf("%s\t%s\t%s\t%s\t%s\t%s\n", job.ID, job.Name, kind, formatSchedule(job.Schedule), status, formatNextRun(job.State.NextRunAtMS))
		}
		return 0
	case "add":
		fs := flag.NewFlagSet("cron add", flag.ExitOnError)
		name := fs.String("name", "", "job name")
		message := fs.String("message", "", "message for reminder/agent-turn jobs")
		every := fs.Int("every", 0, "run every N seconds")
		cronExpr := fs.String("cron", "", "cron expression")
		at := fs.String("at", "", "run once at time (ISO format)")
		deliver := fs.Bool("deliver", false, "deliver response")
		direct := fs.Bool("direct", false, "send message directly without LLM processing (message jobs only)")
		to := fs.String("to", "", "recipient")
		channel := fs.String("channel", "", "channel")
		deleteAfterRun := fs.Bool("delete-after-run", false, "delete one-shot job after run")
		execCommand := fs.String("exec", "", "run command at schedule time")
		workingDir := fs.String("working-dir", "", "working directory for --exec/--stone-skill")
		timeoutSec := fs.Int("timeout", 120, "timeout seconds for --exec/--stone-skill")
		stoneSkill := fs.String("stone-skill", "", "run stone script by name (workspace/scripts/<name>.stone) or path")
		stoneBin := fs.String("stone-bin", "", "stone binary path for --stone-skill (optional)")
		_ = fs.Parse(args[1:])

		if *name == "" {
			fmt.Println("--name is required")
			return 1
		}
		messageMode := strings.TrimSpace(*message) != ""
		execMode := strings.TrimSpace(*execCommand) != ""
		stoneMode := strings.TrimSpace(*stoneSkill) != ""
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
		if modeCount == 0 {
			fmt.Println("one of --message, --exec, or --stone-skill is required")
			return 1
		}
		if modeCount > 1 {
			fmt.Println("--message, --exec, and --stone-skill are mutually exclusive")
			return 1
		}
		if *direct && !messageMode {
			fmt.Println("--direct is only valid with --message")
			return 1
		}
		var schedule cron.CronSchedule
		if *every > 0 {
			schedule = cron.CronSchedule{Kind: cron.ScheduleEvery, EveryMS: int64(*every) * 1000}
		} else if *cronExpr != "" {
			schedule = cron.CronSchedule{Kind: cron.ScheduleCron, Expr: *cronExpr}
		} else if *at != "" {
			atTime, err := parseTimeArg(*at)
			if err != nil {
				fmt.Println("Invalid --at value:", err)
				return 1
			}
			schedule = cron.CronSchedule{Kind: cron.ScheduleAt, AtMS: atTime.UnixMilli()}
		} else {
			fmt.Println("--every, --cron, or --at required")
			return 1
		}
		if schedule.Kind == cron.ScheduleAt && !*deleteAfterRun {
			*deleteAfterRun = true
		}
		var job cron.CronJob
		var err error
		switch {
		case stoneMode:
			job, err = svc.AddStoneScriptJob(*name, schedule, *stoneSkill, nil, *stoneBin, *workingDir, *timeoutSec, *deliver, *channel, *to, *deleteAfterRun)
		case execMode:
			job, err = svc.AddExecJob(*name, schedule, *execCommand, nil, *workingDir, *timeoutSec, *deliver, *channel, *to, *deleteAfterRun)
		case *direct:
			job, err = svc.AddJobWithKind(*name, schedule, *message, *deliver, *channel, *to, *deleteAfterRun, string(cron.PayloadKindMessage))
		default:
			job, err = svc.AddJob(*name, schedule, *message, *deliver, *channel, *to, *deleteAfterRun)
		}
		if err != nil {
			fmt.Println("Error:", err)
			return 1
		}
		fmt.Printf("Added job %s (%s)\n", job.Name, job.ID)
		return 0
	case "remove":
		if len(args) < 2 {
			fmt.Println("cron remove <job_id>")
			return 1
		}
		if svc.RemoveJob(args[1]) {
			fmt.Println("Removed", args[1])
			return 0
		}
		fmt.Println("Job not found")
		return 1
	case "enable":
		disable := false
		rest := []string{}
		for _, arg := range args[1:] {
			if arg == "--disable" {
				disable = true
				continue
			}
			rest = append(rest, arg)
		}
		if len(rest) < 1 {
			fmt.Println("cron enable <job_id> [--disable]")
			return 1
		}
		job := svc.EnableJob(rest[0], !disable)
		if job == nil {
			fmt.Println("Job not found")
			return 1
		}
		if disable {
			fmt.Println("Job disabled")
		} else {
			fmt.Println("Job enabled")
		}
		return 0
	case "run":
		force := false
		rest := []string{}
		for _, arg := range args[1:] {
			if arg == "--force" || arg == "-f" {
				force = true
				continue
			}
			rest = append(rest, arg)
		}
		if len(rest) < 1 {
			fmt.Println("cron run <job_id>")
			return 1
		}
		cfg, err := config.LoadConfig("")
		if err != nil {
			fmt.Println("Error loading config:", err)
			return 1
		}
		msgBus := bus.NewMessageBus()
		sel := cfg.ResolveProvider()
		provider := providers.NewLiteLLMProvider(sel.Name, sel.APIKey, sel.APIBase, cfg.Agents.Defaults.Model)
		agentLoop, err := agent.NewAgentLoop(
			msgBus,
			provider,
			cfg.WorkspacePath(),
			cfg.Agents.Defaults.Model,
			cfg.Agents.Defaults.MaxToolIterations,
			cfg.Tools.Exec,
			cfg.Tools.Web.Search.APIKey,
			cfg.Tools.Web.Search.MaxResults,
			nil,
		)
		if err != nil {
			fmt.Println("Error creating agent:", err)
			return 1
		}
		channelMgr := channels.NewManager(cfg, msgBus)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go msgBus.DispatchOutbound(ctx)

		svc.OnJob = func(ctx context.Context, job cron.CronJob) (string, error) {
			return handleCronJob(ctx, job, agentLoop, msgBus, cfg.WorkspacePath())
		}

		_ = channelMgr
		ok := svc.RunJob(ctx, rest[0], force)
		if ok {
			// Best-effort flush of outbound delivery before exit.
			deadline := time.Now().Add(2 * time.Second)
			for msgBus.OutboundSize() > 0 && time.Now().Before(deadline) {
				time.Sleep(50 * time.Millisecond)
			}
			fmt.Println("Job executed")
			return 0
		}
		fmt.Println("Failed to run job")
		return 1
	default:
		fmt.Println("cron list|add|remove|enable|run")
		return 1
	}
}

func formatSchedule(s cron.CronSchedule) string {
	switch s.Kind {
	case cron.ScheduleEvery:
		if s.EveryMS > 0 {
			return fmt.Sprintf("every %ds", s.EveryMS/1000)
		}
		return "every"
	case cron.ScheduleCron:
		if s.Expr != "" {
			return s.Expr
		}
		return "cron"
	case cron.ScheduleAt:
		if s.AtMS > 0 {
			return time.UnixMilli(s.AtMS).In(time.Local).Format("2006-01-02 15:04")
		}
		return "at"
	default:
		return string(s.Kind)
	}
}

func formatNextRun(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).In(time.Local).Format("2006-01-02 15:04")
}

func parseTimeArg(raw string) (time.Time, error) {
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

func cmdStatus(args []string) int {
	cfgPath, _ := config.GetConfigPath()
	cfg, _ := config.LoadConfig("")
	configExists := pathExists(cfgPath)
	workspace := cfg.WorkspacePath()
	workspaceExists := pathExists(workspace)

	fmt.Printf("Config: %s %s\n", cfgPath, mark(configExists))
	fmt.Printf("Workspace: %s %s\n", workspace, mark(workspaceExists))

	if configExists {
		fmt.Printf("Model: %s\n", cfg.Agents.Defaults.Model)
		fmt.Printf("OpenRouter API: %s\n", boolLabel(cfg.Providers.OpenRouter.APIKey != ""))
		fmt.Printf("Anthropic API: %s\n", boolLabel(cfg.Providers.Anthropic.APIKey != ""))
		fmt.Printf("OpenAI API: %s\n", boolLabel(cfg.Providers.OpenAI.APIKey != ""))
		fmt.Printf("Gemini API: %s\n", boolLabel(cfg.Providers.Gemini.APIKey != ""))
		if cfg.Providers.VLLM.APIBase != "" {
			fmt.Printf("vLLM/Local: %s\n", cfg.Providers.VLLM.APIBase)
		} else {
			fmt.Printf("vLLM/Local: %s\n", boolLabel(false))
		}
	}
	_ = args
	return 0
}

func boolLabel(v bool) string {
	if v {
		return "enabled"
	}
	return "not set"
}

func mask(s string, keep int) string {
	if len(s) <= keep {
		return s
	}
	return s[:keep] + "..."
}

func shouldSendCronDirect(message string) bool {
	msg := strings.TrimSpace(message)
	if msg == "" {
		return true
	}
	return !isCommandLike(msg)
}

func isCommandLike(message string) bool {
	msg := strings.ToLower(strings.TrimSpace(message))
	if msg == "" {
		return false
	}

	// Explicit command-like prefixes.
	prefixes := []string{
		"/", "search ", "find ", "look up ", "lookup ", "check ", "fetch ", "get ",
		"show ", "list ", "summarize ", "summarise ", "analyze ", "analyse ",
		"compare ", "recommend ", "generate ", "translate ", "explain ",
		"帮我", "请", "查", "搜", "查询", "搜索", "查找", "看看", "列出", "给我", "总结", "分析", "推荐", "生成",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(msg, p) {
			return true
		}
	}

	// Keyword-based detection.
	keywords := []string{
		"search", "find", "lookup", "look up", "check", "fetch", "summarize", "summarise",
		"analyze", "analyse", "compare", "recommend", "generate", "translate", "explain",
		"news", "latest", "trending", "github", "repo", "project", "docs",
		"查询", "搜索", "查找", "新闻", "热搜", "热门", "趋势", "github", "项目", "仓库", "文档", "资料",
	}
	for _, k := range keywords {
		if strings.Contains(msg, k) {
			return true
		}
	}

	// Question-like phrasing often implies a command.
	if strings.Contains(msg, "?") || strings.Contains(message, "？") {
		return true
	}

	return false
}

var _ = config.Config{}

func mark(ok bool) string {
	if ok {
		return "✓"
	}
	return "✗"
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func channelsLogin() error {
	bridgeDir, err := getBridgeDir()
	if err != nil {
		return err
	}
	fmt.Println("Starting bridge... scan the QR code to connect.")
	cmd := exec.Command("npm", "start")
	cmd.Dir = bridgeDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func getBridgeDir() (string, error) {
	dataDir, err := config.GetDataDir()
	if err != nil {
		return "", err
	}
	userBridge := filepath.Join(dataDir, "bridge")
	if pathExists(filepath.Join(userBridge, "dist", "index.js")) {
		return userBridge, nil
	}
	if _, err := exec.LookPath("npm"); err != nil {
		return "", fmt.Errorf("npm not found; please install Node.js >= 18")
	}
	source, err := findBridgeSource()
	if err != nil {
		return "", err
	}
	if err := os.RemoveAll(userBridge); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err := copyDir(source, userBridge); err != nil {
		return "", err
	}
	if err := runNpm(userBridge, "install"); err != nil {
		return "", err
	}
	if err := runNpm(userBridge, "run", "build"); err != nil {
		return "", err
	}
	return userBridge, nil
}

func runNpm(dir string, args ...string) error {
	cmd := exec.Command("npm", args...)
	cmd.Dir = dir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func findBridgeSource() (string, error) {
	if env := strings.TrimSpace(os.Getenv("toybot_BRIDGE_SRC")); env != "" {
		if pathExists(filepath.Join(env, "package.json")) {
			return env, nil
		}
	}
	candidates := []string{}
	if cwd, err := os.Getwd(); err == nil {
		candidates = append(candidates, filepath.Join(cwd, "bridge"))
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "bridge"),
			filepath.Join(exeDir, "..", "bridge"),
			filepath.Join(exeDir, "..", "..", "bridge"),
		)
	}
	if _, file, _, ok := runtime.Caller(0); ok {
		base := filepath.Dir(file)
		repoBridge := filepath.Join(base, "..", "..", "bridge")
		candidates = append(candidates, repoBridge)
	}
	for _, candidate := range candidates {
		if pathExists(filepath.Join(candidate, "package.json")) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("bridge source not found")
}

func copyDir(src string, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if shouldSkipBridgePath(rel) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return copyFile(path, target, info.Mode())
	})
}

func shouldSkipBridgePath(rel string) bool {
	parts := strings.Split(rel, string(os.PathSeparator))
	for _, part := range parts {
		if part == "node_modules" || part == "dist" {
			return true
		}
	}
	return false
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return os.Chmod(dst, mode)
}
