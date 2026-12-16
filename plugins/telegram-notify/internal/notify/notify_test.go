package notify

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/config"
)

type recordedCall struct {
	token  string
	chatID string
	text   string
}

type recordingSender struct {
	calls []recordedCall
	err   error
}

func (s *recordingSender) SendMessage(ctx context.Context, token, chatID, text string) error {
	s.calls = append(s.calls, recordedCall{token: token, chatID: chatID, text: text})
	return s.err
}

func TestHandleSendsForDone(t *testing.T) {
	sender := &recordingSender{}
	cfg := config.Config{TelegramBotToken: "token-1", TelegramChatID: "chat-1"}
	eventJSON := `{"event":"agent_status","data":{"agent_status":"done","display_agent":"Pi","agent":"pi-cli"}}`
	contextJSON := `{"workspace_label":"project","tab_label":"agent"}`

	sent, err := Handle(context.Background(), cfg, eventJSON, contextJSON, sender)
	if err != nil {
		t.Fatalf("Handle() error = %v, want nil", err)
	}
	if !sent {
		t.Fatal("Handle() sent = false, want true")
	}
	if len(sender.calls) != 1 {
		t.Fatalf("sender calls = %d, want 1", len(sender.calls))
	}

	want := recordedCall{token: "token-1", chatID: "chat-1", text: "✅ Pi finished\nproject · agent"}
	if sender.calls[0] != want {
		t.Errorf("sender call = %+v, want %+v", sender.calls[0], want)
	}
}

func TestHandleIgnoresNonDone(t *testing.T) {
	for _, status := range []string{"idle", "working", "blocked", "unknown"} {
		t.Run(status, func(t *testing.T) {
			sender := &recordingSender{}
			cfg := config.Config{TelegramBotToken: "token-1", TelegramChatID: "chat-1"}
			eventJSON := `{"event":"agent_status","data":{"agent_status":"` + status + `"}}`

			sent, err := Handle(context.Background(), cfg, eventJSON, "not json", sender)
			if err != nil {
				t.Fatalf("Handle() error = %v, want nil", err)
			}
			if sent {
				t.Error("Handle() sent = true, want false")
			}
			if len(sender.calls) != 0 {
				t.Errorf("sender calls = %d, want 0", len(sender.calls))
			}
		})
	}
}

func TestHandleRejectsMalformedEvent(t *testing.T) {
	sender := &recordingSender{}
	cfg := config.Config{TelegramBotToken: "token-1", TelegramChatID: "chat-1"}

	sent, err := Handle(context.Background(), cfg, "{", `{}`, sender)
	if err == nil {
		t.Fatal("Handle() error = nil, want non-nil")
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender calls = %d, want 0", len(sender.calls))
	}
}

func TestHandleRejectsMalformedContextForDone(t *testing.T) {
	sender := &recordingSender{}
	cfg := config.Config{TelegramBotToken: "token-1", TelegramChatID: "chat-1"}
	eventJSON := `{"event":"agent_status","data":{"agent_status":"done","display_agent":"Pi"}}`

	sent, err := Handle(context.Background(), cfg, eventJSON, "{", sender)
	if err == nil {
		t.Fatal("Handle() error = nil, want non-nil")
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender calls = %d, want 0", len(sender.calls))
	}
}

func TestHandlePropagatesSenderError(t *testing.T) {
	sender := &recordingSender{err: errors.New("boom")}
	cfg := config.Config{TelegramBotToken: "token-1", TelegramChatID: "chat-1"}
	eventJSON := `{"event":"agent_status","data":{"agent_status":"done","display_agent":"Pi"}}`

	sent, err := Handle(context.Background(), cfg, eventJSON, `{}`, sender)
	if err == nil {
		t.Fatal("Handle() error = nil, want non-nil")
	}
	if !strings.Contains(err.Error(), "boom") {
		t.Errorf("Handle() error = %q, want it to contain %q", err.Error(), "boom")
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if len(sender.calls) != 1 {
		t.Errorf("sender calls = %d, want 1", len(sender.calls))
	}
}
