package notify

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/herdr"
	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/transcript"
)

const doneEventJSON = `{"event":"agent_status","data":{"agent_status":"done","pane_id":"pane-1","display_agent":"Pi","agent":"pi-cli"}}`

const blockedEventJSON = `{"event":"agent_status","data":{"agent_status":"blocked","pane_id":"pane-1","display_agent":"Pi","agent":"pi-cli"}}`

type recordedCall struct {
	token  string
	chatID string
	text   string
}

type recordingSender struct {
	calls  []recordedCall
	err    error
	events *[]string
}

func (s *recordingSender) SendMessage(ctx context.Context, token, chatID, text string) error {
	s.calls = append(s.calls, recordedCall{token: token, chatID: chatID, text: text})
	if s.events != nil {
		*s.events = append(*s.events, "send")
	}
	return s.err
}

type agentStateResult struct {
	state herdr.AgentState
	err   error
}

type recordingAgents struct {
	results []agentStateResult
	calls   []string
	events  *[]string
}

func (a *recordingAgents) AgentState(ctx context.Context, paneID string) (herdr.AgentState, error) {
	a.calls = append(a.calls, paneID)
	if a.events != nil {
		*a.events = append(*a.events, "state")
	}
	index := len(a.calls) - 1
	if index >= len(a.results) {
		return herdr.AgentState{}, errors.New("unexpected AgentState call")
	}
	result := a.results[index]
	return result.state, result.err
}

