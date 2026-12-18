package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config file: %v", err)
	}
	return path
}

func TestLoadValidTrimsValues(t *testing.T) {
	path := writeConfigFile(t, `{
		"telegram_bot_token": "  123456:token-value\n",
		"telegram_chat_id": "\t-1001234567890  "
	}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	want := Config{
		TelegramBotToken: "123456:token-value",
		TelegramChatID:   "-1001234567890",
	}
	if cfg != want {
		t.Errorf("Load() = %+v, want %+v", cfg, want)
	}
}

func TestLoadRejectsMissingOrEmptyCredentials(t *testing.T) {
	tests := []struct {
		name    string
		content string
		field   string
	}{
		{
			name:    "missing token",
			content: `{"telegram_chat_id": "12345"}`,
			field:   "telegram_bot_token",
		},
		{
			name:    "missing chat ID",
			content: `{"telegram_bot_token": "123456:token-value"}`,
			field:   "telegram_chat_id",
		},
		{
			name:    "whitespace-only token",
			content: `{"telegram_bot_token": "   ", "telegram_chat_id": "12345"}`,
			field:   "telegram_bot_token",
		},
		{
			name:    "whitespace-only chat ID",
			content: `{"telegram_bot_token": "123456:token-value", "telegram_chat_id": " \t\n"}`,
			field:   "telegram_chat_id",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.content)

			_, err := Load(path)
			if err == nil {
				t.Fatal("Load() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tt.field) {
				t.Errorf("Load() error = %q, want it to include %q", err, tt.field)
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("Load() error = %q, want it to include config path %q", err, path)
			}
		})
	}
}

func TestLoadErrorDoesNotContainSecret(t *testing.T) {
	path := writeConfigFile(t, `{"telegram_bot_token": "super-secret-token", "telegram_chat_id": ""}`)

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() error = nil, want error")
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Errorf("Load() error leaks secret token: %q", err)
	}
}

func TestLoadAgentOriginDir(t *testing.T) {
	t.Run("absolute path trimmed", func(t *testing.T) {
		path := writeConfigFile(t, `{
			"telegram_bot_token": "token",
			"telegram_chat_id": "chat",
			"agent_origin_dir": "  /var/lib/origins  "
		}`)

		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.AgentOriginDir != "/var/lib/origins" {
			t.Errorf("AgentOriginDir = %q, want %q", cfg.AgentOriginDir, "/var/lib/origins")
		}
	})

	t.Run("missing key disables origin lookup", func(t *testing.T) {
		path := writeConfigFile(t, `{"telegram_bot_token": "token", "telegram_chat_id": "chat"}`)

		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.AgentOriginDir != "" {
			t.Errorf("AgentOriginDir = %q, want empty", cfg.AgentOriginDir)
		}
	})

	t.Run("whitespace only is empty", func(t *testing.T) {
		path := writeConfigFile(t, `{
			"telegram_bot_token": "token",
			"telegram_chat_id": "chat",
			"agent_origin_dir": "   "
		}`)

		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if cfg.AgentOriginDir != "" {
			t.Errorf("AgentOriginDir = %q, want empty", cfg.AgentOriginDir)
		}
	})
}

func TestLoadRejectsRelativeAgentOriginDir(t *testing.T) {
	path := writeConfigFile(t, `{
		"telegram_bot_token": "token",
		"telegram_chat_id": "chat",
		"agent_origin_dir": "relative/origins"
	}`)

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "agent_origin_dir") {
		t.Errorf("Load() error = %q, want it to include agent_origin_dir", err)
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("Load() error = %q, want it to include config path %q", err, path)
	}
}

func TestLoadMissingFileAndMalformedJSON(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing.json")

		_, err := Load(path)
		if err == nil {
			t.Fatal("Load() error = nil, want error")
		}
		if !strings.Contains(err.Error(), path) {
			t.Errorf("Load() error = %q, want it to include config path %q", err, path)
		}
	})

	t.Run("malformed JSON", func(t *testing.T) {
		path := writeConfigFile(t, `{`)

		_, err := Load(path)
		if err == nil {
			t.Fatal("Load() error = nil, want error")
		}
		if !strings.Contains(err.Error(), path) {
			t.Errorf("Load() error = %q, want it to include config path %q", err, path)
		}
	})
}
