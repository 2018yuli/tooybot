# toybot User Manual

This manual describes how to build, configure, and run the Go version of **toybot**. It focuses on the Go CLI in `go/` and its current feature set.

## Table of Contents

- Overview
- Requirements
- Build and Install
- Quick Start
- Configuration
- Providers (LLMs)
- Commands
- Channels
- Cron (Scheduled Tasks)
- Workspace and Memory
- Skills
- Troubleshooting

## Overview

toybot is a lightweight personal AI assistant with a CLI, agent loop, tool system, channels, and scheduled tasks. The Go implementation mirrors the Python version where possible while keeping the code compact and easy to modify.

Core capabilities:
- Run an interactive or one-shot AI agent.
- Start a gateway to receive/send messages over channels.
- Schedule recurring tasks or reminders.
- Read/write files and execute shell commands through tools.

## Requirements

- Go 1.22+

Optional:
- Brave Search API key (for web search tool).
- Feishu app credentials (for Feishu channel).

## Build and Install

From the repo root:

```bash
go build -o toybot ./go/cmd/toybot
```

This produces a `toybot` binary in the repo root. You can move it anywhere on your PATH.

## Quick Start

1. Initialize config and workspace:

```bash
./toybot onboard
```

2. Edit the config file:

```bash
$EDITOR ~/.toybot/config.json
```

3. Send a one-shot message:

```bash
./toybot agent --message "Hello!"
```

4. Start the gateway (for channels + cron + heartbeat):

```bash
./toybot gateway
```

## Configuration

Config file location:

```
~/.toybot/config.json
```

The Go CLI uses the same JSON structure as the Python version. Keys are camelCase when saved, but are accepted in either camelCase or snake_case.

Example minimal config:

```json
{
  "providers": {
    "openrouter": {
      "apiKey": "sk-or-v1-xxx"
    }
  },
  "agents": {
    "defaults": {
      "model": "anthropic/claude-opus-4-5"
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

### Configuration Sections

- `agents.defaults`
  - `workspace`: workspace path, default `~/.toybot/workspace`
  - `model`: default model name
  - `maxTokens`, `temperature`, `maxToolIterations`

- `providers`
  - `openrouter`, `anthropic`, `openai`, `deepseek`, `groq`, `zhipu`, `vllm`, `gemini`
  - Each provider supports `apiKey` and optionally `apiBase`

- `channels`
  - `feishu`

- `tools.web.search`
  - `apiKey` (Brave Search)
  - `maxResults` (1-10)

- `tools.exec`
  - `timeout` (seconds)
  - `restrictToWorkspace` (true blocks file paths outside workspace)

## Providers (LLMs)

toybot supports multiple providers through a LiteLLM-style OpenAI-compatible interface. The provider is chosen by config priority:

1. `openrouter`
2. `deepseek`
3. `anthropic`
4. `openai`
5. `gemini`
6. `zhipu`
7. `groq`
8. `vllm`

### Model Prefix Behavior

The Go provider will adjust model names to match the expected upstream format:

- OpenRouter: prefixes `openrouter/` if not present.
- Zhipu/Z.ai: prefixes `zai/` when model contains `glm`/`zhipu`.
- vLLM: prefixes `hosted_vllm/` when configured as vLLM.
- Gemini: prefixes `gemini/` when model contains `gemini`.

### API Base Rules

- If `apiBase` is set for the selected provider, it is used directly.
- OpenRouter defaults to `https://openrouter.ai/api/v1`.
- OpenAI defaults to `https://api.openai.com/v1`.
- Groq defaults to `https://api.groq.com/openai/v1`.
- DeepSeek defaults to `https://api.deepseek.com/v1`.

For Anthropic, Gemini, Zhipu, vLLM, or Bedrock models, set `apiBase` explicitly unless you are routing through OpenRouter.

### Bedrock Note

Models starting with `bedrock/` do not require an API key check, but **still require** a valid `apiBase` to route requests.

