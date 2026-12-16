package notify

import (
	"context"
	"fmt"

	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/herdr"
)

// Sender delivers a Telegram message using the configured bot credentials.
type Sender interface {
	SendMessage(ctx context.Context, token, chatID, text string) error
}

// Handle parses a Herdr event and sends a Telegram notification when the event
// reports agent completion. Non-done events are ignored without parsing context.
func Handle(ctx context.Context, cfg config.Config, eventJSON, contextJSON string, sender Sender) (bool, error) {
	event, err := herdr.ParseEvent(eventJSON)
	if err != nil {
		return false, err
	}
	if !herdr.ShouldNotify(event) {
		return false, nil
	}

	herdrContext, err := herdr.ParseContext(contextJSON)
	if err != nil {
		return false, err
	}

	message := herdr.FormatMessage(event, herdrContext)
	if err := sender.SendMessage(ctx, cfg.TelegramBotToken, cfg.TelegramChatID, message); err != nil {
		return false, fmt.Errorf("send telegram message: %w", err)
	}

	return true, nil
}