func TestHandleSendsForDoneAfterDelay(t *testing.T) {
	events := []string{}
	sender := &recordingSender{events: &events}
	agents := &recordingAgents{
		events: &events,
		results: []agentStateResult{
			{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
			{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
		},
	}
	var waited time.Duration
	handler := &Handler{
		Sender: sender,
		Agents: agents,
		Delay:  DefaultDelay,
		Sleep: func(ctx context.Context, d time.Duration) error {
			events = append(events, "sleep")
			waited = d
			return nil
		},
	}
	cfg := config.Config{TelegramBotToken: "token-1", TelegramChatID: "chat-1"}
	contextJSON := `{"workspace_label":"project","tab_label":"agent"}`

	sent, err := handler.Handle(context.Background(), cfg, doneEventJSON, contextJSON)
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
	if DefaultDelay != 5*time.Minute {
		t.Errorf("DefaultDelay = %v, want %v", DefaultDelay, 5*time.Minute)
	}
	if waited != DefaultDelay {
		t.Errorf("sleep duration = %v, want %v", waited, DefaultDelay)
	}
	if len(agents.calls) != 2 || agents.calls[0] != "pane-1" || agents.calls[1] != "pane-1" {
		t.Errorf("agent state calls = %v, want two reads for pane-1", agents.calls)
	}
	wantEvents := []string{"state", "sleep", "state", "send"}
	if strings.Join(events, ",") != strings.Join(wantEvents, ",") {
		t.Errorf("event order = %v, want %v", events, wantEvents)
	}
}

func TestHandleIgnoresUnacceptedStatuses(t *testing.T) {
	for _, status := range []string{"idle", "working", "unknown"} {
		t.Run(status, func(t *testing.T) {
			sender := &recordingSender{}
			agents := &recordingAgents{}
			slept := false
			handler := &Handler{
				Sender: sender,
				Agents: agents,
				Delay:  DefaultDelay,
				Sleep: func(ctx context.Context, d time.Duration) error {
					slept = true
					return nil
				},
			}
			eventJSON := `{"event":"agent_status","data":{"agent_status":"` + status + `"}}`

			sent, err := handler.Handle(context.Background(), config.Config{}, eventJSON, "not json")
			if err != nil {
				t.Fatalf("Handle() error = %v, want nil", err)
			}
			if sent {
				t.Error("Handle() sent = true, want false")
			}
			if len(sender.calls) != 0 {
				t.Errorf("sender calls = %d, want 0", len(sender.calls))
			}
			if len(agents.calls) != 0 {
				t.Errorf("agent state calls = %d, want 0", len(agents.calls))
			}
			if slept {
				t.Error("Handle() slept = true, want false")
			}
		})
	}
}

func TestHandleRejectsMalformedEvent(t *testing.T) {
	sender := &recordingSender{}
	agents := &recordingAgents{}
	handler := &Handler{Sender: sender, Agents: agents, Delay: DefaultDelay}

	sent, err := handler.Handle(context.Background(), config.Config{}, "{", `{}`)
	if err == nil {
		t.Fatal("Handle() error = nil, want non-nil")
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender calls = %d, want 0", len(sender.calls))
	}
	if len(agents.calls) != 0 {
		t.Errorf("agent state calls = %d, want 0", len(agents.calls))
	}
}

func TestHandleRejectsMalformedContextForDone(t *testing.T) {
	sender := &recordingSender{}
	agents := &recordingAgents{}
	handler := &Handler{Sender: sender, Agents: agents, Delay: DefaultDelay}

	sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, "{")
	if err == nil {
		t.Fatal("Handle() error = nil, want non-nil")
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender calls = %d, want 0", len(sender.calls))
	}
	if len(agents.calls) != 0 {
		t.Errorf("agent state calls = %d, want 0", len(agents.calls))
	}
}

func TestHandleRejectsMissingPaneIDForDone(t *testing.T) {
	sender := &recordingSender{}
	agents := &recordingAgents{}
	handler := &Handler{Sender: sender, Agents: agents, Delay: DefaultDelay}
	eventJSON := `{"event":"agent_status","data":{"agent_status":"done","display_agent":"Pi"}}`

	sent, err := handler.Handle(context.Background(), config.Config{}, eventJSON, `{}`)
	if err == nil {
		t.Fatal("Handle() error = nil, want non-nil")
	}
	if !strings.Contains(err.Error(), "pane_id") {
		t.Errorf("Handle() error = %q, want it to mention pane_id", err)
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender calls = %d, want 0", len(sender.calls))
	}
}

func TestHandleSkipsWhenAlreadySeenBeforeWait(t *testing.T) {
	sender := &recordingSender{}
	agents := &recordingAgents{results: []agentStateResult{
		{state: herdr.AgentState{Status: "idle", StateChangeSeq: 8}},
	}}
	slept := false
	handler := &Handler{
		Sender: sender,
		Agents: agents,
		Delay:  DefaultDelay,
		Sleep: func(ctx context.Context, d time.Duration) error {
			slept = true
			return nil
		},
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{}`)
	if err != nil {
		t.Fatalf("Handle() error = %v, want nil", err)
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if len(agents.calls) != 1 {
		t.Errorf("agent state calls = %d, want 1", len(agents.calls))
	}
	if slept {
		t.Error("Handle() slept = true, want false")
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender calls = %d, want 0", len(sender.calls))
	}
}

func TestHandleSkipsWhenUnacceptedStatusAfterDelay(t *testing.T) {
	sender := &recordingSender{}
	agents := &recordingAgents{results: []agentStateResult{
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
		{state: herdr.AgentState{Status: "idle", StateChangeSeq: 8}},
	}}
	slept := false
	handler := &Handler{
		Sender: sender,
		Agents: agents,
		Delay:  DefaultDelay,
		Sleep: func(ctx context.Context, d time.Duration) error {
			slept = true
			return nil
		},
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{}`)
	if err != nil {
		t.Fatalf("Handle() error = %v, want nil", err)
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if !slept {
		t.Error("Handle() slept = false, want true")
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender calls = %d, want 0", len(sender.calls))
	}
}

func TestHandleSkipsWhenStateChangeSeqChanges(t *testing.T) {
	sender := &recordingSender{}
	agents := &recordingAgents{results: []agentStateResult{
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 8}},
	}}
	handler := &Handler{
		Sender: sender,
		Agents: agents,
		Delay:  DefaultDelay,
		Sleep:  func(ctx context.Context, d time.Duration) error { return nil },
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{}`)
	if err != nil {
		t.Fatalf("Handle() error = %v, want nil", err)
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender calls = %d, want 0", len(sender.calls))
	}
}

func TestHandleSkipsWhenAgentNotFound(t *testing.T) {
	t.Run("before wait", func(t *testing.T) {
		sender := &recordingSender{}
		agents := &recordingAgents{results: []agentStateResult{
			{err: herdr.ErrAgentNotFound},
		}}
		handler := &Handler{
			Sender: sender,
			Agents: agents,
			Delay:  DefaultDelay,
			Sleep:  func(ctx context.Context, d time.Duration) error { return errors.New("unexpected sleep") },
		}

		sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{}`)
		if err != nil {
			t.Fatalf("Handle() error = %v, want nil", err)
		}
		if sent || len(sender.calls) != 0 {
			t.Errorf("sent = %v, sender calls = %d, want false and 0", sent, len(sender.calls))
		}
	})

	t.Run("after wait", func(t *testing.T) {
		sender := &recordingSender{}
		agents := &recordingAgents{results: []agentStateResult{
			{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
			{err: herdr.ErrAgentNotFound},
		}}
		handler := &Handler{
			Sender: sender,
			Agents: agents,
			Delay:  DefaultDelay,
			Sleep:  func(ctx context.Context, d time.Duration) error { return nil },
		}

		sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{}`)
		if err != nil {
			t.Fatalf("Handle() error = %v, want nil", err)
		}
		if sent || len(sender.calls) != 0 {
			t.Errorf("sent = %v, sender calls = %d, want false and 0", sent, len(sender.calls))
		}
	})
}

func TestHandlePropagatesAgentStateErrors(t *testing.T) {
	t.Run("initial read", func(t *testing.T) {
		sender := &recordingSender{}
		agents := &recordingAgents{results: []agentStateResult{{err: errors.New("herdr unavailable")}}}
		handler := &Handler{
			Sender: sender,
			Agents: agents,
			Delay:  DefaultDelay,
			Sleep:  func(ctx context.Context, d time.Duration) error { return errors.New("unexpected sleep") },
		}

		sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{}`)
		if err == nil || !strings.Contains(err.Error(), "herdr unavailable") {
			t.Fatalf("Handle() error = %v, want it to include %q", err, "herdr unavailable")
		}
		if sent || len(sender.calls) != 0 {
			t.Errorf("sent = %v, sender calls = %d, want false and 0", sent, len(sender.calls))
		}
	})

	t.Run("second read", func(t *testing.T) {
		sender := &recordingSender{}
		agents := &recordingAgents{results: []agentStateResult{
			{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
			{err: errors.New("herdr unavailable")},
		}}
		handler := &Handler{
			Sender: sender,
			Agents: agents,
			Delay:  DefaultDelay,
			Sleep:  func(ctx context.Context, d time.Duration) error { return nil },
		}

		sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{}`)
		if err == nil || !strings.Contains(err.Error(), "herdr unavailable") {
			t.Fatalf("Handle() error = %v, want it to include %q", err, "herdr unavailable")
		}
		if sent || len(sender.calls) != 0 {
			t.Errorf("sent = %v, sender calls = %d, want false and 0", sent, len(sender.calls))
		}
	})
}

func TestHandlePropagatesSleepError(t *testing.T) {
	sender := &recordingSender{}
	agents := &recordingAgents{results: []agentStateResult{
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
	}}
	handler := &Handler{
		Sender: sender,
		Agents: agents,
		Delay:  DefaultDelay,
		Sleep:  func(ctx context.Context, d time.Duration) error { return context.Canceled },
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{}`)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Handle() error = %v, want context.Canceled", err)
	}
	if sent || len(sender.calls) != 0 {
		t.Errorf("sent = %v, sender calls = %d, want false and 0", sent, len(sender.calls))
	}
	if len(agents.calls) != 1 {
		t.Errorf("agent state calls = %d, want 1", len(agents.calls))
	}
}

