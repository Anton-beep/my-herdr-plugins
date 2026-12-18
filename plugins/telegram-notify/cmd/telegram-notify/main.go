package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/herdrcli"
	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/notify"
	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/transcript"
	"github.com/Anton-beep/my-herdr-plugins/shared/agentorigin"
	"github.com/Anton-beep/my-herdr-plugins/shared/agentoutput"
	"github.com/Anton-beep/my-herdr-plugins/shared/telegram"
)

func main() {
	log.SetFlags(0)
	log.SetPrefix("telegram-notify: ")
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

func run() error {
	configDir := os.Getenv("HERDR_PLUGIN_CONFIG_DIR")
	if configDir == "" {
		return errors.New("HERDR_PLUGIN_CONFIG_DIR is not set")
	}

	cfg, err := config.Load(filepath.Join(configDir, "config.json"))
	if err != nil {
		return err
	}

	client := herdrcli.NewClient()
	handler := &notify.Handler{
		Sender:         telegram.NewClient(),
		Agents:         client,
		Screens:        client,
		ReadTranscript: transcript.Read,
		Delay:          notify.DefaultDelay,
		Logf:           log.Printf,
	}
	if cfg.AgentOriginDir != "" {
		handler.Origins = &agentorigin.Store{Dir: cfg.AgentOriginDir}
		handler.Outputs = agentoutput.NewReader(os.Getenv("HERDR_BIN_PATH"))
	}
	_, err = handler.Handle(
		context.Background(),
		cfg,
		os.Getenv("HERDR_PLUGIN_EVENT_JSON"),
		os.Getenv("HERDR_PLUGIN_CONTEXT_JSON"),
	)
	return err
}
