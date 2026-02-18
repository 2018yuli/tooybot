package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"toybot/utils"
)

func GetConfigPath() (string, error) {
	dataDir, err := GetDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dataDir, "config.json"), nil
}

func GetDataDir() (string, error) {
	return utils.GetDataPath()
}

func LoadConfig(path string) (Config, error) {
	cfg := DefaultConfig()

	usedLegacy := false
	if path == "" {
		p, err := GetConfigPath()
		if err != nil {
			return cfg, err
		}
		path = p
	}

	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			legacy, lerr := legacyConfigPath()
			if lerr == nil {
				if _, lstat := os.Stat(legacy); lstat == nil {
					path = legacy
					usedLegacy = true
				} else {
					return cfg, nil
				}
			} else {
				return cfg, nil
			}
		}
		return cfg, err
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return cfg, err
	}

	var data any
	if err := json.Unmarshal(raw, &data); err != nil {
		return cfg, err
	}

	converted := ConvertKeys(data)
	buf, err := json.Marshal(converted)
	if err != nil {
		return cfg, err
	}

	if err := json.Unmarshal(buf, &cfg); err != nil {
		return cfg, err
	}

	// Migrate legacy config into the new default location (best-effort).
	if usedLegacy {
		_ = SaveConfig(cfg, "")
	}

	return cfg, nil
}

func legacyConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".joybot", "config.json"), nil
}

func SaveConfig(cfg Config, path string) error {
	if path == "" {
		p, err := GetConfigPath()
		if err != nil {
			return err
		}
		path = p
	}

	buf, err := json.Marshal(cfg)
	if err != nil {
		return err
	}

	var data any
	if err := json.Unmarshal(buf, &data); err != nil {
		return err
	}

	camel := ConvertToCamel(data)
	out, err := json.MarshalIndent(camel, "", "  ")
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o644)
}

func ConvertKeys(data any) any {
	switch v := data.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, val := range v {
			out[CamelToSnake(k)] = ConvertKeys(val)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = ConvertKeys(item)
		}
		return out
	default:
		return data
	}
}

func ConvertToCamel(data any) any {
	switch v := data.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, val := range v {
			out[SnakeToCamel(k)] = ConvertToCamel(val)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = ConvertToCamel(item)
		}
		return out
	default:
		return data
	}
}

func CamelToSnake(name string) string {
	var sb strings.Builder
	for i, r := range name {
		if i > 0 && r >= 'A' && r <= 'Z' {
			sb.WriteByte('_')
		}
		sb.WriteRune(rune(strings.ToLower(string(r))[0]))
	}
	return sb.String()
}

func SnakeToCamel(name string) string {
	parts := strings.Split(name, "_")
	if len(parts) == 0 {
		return name
	}
	for i := 1; i < len(parts); i++ {
		if len(parts[i]) > 0 {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}