func TestHandlePropagatesSenderError(t *testing.T) {
	sender := &recordingSender{err: errors.New("boom")}
	agents := &recordingAgents{results: []agentStateResult{
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
	}}
	handler := &Handler{
		Sender: sender,
		Agents: agents,
		Delay:  DefaultDelay,
		Sleep:  func(ctx context.Context, d time.Duration) error { return nil },
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{}`)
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

func TestHandleSendsForBlockedAfterDelay(t *testing.T) {
	events := []string{}
	sender := &recordingSender{events: &events}
	agents := &recordingAgents{
		events: &events,
		results: []agentStateResult{
			{state: herdr.AgentState{Status: "blocked", StateChangeSeq: 9}},
			{state: herdr.AgentState{Status: "blocked", StateChangeSeq: 9}},
		},
	}
	var waited time.Duration
	handler := &Handler{
		Sender: sender,
		Agents: agents,
		Delay:  DefaultDelay,
		Sleep: func(ctx context.Context, d time.Duration) error {
			events = append(events, "sleep")
			waited = d
			return nil
		},
	}
	cfg := config.Config{TelegramBotToken: "token-1", TelegramChatID: "chat-1"}
	contextJSON := `{"workspace_label":"project","tab_label":"agent"}`

	sent, err := handler.Handle(context.Background(), cfg, blockedEventJSON, contextJSON)
	if err != nil {
		t.Fatalf("Handle() error = %v, want nil", err)
	}
	if !sent {
		t.Fatal("Handle() sent = false, want true")
	}
	if len(sender.calls) != 1 {
		t.Fatalf("sender calls = %d, want 1", len(sender.calls))
	}

	want := recordedCall{token: "token-1", chatID: "chat-1", text: "⚠️ Pi blocked\nproject · agent"}
	if sender.calls[0] != want {
		t.Errorf("sender call = %+v, want %+v", sender.calls[0], want)
	}
	if waited != DefaultDelay {
		t.Errorf("sleep duration = %v, want %v", waited, DefaultDelay)
	}
	if len(agents.calls) != 2 || agents.calls[0] != "pane-1" || agents.calls[1] != "pane-1" {
		t.Errorf("agent state calls = %v, want two reads for pane-1", agents.calls)
	}
	wantEvents := []string{"state", "sleep", "state", "send"}
	if strings.Join(events, ",") != strings.Join(wantEvents, ",") {
		t.Errorf("event order = %v, want %v", events, wantEvents)
	}
}

func TestHandleSkipsBlockedWhenNotBlockedBeforeWait(t *testing.T) {
	sender := &recordingSender{}
	agents := &recordingAgents{results: []agentStateResult{
		{state: herdr.AgentState{Status: "idle", StateChangeSeq: 8}},
	}}
	slept := false
	handler := &Handler{
		Sender: sender,
		Agents: agents,
		Delay:  DefaultDelay,
		Sleep: func(ctx context.Context, d time.Duration) error {
			slept = true
			return nil
		},
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, blockedEventJSON, `{}`)
	if err != nil {
		t.Fatalf("Handle() error = %v, want nil", err)
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if len(agents.calls) != 1 {
		t.Errorf("agent state calls = %d, want 1", len(agents.calls))
	}
	if slept {
		t.Error("Handle() slept = true, want false")
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender calls = %d, want 0", len(sender.calls))
	}
}

func TestHandleSkipsBlockedWhenChangedAfterWait(t *testing.T) {
	tests := []struct {
		name    string
		initial herdr.AgentState
		final   herdr.AgentState
	}{
		{
			name:    "status changed",
			initial: herdr.AgentState{Status: "blocked", StateChangeSeq: 9},
			final:   herdr.AgentState{Status: "working", StateChangeSeq: 9},
		},
		{
			name:    "state change seq changed",
			initial: herdr.AgentState{Status: "blocked", StateChangeSeq: 9},
			final:   herdr.AgentState{Status: "blocked", StateChangeSeq: 10},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sender := &recordingSender{}
			agents := &recordingAgents{results: []agentStateResult{
				{state: tc.initial},
				{state: tc.final},
			}}
			sleeps := 0
			handler := &Handler{
				Sender: sender,
				Agents: agents,
				Delay:  DefaultDelay,
				Sleep: func(ctx context.Context, d time.Duration) error {
					sleeps++
					return nil
				},
			}

			sent, err := handler.Handle(context.Background(), config.Config{}, blockedEventJSON, `{}`)
			if err != nil {
				t.Fatalf("Handle() error = %v, want nil", err)
			}
			if sleeps != 1 {
				t.Errorf("sleep calls = %d, want 1", sleeps)
			}
			if len(agents.calls) != 2 {
				t.Errorf("agent state calls = %d, want 2", len(agents.calls))
			}
			if len(sender.calls) != 0 {
				t.Errorf("sender calls = %d, want 0", len(sender.calls))
			}
			if sent {
				t.Error("Handle() sent = true, want false")
			}
		})
	}
}

func TestHandleSkipsBlockedWhenAgentNotFound(t *testing.T) {
	t.Run("before wait", func(t *testing.T) {
		sender := &recordingSender{}
		agents := &recordingAgents{results: []agentStateResult{
			{err: herdr.ErrAgentNotFound},
		}}
		slept := false
		handler := &Handler{
			Sender: sender,
			Agents: agents,
			Delay:  DefaultDelay,
			Sleep: func(ctx context.Context, d time.Duration) error {
				slept = true
				return nil
			},
		}

		sent, err := handler.Handle(context.Background(), config.Config{}, blockedEventJSON, `{}`)
		if err != nil {
			t.Fatalf("Handle() error = %v, want nil", err)
		}
		if sent {
			t.Error("Handle() sent = true, want false")
		}
		if slept {
			t.Error("Handle() slept = true, want false")
		}
		if len(sender.calls) != 0 {
			t.Errorf("sender calls = %d, want 0", len(sender.calls))
		}
	})

	t.Run("after wait", func(t *testing.T) {
		sender := &recordingSender{}
		agents := &recordingAgents{results: []agentStateResult{
			{state: herdr.AgentState{Status: "blocked", StateChangeSeq: 9}},
			{err: herdr.ErrAgentNotFound},
		}}
		handler := &Handler{
			Sender: sender,
			Agents: agents,
			Delay:  DefaultDelay,
			Sleep:  func(ctx context.Context, d time.Duration) error { return nil },
		}

		sent, err := handler.Handle(context.Background(), config.Config{}, blockedEventJSON, `{}`)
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

func TestHandleRejectsMalformedContextForBlocked(t *testing.T) {
	sender := &recordingSender{}
	agents := &recordingAgents{}
	handler := &Handler{Sender: sender, Agents: agents, Delay: DefaultDelay}

	sent, err := handler.Handle(context.Background(), config.Config{}, blockedEventJSON, "{")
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

func TestHandleRejectsMissingPaneIDForBlocked(t *testing.T) {
	sender := &recordingSender{}
	agents := &recordingAgents{}
	handler := &Handler{Sender: sender, Agents: agents, Delay: DefaultDelay}
	eventJSON := `{"event":"agent_status","data":{"agent_status":"blocked","display_agent":"Pi"}}`

	sent, err := handler.Handle(context.Background(), config.Config{}, eventJSON, `{}`)
	if err == nil {
		t.Fatal("Handle() error = nil, want non-nil")
	}
	if !strings.Contains(err.Error(), "pane_id") {
		t.Errorf("Handle() error = %q, want it to mention pane_id", err)
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if len(sender.calls) != 0 {
		t.Errorf("sender calls = %d, want 0", len(sender.calls))
	}
}

type recordingScreens struct {
	screen string
	err    error
	calls  []string
}

func (s *recordingScreens) AgentScreen(ctx context.Context, paneID string) (string, error) {
	s.calls = append(s.calls, paneID)
	return s.screen, s.err
}

func TestHandleSendsDoneWithTranscriptDetails(t *testing.T) {
	events := []string{}
	sender := &recordingSender{events: &events}
	state := herdr.AgentState{
		Status:         "done",
		StateChangeSeq: 7,
		Cwd:            "/repo",
		Name:           "alert-1",
		Session:        herdr.AgentSession{Agent: "pi", Kind: "path", Value: "/tmp/session.jsonl"},
	}
	agents := &recordingAgents{events: &events, results: []agentStateResult{{state: state}, {state: state}}}
	screens := &recordingScreens{screen: "unused"}
	var paths []string
	handler := &Handler{
		Sender:  sender,
		Agents:  agents,
		Screens: screens,
		ReadTranscript: func(path string) (transcript.Messages, error) {
			paths = append(paths, path)
			return transcript.Messages{Task: "fix the build", LastMessage: "Implemented all tests"}, nil
		},
		Delay: DefaultDelay,
		Sleep: func(ctx context.Context, d time.Duration) error {
			events = append(events, "sleep")
			return nil
		},
	}

	sent, err := handler.Handle(context.Background(), config.Config{TelegramBotToken: "token-1", TelegramChatID: "chat-1"}, doneEventJSON, `{"workspace_label":"project","tab_label":"agent"}`)
	if err != nil {
		t.Fatalf("Handle() error = %v, want nil", err)
	}
	if !sent || len(sender.calls) != 1 {
		t.Fatalf("sent = %v, sender calls = %d, want true and 1", sent, len(sender.calls))
	}
	want := "✅ Pi finished\nproject · agent\nProject: /repo\nName: alert-1\nTask: fix the build\nReply: Implemented all tests"
	if sender.calls[0].text != want {
		t.Errorf("message = %q, want %q", sender.calls[0].text, want)
	}
	if len(paths) != 1 || paths[0] != "/tmp/session.jsonl" {
		t.Errorf("transcript paths = %v, want [/tmp/session.jsonl]", paths)
	}
	if len(screens.calls) != 0 {
		t.Errorf("screen calls = %v, want none", screens.calls)
	}
}

func TestHandleDoneFallsBackToScreen(t *testing.T) {
	t.Run("transcript error", func(t *testing.T) {
		sender := &recordingSender{}
		state := herdr.AgentState{
			Status:         "done",
			StateChangeSeq: 7,
			Session:        herdr.AgentSession{Kind: "path", Value: "/tmp/session.jsonl"},
		}
		agents := &recordingAgents{results: []agentStateResult{{state: state}, {state: state}}}
		screens := &recordingScreens{screen: "╭──╮\r\n│ Result │\r\n╰──╯"}
		handler := &Handler{
			Sender:  sender,
			Agents:  agents,
			Screens: screens,
			ReadTranscript: func(path string) (transcript.Messages, error) {
				return transcript.Messages{}, errors.New("unreadable")
			},
			Delay: DefaultDelay,
			Sleep: func(ctx context.Context, d time.Duration) error { return nil },
		}

		sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{"workspace_label":"project","tab_label":"agent"}`)
		if err != nil || !sent {
			t.Fatalf("Handle() = (%v, %v), want (true, nil)", sent, err)
		}
		want := "✅ Pi finished\nproject · agent\nScreen: Result"
		if sender.calls[0].text != want {
			t.Errorf("message = %q, want %q", sender.calls[0].text, want)
		}
	})

	t.Run("non-path session skips transcript", func(t *testing.T) {
		sender := &recordingSender{}
		state := herdr.AgentState{
			Status:         "done",
			StateChangeSeq: 7,
			Session:        herdr.AgentSession{Kind: "id", Value: "session-1"},
		}
		agents := &recordingAgents{results: []agentStateResult{{state: state}, {state: state}}}
		screens := &recordingScreens{screen: "Terminal result"}
		transcriptCalls := 0
		handler := &Handler{
			Sender:  sender,
			Agents:  agents,
			Screens: screens,
			ReadTranscript: func(path string) (transcript.Messages, error) {
				transcriptCalls++
				return transcript.Messages{Task: "wrong"}, nil
			},
			Delay: DefaultDelay,
			Sleep: func(ctx context.Context, d time.Duration) error { return nil },
		}

		sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{}`)
		if err != nil || !sent {
			t.Fatalf("Handle() = (%v, %v), want (true, nil)", sent, err)
		}
		want := "✅ Pi finished\nScreen: Terminal result"
		if sender.calls[0].text != want {
			t.Errorf("message = %q, want %q", sender.calls[0].text, want)
		}
		if transcriptCalls != 0 {
			t.Errorf("transcript calls = %d, want 0", transcriptCalls)
		}
		if len(screens.calls) != 1 {
			t.Errorf("screen calls = %d, want 1", len(screens.calls))
		}
	})
}

func TestHandleBlockedIncludesLastMessageAndScreen(t *testing.T) {
	sender := &recordingSender{}
	state := herdr.AgentState{
		Status:         "blocked",
		StateChangeSeq: 9,
		Session:        herdr.AgentSession{Kind: "path", Value: "/tmp/session.jsonl"},
	}
	agents := &recordingAgents{results: []agentStateResult{{state: state}, {state: state}}}
	screens := &recordingScreens{screen: "Allow edit?\n[y] yes [n] no"}
	handler := &Handler{
		Sender:  sender,
		Agents:  agents,
		Screens: screens,
		ReadTranscript: func(path string) (transcript.Messages, error) {
			return transcript.Messages{Task: "fix the build", LastMessage: "Approve edit?"}, nil
		},
		Delay: DefaultDelay,
		Sleep: func(ctx context.Context, d time.Duration) error { return nil },
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, blockedEventJSON, `{"workspace_label":"project","tab_label":"agent"}`)
	if err != nil || !sent {
		t.Fatalf("Handle() = (%v, %v), want (true, nil)", sent, err)
	}
	want := "⚠️ Pi blocked\nproject · agent\nTask: fix the build\nLast message: Approve edit?\nScreen: Allow edit?\n[y] yes [n] no"
	if sender.calls[0].text != want {
		t.Errorf("message = %q, want %q", sender.calls[0].text, want)
	}
	if len(screens.calls) != 1 || screens.calls[0] != "pane-1" {
		t.Errorf("screen calls = %v, want [pane-1]", screens.calls)
	}
}

func TestHandleEnrichmentErrorsAreFailSoft(t *testing.T) {
	sender := &recordingSender{}
	state := herdr.AgentState{
		Status:         "blocked",
		StateChangeSeq: 9,
		Session:        herdr.AgentSession{Kind: "path", Value: "/tmp/session.jsonl"},
	}
	agents := &recordingAgents{results: []agentStateResult{{state: state}, {state: state}}}
	screens := &recordingScreens{err: errors.New("read screen failed")}
	handler := &Handler{
		Sender:  sender,
		Agents:  agents,
		Screens: screens,
		ReadTranscript: func(path string) (transcript.Messages, error) {
			return transcript.Messages{}, errors.New("read transcript failed")
		},
		Delay: DefaultDelay,
		Sleep: func(ctx context.Context, d time.Duration) error { return nil },
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, blockedEventJSON, `{"workspace_label":"project","tab_label":"agent"}`)
	if err != nil || !sent {
		t.Fatalf("Handle() = (%v, %v), want (true, nil)", sent, err)
	}
	want := "⚠️ Pi blocked\nproject · agent"
	if sender.calls[0].text != want {
		t.Errorf("message = %q, want %q", sender.calls[0].text, want)
	}
}

func TestHandleDoesNotReadDetailsWhenSkipped(t *testing.T) {
	sender := &recordingSender{}
	state := herdr.AgentState{
		Status:         "done",
		StateChangeSeq: 7,
		Session:        herdr.AgentSession{Kind: "path", Value: "/tmp/session.jsonl"},
	}
	agents := &recordingAgents{results: []agentStateResult{
		{state: state},
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 8, Session: state.Session}},
	}}
	screens := &recordingScreens{screen: "unused"}
	transcriptCalls := 0
	handler := &Handler{
		Sender:  sender,
		Agents:  agents,
		Screens: screens,
		ReadTranscript: func(path string) (transcript.Messages, error) {
			transcriptCalls++
			return transcript.Messages{}, nil
		},
		Delay: DefaultDelay,
		Sleep: func(ctx context.Context, d time.Duration) error { return nil },
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{}`)
	if err != nil {
		t.Fatalf("Handle() error = %v, want nil", err)
	}
	if sent || len(sender.calls) != 0 {
		t.Errorf("sent = %v, sender calls = %d, want false and 0", sent, len(sender.calls))
	}
	if transcriptCalls != 0 || len(screens.calls) != 0 {
		t.Errorf("transcript calls = %d, screen calls = %d, want 0 and 0", transcriptCalls, len(screens.calls))
	}
}

