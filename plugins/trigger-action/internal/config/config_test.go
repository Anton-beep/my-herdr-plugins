package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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

func TestLoadAppliesDefaults(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		path := writeConfigFile(t, `{
			"listen_addr": "  127.0.0.1:9099  ",
			"grafana": {
				"hmac_secret": "  super-secret-hmac-value \n"
			},
			"routes": [
				{"action": "spawn_agent"}
			]
		}`)

		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}

		if cfg.ListenAddr != "127.0.0.1:9099" {
			t.Errorf("ListenAddr = %q, want %q", cfg.ListenAddr, "127.0.0.1:9099")
		}
		if cfg.WebhookPath != "/webhooks/grafana" {
			t.Errorf("WebhookPath = %q, want %q", cfg.WebhookPath, "/webhooks/grafana")
		}
		if cfg.Grafana.HMACSecret != "super-secret-hmac-value" {
			t.Errorf("HMACSecret = %q, want trimmed secret", cfg.Grafana.HMACSecret)
		}
		if cfg.Grafana.SignatureHeader != "X-Grafana-Alerting-Signature" {
			t.Errorf("SignatureHeader = %q, want %q", cfg.Grafana.SignatureHeader, "X-Grafana-Alerting-Signature")
		}
		if cfg.Grafana.TimestampHeader != "" {
			t.Errorf("TimestampHeader = %q, want empty", cfg.Grafana.TimestampHeader)
		}
		if cfg.Grafana.TimestampMaxSkewSeconds != 300 {
			t.Errorf("TimestampMaxSkewSeconds = %d, want 300", cfg.Grafana.TimestampMaxSkewSeconds)
		}
		if len(cfg.Routes) != 1 {
			t.Fatalf("len(Routes) = %d, want 1", len(cfg.Routes))
		}
		if cfg.Routes[0].Action != "spawn_agent" {
			t.Errorf("Routes[0].Action = %q, want %q", cfg.Routes[0].Action, "spawn_agent")
		}
	})

	t.Run("explicit values override defaults", func(t *testing.T) {
		path := writeConfigFile(t, `{
			"listen_addr": "127.0.0.1:9099",
			"webhook_path": "  /hooks/grafana  ",
			"grafana": {
				"hmac_secret": "secret",
				"signature_header": "  X-Custom-Signature  ",
				"timestamp_header": "  X-Custom-Timestamp  ",
				"timestamp_max_skew_seconds": 60
			},
			"routes": [
				{"action": "  spawn_agent  "}
			]
		}`)

		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}

		if cfg.WebhookPath != "/hooks/grafana" {
			t.Errorf("WebhookPath = %q, want %q", cfg.WebhookPath, "/hooks/grafana")
		}
		if cfg.Grafana.SignatureHeader != "X-Custom-Signature" {
			t.Errorf("SignatureHeader = %q, want %q", cfg.Grafana.SignatureHeader, "X-Custom-Signature")
		}
		if cfg.Grafana.TimestampHeader != "X-Custom-Timestamp" {
			t.Errorf("TimestampHeader = %q, want %q", cfg.Grafana.TimestampHeader, "X-Custom-Timestamp")
		}
		if cfg.Grafana.TimestampMaxSkewSeconds != 60 {
			t.Errorf("TimestampMaxSkewSeconds = %d, want 60", cfg.Grafana.TimestampMaxSkewSeconds)
		}
		if cfg.Routes[0].Action != "spawn_agent" {
			t.Errorf("Routes[0].Action = %q, want %q", cfg.Routes[0].Action, "spawn_agent")
		}
	})
}

