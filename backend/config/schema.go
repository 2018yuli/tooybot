package config

import (
	"os"
	"path/filepath"
	"strings"
)

type WhatsAppConfig struct {
	Enabled   bool     `json:"enabled"`
	BridgeURL string   `json:"bridge_url"`
	AllowFrom []string `json:"allow_from"`
}

type TelegramConfig struct {
	Enabled   bool     `json:"enabled"`
	Token     string   `json:"token"`
	AllowFrom []string `json:"allow_from"`
	Proxy     string   `json:"proxy"`
}

type FeishuConfig struct {
	Enabled           bool     `json:"enabled"`
	AppID             string   `json:"app_id"`
	AppSecret         string   `json:"app_secret"`
	EncryptKey        string   `json:"encrypt_key"`
	VerificationToken string   `json:"verification_token"`
	AllowFrom         []string `json:"allow_from"`
}

type ChannelsConfig struct {
	WhatsApp WhatsAppConfig `json:"whatsapp"`
	Telegram TelegramConfig `json:"telegram"`
	Feishu   FeishuConfig   `json:"feishu"`
}

type AgentDefaults struct {
	Workspace         string  `json:"workspace"`
	Model             string  `json:"model"`
	MaxTokens         int     `json:"max_tokens"`
	Temperature       float64 `json:"temperature"`
	MaxToolIterations int     `json:"max_tool_iterations"`
}

type AgentsConfig struct {
	Defaults AgentDefaults `json:"defaults"`
}

type ProviderConfig struct {
	APIKey  string `json:"api_key"`
	APIBase string `json:"api_base"`
}

type ProvidersConfig struct {
	Anthropic   ProviderConfig `json:"anthropic"`
	OpenAI      ProviderConfig `json:"openai"`
	OpenRouter  ProviderConfig `json:"openrouter"`
	DeepSeek    ProviderConfig `json:"deepseek"`
	Groq        ProviderConfig `json:"groq"`
	Zhipu       ProviderConfig `json:"zhipu"`
	VLLM        ProviderConfig `json:"vllm"`
	Gemini      ProviderConfig `json:"gemini"`
	SiliconFlow ProviderConfig `json:"siliconflow"`
}

type GatewayConfig struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

type WebSearchConfig struct {
	APIKey     string `json:"api_key"`
	MaxResults int    `json:"max_results"`
}

type WebToolsConfig struct {
	Search WebSearchConfig `json:"search"`
}

type ExecToolConfig struct {
	Timeout             int  `json:"timeout"`
	RestrictToWorkspace bool `json:"restrict_to_workspace"`
}

type ToolsConfig struct {
	Web  WebToolsConfig `json:"web"`
	Exec ExecToolConfig `json:"exec"`
}

type Config struct {
	Agents    AgentsConfig    `json:"agents"`
	Channels  ChannelsConfig  `json:"channels"`
	Providers ProvidersConfig `json:"providers"`
	Gateway   GatewayConfig   `json:"gateway"`
	Tools     ToolsConfig     `json:"tools"`
}

type ProviderSelection struct {
	Name    string
	APIKey  string
	APIBase string
}

func (c Config) ResolveProvider() ProviderSelection {
	if c.Providers.OpenRouter.APIKey != "" {
		return ProviderSelection{
			Name:    "openrouter",
			APIKey:  c.Providers.OpenRouter.APIKey,
			APIBase: c.Providers.OpenRouter.APIBase,
		}
	}
	if c.Providers.SiliconFlow.APIKey != "" {
		return ProviderSelection{
			Name:    "siliconflow",
			APIKey:  c.Providers.SiliconFlow.APIKey,
			APIBase: c.Providers.SiliconFlow.APIBase,
		}
	}
	if c.Providers.DeepSeek.APIKey != "" {
		return ProviderSelection{
			Name:    "deepseek",
			APIKey:  c.Providers.DeepSeek.APIKey,
			APIBase: c.Providers.DeepSeek.APIBase,
		}
	}
	if c.Providers.Anthropic.APIKey != "" {
		return ProviderSelection{
			Name:    "anthropic",
			APIKey:  c.Providers.Anthropic.APIKey,
			APIBase: c.Providers.Anthropic.APIBase,
		}
	}
	if c.Providers.OpenAI.APIKey != "" {
		return ProviderSelection{
			Name:    "openai",
			APIKey:  c.Providers.OpenAI.APIKey,
			APIBase: c.Providers.OpenAI.APIBase,
		}
	}
	if c.Providers.Gemini.APIKey != "" {
		return ProviderSelection{
			Name:    "gemini",
			APIKey:  c.Providers.Gemini.APIKey,
			APIBase: c.Providers.Gemini.APIBase,
		}
	}
	if c.Providers.Zhipu.APIKey != "" {
		return ProviderSelection{
			Name:    "zhipu",
			APIKey:  c.Providers.Zhipu.APIKey,
			APIBase: c.Providers.Zhipu.APIBase,
		}
	}
	if c.Providers.Groq.APIKey != "" {
		return ProviderSelection{
			Name:    "groq",
			APIKey:  c.Providers.Groq.APIKey,
			APIBase: c.Providers.Groq.APIBase,
		}
	}
	if c.Providers.VLLM.APIKey != "" || c.Providers.VLLM.APIBase != "" {
		return ProviderSelection{
			Name:    "vllm",
			APIKey:  c.Providers.VLLM.APIKey,
			APIBase: c.Providers.VLLM.APIBase,
		}
	}
	return ProviderSelection{}
}

