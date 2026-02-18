# toybot (Go Implementation)

> [!NOTE]
> The language engine (Stone/Toylang source under `lang/`) is being prepared and will be open-sourced soon.
> This repository currently includes the runtime integration and prebuilt language binaries in `bin/`.

toybot is a lightweight personal AI assistant runtime focused on a small Go codebase:

- CLI + gateway runtime
- LLM agent loop with tool-calling
- file/shell/web tools
- cron jobs and heartbeat tasks
- channel manager (Feishu implemented, Telegram/WhatsApp scaffolding present)
- Stone script integration (`watch_stone_skill`, cron `--stone-skill`)

## Current Repository Status

- Go backend source is in `backend/`.
- Workspace templates and scripts are in `workspace/`.
- `bin/` contains built executables in this repo snapshot:
  - `bin/toybot`
  - `bin/watch_stone_skill`
  - `bin/cli`
- `lang/` currently documents the language engine, but source is not published here yet.
- Extended manual notes are available in `docs/manel.md`.

## Requirements

- Go 1.23+ (for building backend)
- Optional: Docker
- Optional: Node.js 18+ (only for WhatsApp bridge login flow)
- LLM API key (OpenRouter/OpenAI/Anthropic/DeepSeek/Groq/Gemini/Zhipu/SiliconFlow/vLLM)
- Optional: Brave Search API key (for `web_search` tool)

## Build

Build backend binary:

```bash
cd backend
go build -o ../bin/toybot ./cmd/toybot
```

Or use the existing `bin/toybot` in this repository.

## Quick Start

1. Initialize config and workspace:

```bash
./bin/toybot onboard
```

2. Edit config file:

```bash
$EDITOR ~/.toybot/config.json
```

Minimal example:

```json
{
  "agents": {
    "defaults": {
      "workspace": "~/.toybot/workspace",
      "model": "anthropic/claude-opus-4-5"
    }
  },
  "providers": {
    "openrouter": {
      "apiKey": "sk-or-v1-xxx"
    }
  },
  "tools": {
    "web": {
      "search": {
        "apiKey": "BSA-xxx",
        "maxResults": 5
      }
    }
  }
}
```

3. Run one-shot chat:

```bash
./bin/toybot agent --message "hello"
```

4. Or run interactive mode:

```bash
./bin/toybot agent
```

## Commands

- `./bin/toybot` (no subcommand): starts `gateway`
- `./bin/toybot onboard [--force]`
- `./bin/toybot gateway [--port 18790] [--verbose|-v]`
- `./bin/toybot agent [--message "..."] [--session cli:default]`
- `./bin/toybot status`
- `./bin/toybot channels status`
- `./bin/toybot channels login`
- `./bin/toybot cron list [--all|-a]`
- `./bin/toybot cron add ...`
- `./bin/toybot cron remove <job_id>`
- `./bin/toybot cron enable <job_id> [--disable]`
- `./bin/toybot cron run <job_id> [--force|-f]`
- `./bin/toybot version`

## Cron Jobs

Examples:

```bash
# message / reminder
./bin/toybot cron add --name "daily" --message "Good morning" --cron "0 9 * * *"
./bin/toybot cron add --name "once" --message "check this" --at "2026-02-20 09:00"

# exec job
./bin/toybot cron add --name "snapshot" --exec "ls -la" --every 3600

# stone script job
./bin/toybot cron add --name "fav-blog" --stone-skill "my_fav_blog" --cron "0 9 * * *"

# list jobs
./bin/toybot cron list
```

Job store path is: `~/.toybot/cron/jobs.json` (or under `TOYBOT_HOME` if set).

## Built-in Agent Tools

- `read_file`, `write_file`, `edit_file`, `list_dir`
- `exec` (with guardrails + timeout)
- `web_search` (Brave API)
- `web_fetch`
- `message`
- `spawn`
- `cron` (when gateway cron service is active)

## Channels

- Feishu: implemented (websocket receive/send path)
- Telegram: channel skeleton exists, send integration is TODO
- WhatsApp: channel skeleton exists, send integration is TODO

Check channel config status:

```bash
./bin/toybot channels status
```

## Heartbeat

`gateway` starts heartbeat checks every 30 minutes.

- File checked: `<workspace>/HEARTBEAT.md`
- If file has actionable content, agent receives a heartbeat prompt automatically.

## Docker

Build image:

```bash
docker build -t toybot .
```

Example:

```bash
docker run --rm -v ~/.toybot:/root/.toybot toybot onboard
docker run --rm -v ~/.toybot:/root/.toybot toybot status
```

## Project Layout

```text
toybot/
  backend/                 # Go runtime source
    cmd/toybot/            # CLI entry
    cli/                   # command handlers
    agent/                 # agent loop/tools/skills/subagents
    channels/              # Feishu + channel abstractions
    cron/                  # scheduler
    heartbeat/             # periodic heartbeat
    providers/             # OpenAI-compatible provider client
  workspace/               # default workspace templates/scripts
  docs/                    # Stone script examples and manual docs
  lang/README.md           # language engine docs (source not yet public)
  bin/                     # built binaries
```

## Notes

- If you set `TOYBOT_HOME`, also set `agents.defaults.workspace` explicitly in config if you want workspace fully inside that directory.
- Command flag is `--message` (not `-m` in current CLI).