func TestLoadRejectsInvalidConfig(t *testing.T) {
	tests := []struct {
		name        string
		content     string
		missingFile bool
		wantSubstr  string
	}{
		{
			name: "missing listen_addr",
			content: `{
				"grafana": {"hmac_secret": "secret"},
				"routes": [{"action": "spawn_agent"}]
			}`,
			wantSubstr: "listen_addr",
		},
		{
			name: "whitespace-only listen_addr",
			content: `{
				"listen_addr": "   ",
				"grafana": {"hmac_secret": "secret"},
				"routes": [{"action": "spawn_agent"}]
			}`,
			wantSubstr: "listen_addr",
		},
		{
			name: "empty hmac_secret",
			content: `{
				"listen_addr": "127.0.0.1:9099",
				"grafana": {"hmac_secret": ""},
				"routes": [{"action": "spawn_agent"}]
			}`,
			wantSubstr: "grafana.hmac_secret",
		},
		{
			name: "whitespace-only hmac_secret",
			content: `{
				"listen_addr": "127.0.0.1:9099",
				"grafana": {"hmac_secret": "   "},
				"routes": [{"action": "spawn_agent"}]
			}`,
			wantSubstr: "grafana.hmac_secret",
		},
		{
			name: "negative timestamp_max_skew_seconds",
			content: `{
				"listen_addr": "127.0.0.1:9099",
				"grafana": {"hmac_secret": "secret", "timestamp_max_skew_seconds": -1},
				"routes": [{"action": "spawn_agent"}]
			}`,
			wantSubstr: "timestamp_max_skew_seconds",
		},
		{
			name: "no routes",
			content: `{
				"listen_addr": "127.0.0.1:9099",
				"grafana": {"hmac_secret": "secret"}
			}`,
			wantSubstr: "routes",
		},
		{
			name: "empty routes array",
			content: `{
				"listen_addr": "127.0.0.1:9099",
				"grafana": {"hmac_secret": "secret"},
				"routes": []
			}`,
			wantSubstr: "routes",
		},
		{
			name: "route with empty action",
			content: `{
				"listen_addr": "127.0.0.1:9099",
				"grafana": {"hmac_secret": "secret"},
				"routes": [{"action": "   "}]
			}`,
			wantSubstr: "routes[0].action",
		},
		{
			name: "route with empty match key",
			content: `{
				"listen_addr": "127.0.0.1:9099",
				"grafana": {"hmac_secret": "secret"},
				"routes": [{"match": {"": "firing"}, "action": "spawn_agent"}]
			}`,
			wantSubstr: "routes[0].match",
		},
		{
			name: "webhook_path without leading slash",
			content: `{
				"listen_addr": "127.0.0.1:9099",
				"webhook_path": "webhooks/grafana",
				"grafana": {"hmac_secret": "secret"},
				"routes": [{"action": "spawn_agent"}]
			}`,
			wantSubstr: "webhook_path",
		},
		{
			name: "unknown JSON field",
			content: `{
				"listen_addr": "127.0.0.1:9099",
				"grafana": {"hmac_secret": "secret"},
				"routes": [{"action": "spawn_agent"}],
				"unknown_field": true
			}`,
			wantSubstr: "unknown_field",
		},
		{
			name: "trailing JSON",
			content: `{
				"listen_addr": "127.0.0.1:9099",
				"grafana": {"hmac_secret": "secret"},
				"routes": [{"action": "spawn_agent"}]
			} {"listen_addr": "127.0.0.1:9100"}`,
		},
		{
			name:    "malformed JSON",
			content: `{`,
		},
		{
			name:        "missing file",
			missingFile: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var path string
			if tt.missingFile {
				path = filepath.Join(t.TempDir(), "missing.json")
			} else {
				path = writeConfigFile(t, tt.content)
			}

			_, err := Load(path)
			if err == nil {
				t.Fatal("Load() error = nil, want error")
			}
			if !strings.Contains(err.Error(), path) {
				t.Errorf("Load() error = %q, want it to include config path %q", err, path)
			}
			if tt.wantSubstr != "" && !strings.Contains(err.Error(), tt.wantSubstr) {
				t.Errorf("Load() error = %q, want it to include %q", err, tt.wantSubstr)
			}
		})
	}
}

func TestLoadPreservesRouteParams(t *testing.T) {
	paramsJSON := `{"workspace":"ops","cwd":"/tmp/work","nested":{"a":[1,2]}}`
	path := writeConfigFile(t, `{
		"listen_addr": "127.0.0.1:9099",
		"grafana": {"hmac_secret": "secret"},
		"routes": [
			{
				"match": {"status": "firing", "labels.severity": "critical"},
				"action": "spawn_agent",
				"params": `+paramsJSON+`
			},
			{
				"action": "spawn_agent"
			}
		]
	}`)

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if len(cfg.Routes) != 2 {
		t.Fatalf("len(Routes) = %d, want 2", len(cfg.Routes))
	}

	wantMatch := map[string]string{"status": "firing", "labels.severity": "critical"}
	if !reflect.DeepEqual(cfg.Routes[0].Match, wantMatch) {
		t.Errorf("Routes[0].Match = %#v, want %#v", cfg.Routes[0].Match, wantMatch)
	}
	if cfg.Routes[1].Match != nil {
		t.Errorf("Routes[1].Match = %#v, want nil catch-all", cfg.Routes[1].Match)
	}

	var gotParams, wantParams map[string]any
	if err := json.Unmarshal(cfg.Routes[0].Params, &gotParams); err != nil {
		t.Fatalf("unmarshal stored params %q: %v", cfg.Routes[0].Params, err)
	}
	if err := json.Unmarshal([]byte(paramsJSON), &wantParams); err != nil {
		t.Fatalf("unmarshal expected params: %v", err)
	}
	if !reflect.DeepEqual(gotParams, wantParams) {
		t.Errorf("Routes[0].Params decoded = %#v, want %#v", gotParams, wantParams)
	}
	if len(cfg.Routes[1].Params) != 0 {
		t.Errorf("Routes[1].Params = %q, want empty", cfg.Routes[1].Params)
	}
}

func TestLoadAgentOriginDir(t *testing.T) {
	t.Run("absolute path trimmed", func(t *testing.T) {
		path := writeConfigFile(t, `{
			"listen_addr": "127.0.0.1:9099",
			"grafana": {"hmac_secret": "secret"},
			"routes": [{"action": "spawn_agent"}],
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

	t.Run("missing key disables origin recording", func(t *testing.T) {
		path := writeConfigFile(t, `{
			"listen_addr": "127.0.0.1:9099",
			"grafana": {"hmac_secret": "secret"},
			"routes": [{"action": "spawn_agent"}]
		}`)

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
			"listen_addr": "127.0.0.1:9099",
			"grafana": {"hmac_secret": "secret"},
			"routes": [{"action": "spawn_agent"}],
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
		"listen_addr": "127.0.0.1:9099",
		"grafana": {"hmac_secret": "secret"},
		"routes": [{"action": "spawn_agent"}],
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

func TestLoadSecretNotInError(t *testing.T) {
	const secret = "super-secret-hmac-value-12345"
	path := writeConfigFile(t, `{
		"listen_addr": "127.0.0.1:9099",
		"webhook_path": "webhooks/grafana",
		"grafana": {"hmac_secret": "`+secret+`"},
		"routes": [{"action": "spawn_agent"}]
	}`)

	_, err := Load(path)
	if err == nil {
		t.Fatal("Load() error = nil, want error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("Load() error leaks hmac_secret: %q", err)
	}
}