## Commands

### `toybot onboard`

Initialize config and workspace if missing.

```bash
./toybot onboard
```

Options:
- `--force`: overwrite existing config

### `toybot agent`

Run the agent in one-shot or interactive mode.

One-shot:

```bash
./toybot agent -m "What is 2+2?"
```

Interactive:

```bash
./toybot agent
```

Options:
- `--message`, `-m`: one-shot message
- `--session`, `-s`: session ID (default `cli:default`)

### `toybot gateway`

Start the long-running gateway. This starts the agent loop, channels, cron service, and heartbeat.

```bash
./toybot gateway
```

Options:
- `--port`, `-p`: gateway port (default `18790`)
- `--verbose`, `-v`: verbose log output

### `toybot status`

Display config and provider status.

```bash
./toybot status
```

### `toybot channels status`

Show channel configuration status.

```bash
./toybot channels status
```

### `toybot channels login`

Start the WhatsApp bridge QR login flow (Node.js required). This will:
- Copy the bridge to `~/.toybot/bridge`
- Install dependencies
- Build
- Start the bridge and show the QR code

```bash
./toybot channels login
```

You can override the bridge source using `toybot_BRIDGE_SRC` if you keep it outside the repo.

## Channels

### Feishu

Feishu is supported through the official SDK and WebSocket long connection mode.

Config example:

```json
{
  "channels": {
    "feishu": {
      "enabled": true,
      "appId": "cli_xxx",
      "appSecret": "xxx",
      "encryptKey": "",
      "verificationToken": "",
      "allowFrom": []
    }
  }
}
```

Start the gateway:

```bash
./toybot gateway
```

### Telegram / WhatsApp

The Go implementation has stubs for these channels, but full parity is not complete. WhatsApp QR login uses the bridge; the actual channel integration is still pending.

## Cron (Scheduled Tasks)

Cron jobs are stored in:

```
~/.toybot/cron/jobs.json
```

### Add a job

Every N seconds:

```bash
./toybot cron add --name "hourly" --message "Check status" --every 3600
```

Cron expression:

```bash
./toybot cron add --name "daily" --message "Good morning" --cron "0 9 * * *"
```

Run once at time:

```bash
./toybot cron add --name "once" --message "Ping" --at "2026-02-08 10:30"
```

Options:
- `--deliver`: deliver agent response to a channel
- `--to`: target chat ID
- `--channel`: target channel name
- `--delete-after-run`: delete one-shot after it runs

### List jobs

```bash
./toybot cron list
./toybot cron list --all
```

### Remove a job

```bash
./toybot cron remove <job_id>
```

### Enable / disable a job

```bash
./toybot cron enable <job_id>
./toybot cron enable <job_id> --disable
```

### Run a job now

```bash
./toybot cron run <job_id>
./toybot cron run <job_id> --force
```

## Workspace and Memory

Workspace default: `~/.toybot/workspace`

Bootstrap files created by `onboard`:
- `AGENTS.md`
- `SOUL.md`
- `USER.md`
- `memory/MEMORY.md`

Session history is stored in:

```
~/.toybot/sessions/*.jsonl
```

## Skills

Skills are Markdown files in a `skills/<skill-name>/SKILL.md` structure. The Go implementation prefers built-in skills from the repo `toybot/skills` when available.

To add custom skills:

```
~/.toybot/workspace/skills/<skill-name>/SKILL.md
```

## Troubleshooting

- **No API key configured**: set `providers.<name>.apiKey` in `~/.toybot/config.json`.
- **Cron not firing**: ensure `./toybot gateway` is running.
- **WhatsApp login fails**: verify Node.js >= 18 and `npm` are installed.
- **Feishu not receiving messages**: ensure the bot is published, has required permissions, and you enabled `im.message.receive_v1` in long connection mode.

If you hit errors, try running:

```bash
./toybot gateway --verbose
```
