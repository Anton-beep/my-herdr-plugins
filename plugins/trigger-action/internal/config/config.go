package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
)

// Config holds the trigger-action settings rendered by Ansible into config.json.
type Config struct {
	ListenAddr  string  `json:"listen_addr"`
	WebhookPath string  `json:"webhook_path"`
	Grafana     Grafana `json:"grafana"`
	Routes      []Route `json:"routes"`
}

// Grafana holds webhook signature and timestamp verification settings.
type Grafana struct {
	HMACSecret              string `json:"hmac_secret"`
	SignatureHeader         string `json:"signature_header"`
	TimestampHeader         string `json:"timestamp_header"`
	TimestampMaxSkewSeconds int    `json:"timestamp_max_skew_seconds"`
}

// Route maps exact event field values to an action and its raw parameters.
type Route struct {
	Match  map[string]string `json:"match"`
	Action string            `json:"action"`
	Params json.RawMessage   `json:"params"`
}

// Load reads config.json from path, applies defaults, validates required fields,
// and never includes hmac_secret in errors.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}

	var cfg Config
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", path, err)
	}

	var trailing json.RawMessage
	switch err := dec.Decode(&trailing); {
	case err == io.EOF:
	case err != nil:
		return Config{}, fmt.Errorf("parse config %s: trailing data: %w", path, err)
	default:
		return Config{}, fmt.Errorf("parse config %s: unexpected trailing JSON value", path)
	}

	cfg.ListenAddr = strings.TrimSpace(cfg.ListenAddr)
	cfg.WebhookPath = strings.TrimSpace(cfg.WebhookPath)
	cfg.Grafana.HMACSecret = strings.TrimSpace(cfg.Grafana.HMACSecret)
	cfg.Grafana.SignatureHeader = strings.TrimSpace(cfg.Grafana.SignatureHeader)
	cfg.Grafana.TimestampHeader = strings.TrimSpace(cfg.Grafana.TimestampHeader)
	for i := range cfg.Routes {
		cfg.Routes[i].Action = strings.TrimSpace(cfg.Routes[i].Action)
	}

	if cfg.WebhookPath == "" {
		cfg.WebhookPath = "/webhooks/grafana"
	}
	if cfg.Grafana.SignatureHeader == "" {
		cfg.Grafana.SignatureHeader = "X-Grafana-Alerting-Signature"
	}
	if cfg.Grafana.TimestampMaxSkewSeconds == 0 {
		cfg.Grafana.TimestampMaxSkewSeconds = 300
	}
	if cfg.Grafana.TimestampMaxSkewSeconds < 0 {
		return Config{}, fmt.Errorf("config %s: grafana.timestamp_max_skew_seconds must not be negative", path)
	}

	if cfg.ListenAddr == "" {
		return Config{}, fmt.Errorf("config %s: missing listen_addr", path)
	}
	if cfg.Grafana.HMACSecret == "" {
		return Config{}, fmt.Errorf("config %s: missing grafana.hmac_secret", path)
	}
	if !strings.HasPrefix(cfg.WebhookPath, "/") {
		return Config{}, fmt.Errorf("config %s: webhook_path must start with /", path)
	}
	if len(cfg.Routes) == 0 {
		return Config{}, fmt.Errorf("config %s: routes must contain at least one route", path)
	}
	for i, route := range cfg.Routes {
		if route.Action == "" {
			return Config{}, fmt.Errorf("config %s: routes[%d].action must not be empty", path, i)
		}
		for key := range route.Match {
			if strings.TrimSpace(key) == "" {
				return Config{}, fmt.Errorf("config %s: routes[%d].match contains an empty key", path, i)
			}
		}
	}

	return cfg, nil
}