func DefaultConfig() Config {
	return Config{
		Agents: AgentsConfig{
			Defaults: AgentDefaults{
				Workspace:         "~/.toybot/workspace",
				Model:             "anthropic/claude-opus-4-5",
				MaxTokens:         8192,
				Temperature:       0.7,
				MaxToolIterations: 20,
			},
		},
		Channels: ChannelsConfig{
			WhatsApp: WhatsAppConfig{
				Enabled:   false,
				BridgeURL: "ws://localhost:3001",
			},
			Telegram: TelegramConfig{
				Enabled: false,
			},
			Feishu: FeishuConfig{
				Enabled: false,
			},
		},
		Providers: ProvidersConfig{
			Anthropic:   ProviderConfig{},
			OpenAI:      ProviderConfig{},
			OpenRouter:  ProviderConfig{},
			DeepSeek:    ProviderConfig{},
			Groq:        ProviderConfig{},
			Zhipu:       ProviderConfig{},
			VLLM:        ProviderConfig{},
			Gemini:      ProviderConfig{},
			SiliconFlow: ProviderConfig{},
		},
		Gateway: GatewayConfig{
			Host: "0.0.0.0",
			Port: 18790,
		},
		Tools: ToolsConfig{
			Web: WebToolsConfig{
				Search: WebSearchConfig{MaxResults: 5},
			},
			Exec: ExecToolConfig{Timeout: 60},
		},
	}
}

func (c Config) WorkspacePath() string {
	return expandUserPath(c.Agents.Defaults.Workspace)
}

func (c Config) GetAPIKey() string {
	if c.Providers.OpenRouter.APIKey != "" {
		return c.Providers.OpenRouter.APIKey
	}
	if c.Providers.SiliconFlow.APIKey != "" {
		return c.Providers.SiliconFlow.APIKey
	}
	if c.Providers.DeepSeek.APIKey != "" {
		return c.Providers.DeepSeek.APIKey
	}
	if c.Providers.Anthropic.APIKey != "" {
		return c.Providers.Anthropic.APIKey
	}
	if c.Providers.OpenAI.APIKey != "" {
		return c.Providers.OpenAI.APIKey
	}
	if c.Providers.Gemini.APIKey != "" {
		return c.Providers.Gemini.APIKey
	}
	if c.Providers.Zhipu.APIKey != "" {
		return c.Providers.Zhipu.APIKey
	}
	if c.Providers.Groq.APIKey != "" {
		return c.Providers.Groq.APIKey
	}
	if c.Providers.VLLM.APIKey != "" {
		return c.Providers.VLLM.APIKey
	}
	return ""
}

func (c Config) GetAPIBase() string {
	if c.Providers.OpenRouter.APIKey != "" {
		if c.Providers.OpenRouter.APIBase != "" {
			return c.Providers.OpenRouter.APIBase
		}
		return "https://openrouter.ai/api/v1"
	}
	if c.Providers.Zhipu.APIKey != "" {
		return c.Providers.Zhipu.APIBase
	}
	if c.Providers.VLLM.APIBase != "" {
		return c.Providers.VLLM.APIBase
	}
	return ""
}

func expandUserPath(path string) string {
	if path == "" {
		return path
	}
	if path[0] == '~' {
		home, _ := os.UserHomeDir()
		if path == "~" {
			return home
		}
		if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, "~\\") {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}