func TestHandleChecksSenderBeforeDetails(t *testing.T) {
	state := herdr.AgentState{
		Status:         "done",
		StateChangeSeq: 7,
		Session:        herdr.AgentSession{Kind: "path", Value: "/tmp/session.jsonl"},
	}
	agents := &recordingAgents{results: []agentStateResult{{state: state}, {state: state}}}
	screens := &recordingScreens{screen: "unused"}
	transcriptCalls := 0
	handler := &Handler{
		Agents:  agents,
		Screens: screens,
		ReadTranscript: func(path string) (transcript.Messages, error) {
			transcriptCalls++
			return transcript.Messages{}, nil
		},
		Delay: DefaultDelay,
		Sleep: func(ctx context.Context, d time.Duration) error { return nil },
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, `{}`)
	if err == nil || !strings.Contains(err.Error(), "telegram sender is not configured") {
		t.Fatalf("Handle() error = %v, want missing sender error", err)
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if transcriptCalls != 0 || len(screens.calls) != 0 {
		t.Errorf("transcript calls = %d, screen calls = %d, want 0 and 0", transcriptCalls, len(screens.calls))
	}
}

func TestHandleCombinesDetailsOriginAndOutput(t *testing.T) {
	events := []string{}
	sender := &recordingSender{events: &events}
	state := herdr.AgentState{
		Status:         "done",
		StateChangeSeq: 7,
		Cwd:            "/repo",
		Name:           "alert-1",
		Session:        herdr.AgentSession{Kind: "path", Value: "/tmp/session.jsonl"},
	}
	agents := &recordingAgents{events: &events, results: []agentStateResult{{state: state}, {state: state}}}
	outputs := &fakeOutputs{events: &events, output: "final output"}
	store := putTestOrigin(t, testOrigin())
	screens := &recordingScreens{screen: "unused"}
	handler := &Handler{
		Sender:  sender,
		Agents:  agents,
		Outputs: outputs,
		Origins: &recordingOriginStore{store: store, events: &events},
		Screens: screens,
		ReadTranscript: func(path string) (transcript.Messages, error) {
			return transcript.Messages{Task: "fix build", LastMessage: "done reply"}, nil
		},
		Delay: DefaultDelay,
		Sleep: func(ctx context.Context, d time.Duration) error {
			events = append(events, "sleep")
			return nil
		},
	}
	cfg := config.Config{TelegramBotToken: "token-1", TelegramChatID: "chat-1"}

	sent, err := handler.Handle(context.Background(), cfg, doneEventJSON, originContextJSON)
	if err != nil || !sent {
		t.Fatalf("Handle() = (%v, %v), want (true, nil)", sent, err)
	}
	want := "✅ Pi finished\nproject · agent\nProject: /repo\nName: alert-1\nTask: fix build\nReply: done reply\n\n" +
		"Trigger: Grafana alert \"High CPU\"\n" +
		"severity: critical · summary: CPU usage is above 95%\n" +
		"fingerprint: c6eadffa33fcdf37 · startsAt: 2026-01-02T03:04:05Z\n\n" +
		"Agent output:\nfinal output"
	if sender.calls[0].text != want {
		t.Errorf("message = %q, want %q", sender.calls[0].text, want)
	}
	if len(screens.calls) != 0 {
		t.Errorf("screen calls = %d, want 0", len(screens.calls))
	}
}
