package notify

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/telegram-notify/internal/herdr"
	"github.com/Anton-beep/my-herdr-plugins/shared/agentorigin"
	"github.com/Anton-beep/my-herdr-plugins/shared/agentoutput"
	"github.com/Anton-beep/my-herdr-plugins/shared/telegram"
)

const originContextJSON = `{"workspace_label":"project","tab_label":"agent"}`

func testOrigin() agentorigin.Origin {
	return agentorigin.Origin{
		PaneID:      "pane-1",
		Agent:       "alert-c6eadffa-f5edb4",
		Source:      "grafana",
		Kind:        "alert.firing",
		EventID:     "c6eadffa33fcdf37:2026-01-02T03:04:05Z",
		AlertName:   "High CPU",
		Severity:    "critical",
		Summary:     "CPU usage is above 95%",
		Fingerprint: "c6eadffa33fcdf37",
		StartsAt:    "2026-01-02T03:04:05Z",
	}
}

type outputCall struct {
	paneID string
	lines  int
}

type fakeOutputs struct {
	calls  []outputCall
	output string
	err    error
	events *[]string
}

func (f *fakeOutputs) Read(ctx context.Context, paneID string, lines int) (string, error) {
	f.calls = append(f.calls, outputCall{paneID: paneID, lines: lines})
	if f.events != nil {
		*f.events = append(*f.events, "output")
	}
	return f.output, f.err
}

type recordingOriginStore struct {
	store     *agentorigin.Store
	events    *[]string
	getErr    error
	deleteErr error
}

func (s *recordingOriginStore) Get(paneID string) (agentorigin.Origin, bool, error) {
	if s.events != nil {
		*s.events = append(*s.events, "origin")
	}
	if s.getErr != nil {
		return agentorigin.Origin{}, false, s.getErr
	}
	return s.store.Get(paneID)
}

func (s *recordingOriginStore) Delete(paneID string) error {
	if s.events != nil {
		*s.events = append(*s.events, "origin-delete")
	}
	if s.deleteErr != nil {
		return s.deleteErr
	}
	return s.store.Delete(paneID)
}

func putTestOrigin(t *testing.T, origin agentorigin.Origin) *agentorigin.Store {
	t.Helper()
	store := &agentorigin.Store{Dir: t.TempDir()}
	if err := store.Put(origin); err != nil {
		t.Fatalf("store.Put() error = %v", err)
	}
	return store
}

