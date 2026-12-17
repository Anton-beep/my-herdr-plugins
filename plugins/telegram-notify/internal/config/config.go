package config

import (
	"fmt"
	"strings"

	"github.com/Anton-beep/my-herdr-plugins/shared/configfile"
)

// Config holds the Telegram credentials rendered by Ansible into config.json.
type Config struct {
	TelegramBotToken string `json:"telegram_bot_token"`
	TelegramChatID   string `json:"telegram_chat_id"`
}

// Load reads config.json from path, trims credential whitespace, and rejects
// missing credentials without echoing their values in errors.
func Load(path string) (Config, error) {
	data, err := configfile.Read(path)
	if err != nil {
		return Config{}, err
	}

	var cfg Config
	if err := configfile.Decode(path, data, &cfg); err != nil {
		return Config{}, err
	}

	cfg.TelegramBotToken = strings.TrimSpace(cfg.TelegramBotToken)
	cfg.TelegramChatID = strings.TrimSpace(cfg.TelegramChatID)

	if cfg.TelegramBotToken == "" {
		return Config{}, fmt.Errorf("config %s: missing telegram_bot_token", path)
	}
	if cfg.TelegramChatID == "" {
		return Config{}, fmt.Errorf("config %s: missing telegram_chat_id", path)
	}

	return cfg, nil
}
