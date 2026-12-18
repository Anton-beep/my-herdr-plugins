package notify

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/herdr"
	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/transcript"
	"github.com/Anton-beep/my-herdr-plugins/shared/agentorigin"
	"github.com/Anton-beep/my-herdr-plugins/shared/agentoutput"
	"github.com/Anton-beep/my-herdr-plugins/shared/telegram"
)

// DefaultDelay is how long a done or blocked notification is delayed before rechecking and sending.
const DefaultDelay = 5 * time.Minute

// Sender delivers a Telegram message using the configured bot credentials.
type Sender interface {
	SendMessage(ctx context.Context, token, chatID, text string) error
}

// AgentStatusReader reads an agent's current status from Herdr.
type AgentStatusReader interface {
	AgentState(ctx context.Context, paneID string) (herdr.AgentState, error)
}

// AgentOutputReader reads recent agent terminal output.
type AgentOutputReader interface {
	Read(ctx context.Context, paneID string, lines int) (string, error)
}

// AgentOriginStore looks up and consumes trigger origin records by pane ID.
type AgentOriginStore interface {
	Get(paneID string) (agentorigin.Origin, bool, error)
	Delete(paneID string) error
}

// AgentScreenReader reads an agent pane's recent terminal output from Herdr.
type AgentScreenReader interface {
	AgentScreen(ctx context.Context, paneID string) (string, error)
}

// Handler delays done and blocked notifications and rechecks Herdr before sending.
type Handler struct {
	Sender         Sender
	Agents         AgentStatusReader
	Outputs        AgentOutputReader
	Origins        AgentOriginStore
	Screens        AgentScreenReader
	ReadTranscript func(path string) (transcript.Messages, error)
	Delay          time.Duration
	Sleep          func(ctx context.Context, delay time.Duration) error
	Logf           func(format string, args ...any)
}

// Handle parses a Herdr event and sends a Telegram notification when the event
// reports an accepted agent status that remains unchanged and unseen after the delay.
func (h *Handler) Handle(ctx context.Context, cfg config.Config, eventJSON, contextJSON string) (bool, error) {
	event, err := herdr.ParseEvent(eventJSON)
	if err != nil {
		return false, err
	}
	if !herdr.ShouldNotify(event) {
		return false, nil
	}

	paneID := strings.TrimSpace(event.Data.PaneID)
	if paneID == "" {
		return false, errors.New("herdr event: missing pane_id")
	}

	herdrContext, err := herdr.ParseContext(contextJSON)
	if err != nil {
		return false, err
	}

	initial, err := h.readAgentState(ctx, paneID)
	if errors.Is(err, herdr.ErrAgentNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !herdr.SameStatus(initial.Status, event.Data.AgentStatus) {
		return false, nil
	}

	if err := h.wait(ctx, h.Delay); err != nil {
		return false, fmt.Errorf("wait before notification: %w", err)
	}

	current, err := h.readAgentState(ctx, paneID)
	if errors.Is(err, herdr.ErrAgentNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !herdr.SameStatus(current.Status, event.Data.AgentStatus) || current.StateChangeSeq != initial.StateChangeSeq {
		return false, nil
	}

	if h.Sender == nil {
		return false, errors.New("telegram sender is not configured")
	}

	isDone := herdr.IsDone(event.Data.AgentStatus)
	details := h.collectDetails(ctx, event, paneID, current)
	message := herdr.FormatMessage(event, herdrContext, current, details)
	hasOrigin := false
	if h.Origins != nil {
		origin, found, err := h.Origins.Get(paneID)
		if err != nil {
			h.logf("read agent origin for %s: %v", paneID, err)
		} else if found {
			hasOrigin = true
			var output string
			if isDone && h.Outputs != nil {
				raw, err := h.Outputs.Read(ctx, paneID, agentoutput.DefaultLines)
				if err != nil {
					h.logf("read agent output for %s: %v", paneID, err)
				} else {
					output = strings.TrimSpace(raw)
				}
			}
			message = enrichMessage(message, origin, output)
		}
	}

	for _, chunk := range telegram.SplitMessage(message) {
		if err := h.Sender.SendMessage(ctx, cfg.TelegramBotToken, cfg.TelegramChatID, chunk); err != nil {
			return false, fmt.Errorf("send telegram message: %w", err)
		}
	}

	if hasOrigin && isDone {
		if err := h.Origins.Delete(paneID); err != nil {
			h.logf("delete agent origin for %s: %v", paneID, err)
		}
	}

	return true, nil
}

func (h *Handler) collectDetails(ctx context.Context, event herdr.Event, paneID string, state herdr.AgentState) herdr.Details {
	var details herdr.Details
	if strings.EqualFold(strings.TrimSpace(state.Session.Kind), "path") {
		path := strings.TrimSpace(state.Session.Value)
		if path != "" && h.ReadTranscript != nil {
			if messages, err := h.ReadTranscript(path); err == nil {
				details.Task = messages.Task
				details.LastMessage = messages.LastMessage
			}
		}
	}
	if (herdr.IsBlocked(event.Data.AgentStatus) || details.LastMessage == "") && h.Screens != nil {
		if screen, err := h.Screens.AgentScreen(ctx, paneID); err == nil {
			details.Screen = screen
		}
	}
	return details
}

func (h *Handler) logf(format string, args ...any) {
	if h.Logf != nil {
		h.Logf(format, args...)
	}
}

func (h *Handler) readAgentState(ctx context.Context, paneID string) (herdr.AgentState, error) {
	if h.Agents == nil {
		return herdr.AgentState{}, errors.New("agent status reader is not configured")
	}
	state, err := h.Agents.AgentState(ctx, paneID)
	if err != nil {
		if errors.Is(err, herdr.ErrAgentNotFound) {
			return herdr.AgentState{}, herdr.ErrAgentNotFound
		}
		return herdr.AgentState{}, fmt.Errorf("read herdr agent state: %w", err)
	}
	return state, nil
}

func (h *Handler) wait(ctx context.Context, delay time.Duration) error {
	if h.Sleep != nil {
		return h.Sleep(ctx, delay)
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