func TestHandleEnrichesDoneWithOriginAndOutputAfterRecheck(t *testing.T) {
	store := putTestOrigin(t, testOrigin())
	events := []string{}
	sender := &recordingSender{events: &events}
	agents := &recordingAgents{
		events: &events,
		results: []agentStateResult{
			{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
			{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
		},
	}
	outputs := &fakeOutputs{events: &events, output: "  final report line 1\nline 2\n"}
	handler := &Handler{
		Sender:  sender,
		Agents:  agents,
		Delay:   DefaultDelay,
		Outputs: outputs,
		Origins: &recordingOriginStore{store: store, events: &events},
		Sleep: func(ctx context.Context, d time.Duration) error {
			events = append(events, "sleep")
			return nil
		},
	}
	cfg := config.Config{TelegramBotToken: "token-1", TelegramChatID: "chat-1"}

	sent, err := handler.Handle(context.Background(), cfg, doneEventJSON, originContextJSON)
	if err != nil {
		t.Fatalf("Handle() error = %v, want nil", err)
	}
	if !sent {
		t.Fatal("Handle() sent = false, want true")
	}
	if len(sender.calls) != 1 {
		t.Fatalf("sender calls = %d, want 1", len(sender.calls))
	}
	wantText := "✅ Pi finished\nproject · agent\n\n" +
		"Trigger: Grafana alert \"High CPU\"\n" +
		"severity: critical · summary: CPU usage is above 95%\n" +
		"fingerprint: c6eadffa33fcdf37 · startsAt: 2026-01-02T03:04:05Z\n\n" +
		"Agent output:\nfinal report line 1\nline 2"
	want := recordedCall{token: "token-1", chatID: "chat-1", text: wantText}
	if sender.calls[0] != want {
		t.Errorf("sender call = %+v, want %+v", sender.calls[0], want)
	}
	if len(outputs.calls) != 1 || outputs.calls[0] != (outputCall{paneID: "pane-1", lines: agentoutput.DefaultLines}) {
		t.Errorf("output calls = %+v, want one read of pane-1 with %d lines", outputs.calls, agentoutput.DefaultLines)
	}
	wantEvents := []string{"state", "sleep", "state", "origin", "output", "send", "origin-delete"}
	if strings.Join(events, ",") != strings.Join(wantEvents, ",") {
		t.Errorf("events = %v, want %v", events, wantEvents)
	}
	if _, found, err := store.Get("pane-1"); err != nil || found {
		t.Errorf("origin after send = (found=%v, err=%v), want (false, nil)", found, err)
	}
}

func TestHandleBlockedWithOriginKeepsResultAndAddsOnlyTrigger(t *testing.T) {
	store := putTestOrigin(t, testOrigin())
	outputs := &fakeOutputs{}
	sender := &recordingSender{}
	agents := &recordingAgents{results: []agentStateResult{
		{state: herdr.AgentState{Status: "blocked", StateChangeSeq: 9}},
		{state: herdr.AgentState{Status: "blocked", StateChangeSeq: 9}},
	}}
	handler := &Handler{
		Sender:  sender,
		Agents:  agents,
		Delay:   DefaultDelay,
		Outputs: outputs,
		Origins: &recordingOriginStore{store: store},
		Sleep:   func(ctx context.Context, d time.Duration) error { return nil },
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, blockedEventJSON, originContextJSON)
	if err != nil {
		t.Fatalf("Handle() error = %v, want nil", err)
	}
	if !sent {
		t.Fatal("Handle() sent = false, want true")
	}
	if len(sender.calls) != 1 {
		t.Fatalf("sender calls = %d, want 1", len(sender.calls))
	}
	wantText := "⚠️ Pi blocked\nproject · agent\n\n" +
		"Trigger: Grafana alert \"High CPU\"\n" +
		"severity: critical · summary: CPU usage is above 95%\n" +
		"fingerprint: c6eadffa33fcdf37 · startsAt: 2026-01-02T03:04:05Z"
	if sender.calls[0].text != wantText {
		t.Errorf("message = %q, want %q", sender.calls[0].text, wantText)
	}
	if len(outputs.calls) != 0 {
		t.Errorf("output calls = %d, want 0 for blocked notification", len(outputs.calls))
	}
	if _, found, err := store.Get("pane-1"); err != nil || !found {
		t.Errorf("origin after blocked = (found=%v, err=%v), want (true, nil)", found, err)
	}
}

func TestHandleFallsBackToBaseMessageWhenOriginIsMissingOrUnreadable(t *testing.T) {
	t.Run("missing origin", func(t *testing.T) {
		store := &agentorigin.Store{Dir: t.TempDir()}
		sender := &recordingSender{}
		outputs := &fakeOutputs{}
		agents := &recordingAgents{results: []agentStateResult{
			{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
			{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
		}}
		handler := &Handler{
			Sender:  sender,
			Agents:  agents,
			Delay:   DefaultDelay,
			Outputs: outputs,
			Origins: &recordingOriginStore{store: store},
			Sleep:   func(ctx context.Context, d time.Duration) error { return nil },
		}

		sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, originContextJSON)
		if err != nil || !sent {
			t.Fatalf("Handle() = (sent=%v, err=%v), want (true, nil)", sent, err)
		}
		if len(sender.calls) != 1 || sender.calls[0].text != "✅ Pi finished\nproject · agent" {
			t.Errorf("sender calls = %+v, want base message", sender.calls)
		}
		if len(outputs.calls) != 0 {
			t.Errorf("output calls = %d, want 0", len(outputs.calls))
		}
	})

	t.Run("origin lookup error", func(t *testing.T) {
		store := putTestOrigin(t, testOrigin())
		sender := &recordingSender{}
		outputs := &fakeOutputs{}
		agents := &recordingAgents{results: []agentStateResult{
			{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
			{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
		}}
		var logs []string
		handler := &Handler{
			Sender:  sender,
			Agents:  agents,
			Delay:   DefaultDelay,
			Outputs: outputs,
			Origins: &recordingOriginStore{store: store, getErr: errors.New("corrupt origin")},
			Logf: func(format string, args ...any) {
				logs = append(logs, format)
			},
			Sleep: func(ctx context.Context, d time.Duration) error { return nil },
		}

		sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, originContextJSON)
		if err != nil || !sent {
			t.Fatalf("Handle() = (sent=%v, err=%v), want (true, nil)", sent, err)
		}
		if len(sender.calls) != 1 || sender.calls[0].text != "✅ Pi finished\nproject · agent" {
			t.Errorf("sender calls = %+v, want base message", sender.calls)
		}
		if len(outputs.calls) != 0 {
			t.Errorf("output calls = %d, want 0", len(outputs.calls))
		}
		if len(logs) == 0 || !strings.Contains(strings.Join(logs, "\n"), "read agent origin") {
			t.Errorf("log checks = %v, want read agent origin warning", logs)
		}
		if _, found, err := store.Get("pane-1"); err != nil || !found {
			t.Errorf("origin after lookup error = (found=%v, err=%v), want (true, nil)", found, err)
		}
	})
}

func TestHandleOutputReadErrorSendsTriggerOnlyAndConsumesOrigin(t *testing.T) {
	store := putTestOrigin(t, testOrigin())
	sender := &recordingSender{}
	outputs := &fakeOutputs{err: errors.New("read failed")}
	agents := &recordingAgents{results: []agentStateResult{
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
	}}
	var logs []string
	handler := &Handler{
		Sender:  sender,
		Agents:  agents,
		Delay:   DefaultDelay,
		Outputs: outputs,
		Origins: &recordingOriginStore{store: store},
		Logf: func(format string, args ...any) {
			logs = append(logs, format)
		},
		Sleep: func(ctx context.Context, d time.Duration) error { return nil },
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, originContextJSON)
	if err != nil || !sent {
		t.Fatalf("Handle() = (sent=%v, err=%v), want (true, nil)", sent, err)
	}
	if len(sender.calls) != 1 {
		t.Fatalf("sender calls = %d, want 1", len(sender.calls))
	}
	if strings.Contains(sender.calls[0].text, "Agent output") || !strings.Contains(sender.calls[0].text, `Trigger: Grafana alert "High CPU"`) {
		t.Errorf("message = %q, want trigger without output section", sender.calls[0].text)
	}
	if len(logs) == 0 || !strings.Contains(strings.Join(logs, "\n"), "read agent output") {
		t.Errorf("log checks = %v, want read agent output warning", logs)
	}
	if _, found, err := store.Get("pane-1"); err != nil || found {
		t.Errorf("origin after output error = (found=%v, err=%v), want (false, nil)", found, err)
	}
}

func TestHandleSenderFailureKeepsOrigin(t *testing.T) {
	store := putTestOrigin(t, testOrigin())
	sender := &recordingSender{err: errors.New("boom")}
	outputs := &fakeOutputs{output: "final report"}
	agents := &recordingAgents{results: []agentStateResult{
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
	}}
	handler := &Handler{
		Sender:  sender,
		Agents:  agents,
		Delay:   DefaultDelay,
		Outputs: outputs,
		Origins: &recordingOriginStore{store: store},
		Sleep:   func(ctx context.Context, d time.Duration) error { return nil },
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, originContextJSON)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Handle() error = %v, want send failure containing boom", err)
	}
	if sent {
		t.Error("Handle() sent = true, want false")
	}
	if _, found, err := store.Get("pane-1"); err != nil || !found {
		t.Errorf("origin after send failure = (found=%v, err=%v), want (true, nil)", found, err)
	}
}

func TestHandleOriginDeleteErrorStillSucceeds(t *testing.T) {
	store := putTestOrigin(t, testOrigin())
	sender := &recordingSender{}
	outputs := &fakeOutputs{output: "final report"}
	agents := &recordingAgents{results: []agentStateResult{
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
	}}
	var logs []string
	handler := &Handler{
		Sender:  sender,
		Agents:  agents,
		Delay:   DefaultDelay,
		Outputs: outputs,
		Origins: &recordingOriginStore{store: store, deleteErr: errors.New("delete failed")},
		Logf: func(format string, args ...any) {
			logs = append(logs, format)
		},
		Sleep: func(ctx context.Context, d time.Duration) error { return nil },
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, originContextJSON)
	if err != nil || !sent {
		t.Fatalf("Handle() = (sent=%v, err=%v), want (true, nil)", sent, err)
	}
	if len(logs) == 0 || !strings.Contains(strings.Join(logs, "\n"), "delete agent origin") {
		t.Errorf("log checks = %v, want delete agent origin warning", logs)
	}
}

func TestHandleSplitsLongEnrichedMessage(t *testing.T) {
	store := putTestOrigin(t, testOrigin())
	sender := &recordingSender{}
	longOutput := strings.Repeat("a", telegram.MaxMessageLength+500)
	outputs := &fakeOutputs{output: longOutput}
	agents := &recordingAgents{results: []agentStateResult{
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
		{state: herdr.AgentState{Status: "done", StateChangeSeq: 7}},
	}}
	handler := &Handler{
		Sender:  sender,
		Agents:  agents,
		Delay:   DefaultDelay,
		Outputs: outputs,
		Origins: &recordingOriginStore{store: store},
		Sleep:   func(ctx context.Context, d time.Duration) error { return nil },
	}

	sent, err := handler.Handle(context.Background(), config.Config{}, doneEventJSON, originContextJSON)
	if err != nil || !sent {
		t.Fatalf("Handle() = (sent=%v, err=%v), want (true, nil)", sent, err)
	}
	if len(sender.calls) < 2 {
		t.Fatalf("sender calls = %d, want multiple chunks", len(sender.calls))
	}
	var joined strings.Builder
	for i, call := range sender.calls {
		if got := len(utf16.Encode([]rune(call.text))); got > telegram.MaxMessageLength {
			t.Errorf("chunk %d UTF-16 length = %d, want <= %d", i, got, telegram.MaxMessageLength)
		}
		joined.WriteString(call.text)
	}
	want := enrichMessage("✅ Pi finished\nproject · agent", testOrigin(), longOutput)
	if joined.String() != want {
		t.Errorf("joined chunks differ from full enriched message")
	}
	if _, found, err := store.Get("pane-1"); err != nil || found {
		t.Errorf("origin after long send = (found=%v, err=%v), want (false, nil)", found, err)
	}
}

func TestEnrichMessageFormatting(t *testing.T) {
	t.Run("full fields and trimmed output", func(t *testing.T) {
		got := enrichMessage("base", testOrigin(), "  out \n")
		want := "base\n\n" +
			"Trigger: Grafana alert \"High CPU\"\n" +
			"severity: critical · summary: CPU usage is above 95%\n" +
			"fingerprint: c6eadffa33fcdf37 · startsAt: 2026-01-02T03:04:05Z\n\n" +
			"Agent output:\nout"
		if got != want {
			t.Errorf("enrichMessage() = %q, want %q", got, want)
		}
	})

	t.Run("generic source with event id fallback", func(t *testing.T) {
		origin := agentorigin.Origin{
			Source:  " moodle ",
			Kind:    " event.created ",
			EventID: " event-1 ",
			Summary: " line 1 \n line 2 ",
		}
		got := enrichMessage("base", origin, "   ")
		want := "base\n\nTrigger: moodle event.created\nsummary: line 1 line 2\nevent: event-1"
		if got != want {
			t.Errorf("enrichMessage() = %q, want %q", got, want)
		}
	})

	t.Run("alert name only", func(t *testing.T) {
		origin := agentorigin.Origin{Source: "grafana", Kind: "alert.firing", AlertName: " Disk full "}
		got := enrichMessage("base", origin, "")
		want := "base\n\nTrigger: Grafana alert \"Disk full\""
		if got != want {
			t.Errorf("enrichMessage() = %q, want %q", got, want)
		}
	})

	t.Run("generic fallback without source or kind", func(t *testing.T) {
		got := enrichMessage("base", agentorigin.Origin{}, "")
		want := "base\n\nTrigger: unknown"
		if got != want {
			t.Errorf("enrichMessage() = %q, want %q", got, want)
		}
	})
}
