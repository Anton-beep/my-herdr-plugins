package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/action"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/dedupe"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/herdr"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/router"
)

type eventLog struct {
	mu      sync.Mutex
	entries []string
}

func (l *eventLog) add(entry string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = append(l.entries, entry)
}

func (l *eventLog) snapshot() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.entries...)
}

func (l *eventLog) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = nil
}

type stubAction struct {
	name       string
	log        *eventLog
	prepareErr error
	executeErr error
	executeFn  func(ctx context.Context) error
}

func (a *stubAction) Name() string {
	return a.name
}

func (a *stubAction) Validate(json.RawMessage) error {
	return nil
}

func (a *stubAction) Prepare(action.Request) (action.Prepared, error) {
	a.log.add("prepare:" + a.name)
	if a.prepareErr != nil {
		return nil, a.prepareErr
	}
	return a.name, nil
}

func (a *stubAction) Execute(ctx context.Context, prepared action.Prepared) error {
	a.log.add("execute:" + a.name)
	if a.executeFn != nil {
		return a.executeFn(ctx)
	}
	return a.executeErr
}

func newEvent(id, alertname string) event.Event {
	return event.Event{
		Source: "grafana",
		Kind:   "alert.firing",
		ID:     id,
		Fields: map[string]any{
			"labels": map[string]string{"alertname": alertname},
		},
	}
}

func dedupeKey(ev event.Event) string {
	return ev.Source + ":" + ev.ID
}

func newDedupeStore(t *testing.T) (string, *dedupe.Store) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state", "dedupe.json")
	store, err := dedupe.Open(path)
	if err != nil {
		t.Fatalf("dedupe.Open() error = %v", err)
	}
	return path, store
}

func writeDedupeState(t *testing.T, path string, entries map[string]time.Time) {
	t.Helper()
	data, err := json.Marshal(entries)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
}

func readDedupeState(t *testing.T, path string) map[string]time.Time {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]time.Time{}
		}
		t.Fatalf("ReadFile(%q) error = %v", path, err)
	}
	var state map[string]time.Time
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("json.Unmarshal(%q) error = %v", path, err)
	}
	if state == nil {
		state = map[string]time.Time{}
	}
	return state
}

func newTestRouter(t *testing.T, routes []config.Route, registry *action.Registry) *router.Router {
	t.Helper()
	r, err := router.New(routes, registry)
	if err != nil {
		t.Fatalf("router.New() error = %v", err)
	}
	return r
}

func discardLogger() *log.Logger {
	return log.New(io.Discard, "", 0)
}

func TestHandleEventsPreparesAllBeforeExecuteAndStopsOnFailure(t *testing.T) {
	path, store := newDedupeStore(t)
	eventsLog := &eventLog{}
	first := &stubAction{name: "first", log: eventsLog}
	prepareErr := errors.New("bad template")
	second := &stubAction{name: "second", log: eventsLog, prepareErr: prepareErr}
	registry := action.NewRegistry(first, second)
	r := newTestRouter(t, []config.Route{
		{Match: map[string]string{"labels.alertname": "first"}, Action: "first"},
		{Match: map[string]string{"labels.alertname": "second"}, Action: "second"},
	}, registry)
	e := New(r, registry, store, context.Background(), discardLogger())

	e1 := newEvent("fp:one:starts", "first")
	e2 := newEvent("fp:two:starts", "second")
	err := e.HandleEvents(context.Background(), []event.Event{e1, e2})
	if !errors.Is(err, prepareErr) {
		t.Fatalf("HandleEvents() error = %v, want %v", err, prepareErr)
	}

	got := eventsLog.snapshot()
	want := []string{"prepare:first", "prepare:second"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("action log = %v, want %v", got, want)
	}
	if state := readDedupeState(t, path); len(state) != 0 {
		t.Errorf("dedupe state = %v, want empty", state)
	}
}

func TestHandleEventsExecutesSequentiallyAndRecordsDedupe(t *testing.T) {
	path, store := newDedupeStore(t)
	eventsLog := &eventLog{}
	first := &stubAction{name: "first", log: eventsLog}
	executeErr := errors.New("execute failed")
	second := &stubAction{name: "second", log: eventsLog, executeErr: executeErr}
	registry := action.NewRegistry(first, second)
	r := newTestRouter(t, []config.Route{
		{Match: map[string]string{"labels.alertname": "first"}, Action: "first"},
		{Match: map[string]string{"labels.alertname": "second"}, Action: "second"},
	}, registry)
	e := New(r, registry, store, context.Background(), discardLogger())

	e1 := newEvent("fp:one:starts", "first")
	e2 := newEvent("fp:two:starts", "second")
	err := e.HandleEvents(context.Background(), []event.Event{e1, e2})
	if !errors.Is(err, executeErr) {
		t.Fatalf("HandleEvents() error = %v, want %v", err, executeErr)
	}

	got := eventsLog.snapshot()
	want := []string{"prepare:first", "prepare:second", "execute:first", "execute:second"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("action log = %v, want %v", got, want)
	}
	state := readDedupeState(t, path)
	if _, ok := state[dedupeKey(e1)]; !ok {
		t.Errorf("dedupe state missing first key %q: %v", dedupeKey(e1), state)
	}
	if _, ok := state[dedupeKey(e2)]; ok {
		t.Errorf("dedupe state contains failed second key %q: %v", dedupeKey(e2), state)
	}

	second.executeErr = nil
	eventsLog.reset()
	if err := e.HandleEvents(context.Background(), []event.Event{e1, e2}); err != nil {
		t.Fatalf("retry HandleEvents() error = %v, want nil", err)
	}
	got = eventsLog.snapshot()
	want = []string{"prepare:second", "execute:second"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("retry action log = %v, want %v", got, want)
	}
	state = readDedupeState(t, path)
	if _, ok := state[dedupeKey(e1)]; !ok {
		t.Errorf("dedupe state missing first key after retry: %v", state)
	}
	if _, ok := state[dedupeKey(e2)]; !ok {
		t.Errorf("dedupe state missing second key after retry: %v", state)
	}
}

func TestHandleEventsSkipsInBatchDuplicateKeys(t *testing.T) {
	path, store := newDedupeStore(t)
	eventsLog := &eventLog{}
	actionStub := &stubAction{name: "spawn_agent", log: eventsLog}
	registry := action.NewRegistry(actionStub)
	r := newTestRouter(t, []config.Route{
		{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
	}, registry)
	e := New(r, registry, store, context.Background(), discardLogger())

	ev := newEvent("fp:same:starts", "first")
	if err := e.HandleEvents(context.Background(), []event.Event{ev, ev}); err != nil {
		t.Fatalf("HandleEvents() error = %v, want nil", err)
	}

	got := eventsLog.snapshot()
	want := []string{"prepare:spawn_agent", "execute:spawn_agent"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("action log = %v, want %v", got, want)
	}
	state := readDedupeState(t, path)
	if _, ok := state[dedupeKey(ev)]; !ok {
		t.Errorf("dedupe state missing key %q: %v", dedupeKey(ev), state)
	}
}

func TestHandleEventsDuplicateRefreshesTimestamp(t *testing.T) {
	ev := newEvent("fp:dup:starts", "first")
	key := dedupeKey(ev)
	old := time.Now().UTC().Add(-6 * 24 * time.Hour).Truncate(time.Second)
	path := filepath.Join(t.TempDir(), "state", "dedupe.json")
	writeDedupeState(t, path, map[string]time.Time{key: old})
	store, err := dedupe.Open(path)
	if err != nil {
		t.Fatalf("dedupe.Open() error = %v", err)
	}

	eventsLog := &eventLog{}
	actionStub := &stubAction{name: "spawn_agent", log: eventsLog}
	registry := action.NewRegistry(actionStub)
	r := newTestRouter(t, []config.Route{
		{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
	}, registry)
	e := New(r, registry, store, context.Background(), discardLogger())

	if err := e.HandleEvents(context.Background(), []event.Event{ev}); err != nil {
		t.Fatalf("HandleEvents() error = %v, want nil", err)
	}
	if got := eventsLog.snapshot(); len(got) != 0 {
		t.Errorf("action log = %v, want empty", got)
	}

	state := readDedupeState(t, path)
	ts, ok := state[key]
	if !ok {
		t.Fatalf("dedupe state missing key %q: %v", key, state)
	}
	if !ts.After(old) {
		t.Errorf("dedupe timestamp = %v, want after old timestamp %v", ts, old)
	}
	if age := time.Since(ts); age > time.Minute {
		t.Errorf("dedupe timestamp age = %v, want refreshed near now", age)
	}
}

func TestHandleEventsNoRouteAcceptedWithoutDedupe(t *testing.T) {
	path, store := newDedupeStore(t)
	eventsLog := &eventLog{}
	actionStub := &stubAction{name: "spawn_agent", log: eventsLog}
	registry := action.NewRegistry(actionStub)
	r := newTestRouter(t, []config.Route{
		{Match: map[string]string{"labels.alertname": "High CPU"}, Action: "spawn_agent"},
	}, registry)
	var logBuf bytes.Buffer
	e := New(r, registry, store, context.Background(), log.New(&logBuf, "", 0))

	ev := newEvent("fp:none:starts", "Low Disk")
	if err := e.HandleEvents(context.Background(), []event.Event{ev}); err != nil {
		t.Fatalf("HandleEvents() error = %v, want nil", err)
	}
	if got := eventsLog.snapshot(); len(got) != 0 {
		t.Errorf("action log = %v, want empty", got)
	}
	if state := readDedupeState(t, path); len(state) != 0 {
		t.Errorf("dedupe state = %v, want empty", state)
	}
	if !strings.Contains(logBuf.String(), "no route") {
		t.Errorf("log = %q, want no-route message", logBuf.String())
	}
}

func TestHandleEventsUsesBaseContextNotCanceledRequest(t *testing.T) {
	t.Run("request context canceled before call still executes", func(t *testing.T) {
		path, store := newDedupeStore(t)
		eventsLog := &eventLog{}
		actionStub := &stubAction{
			name: "spawn_agent",
			log:  eventsLog,
			executeFn: func(ctx context.Context) error {
				if err := ctx.Err(); err != nil {
					return fmt.Errorf("action context already canceled: %w", err)
				}
				deadline, ok := ctx.Deadline()
				if !ok {
					return errors.New("action context has no deadline")
				}
				if remaining := time.Until(deadline); remaining <= 0 || remaining > 90*time.Second {
					return fmt.Errorf("action context deadline remaining = %v, want within (0, 90s]", remaining)
				}
				return nil
			},
		}
		registry := action.NewRegistry(actionStub)
		r := newTestRouter(t, []config.Route{
			{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
		}, registry)
		e := New(r, registry, store, nil, nil)
		if e.baseCtx == nil {
			t.Fatal("New() baseCtx = nil, want default background context")
		}
		if e.logger == nil {
			t.Fatal("New() logger = nil, want default logger")
		}
		if e.actionTimeout != 90*time.Second {
			t.Fatalf("New() actionTimeout = %v, want 90s", e.actionTimeout)
		}

		reqCtx, cancel := context.WithCancel(context.Background())
		cancel()
		ev := newEvent("fp:req:starts", "first")
		if err := e.HandleEvents(reqCtx, []event.Event{ev}); err != nil {
			t.Fatalf("HandleEvents() error = %v, want nil", err)
		}
		got := eventsLog.snapshot()
		want := []string{"prepare:spawn_agent", "execute:spawn_agent"}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("action log = %v, want %v", got, want)
		}
		if state := readDedupeState(t, path); len(state) != 1 {
			t.Errorf("dedupe state = %v, want first event recorded", state)
		}
	})

	t.Run("canceling base context cancels action", func(t *testing.T) {
		path, store := newDedupeStore(t)
		eventsLog := &eventLog{}
		started := make(chan struct{})
		actionCtxErr := make(chan error, 1)
		actionStub := &stubAction{
			name: "spawn_agent",
			log:  eventsLog,
			executeFn: func(ctx context.Context) error {
				close(started)
				select {
				case <-ctx.Done():
					actionCtxErr <- ctx.Err()
					return ctx.Err()
				case <-time.After(2 * time.Second):
					return errors.New("action context was not canceled")
				}
			},
		}
		registry := action.NewRegistry(actionStub)
		r := newTestRouter(t, []config.Route{
			{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
		}, registry)
		baseCtx, cancelBase := context.WithCancel(context.Background())
		defer cancelBase()
		e := New(r, registry, store, baseCtx, discardLogger())

		ev := newEvent("fp:base:starts", "first")
		done := make(chan error, 1)
		go func() {
			done <- e.HandleEvents(context.Background(), []event.Event{ev})
		}()
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("action did not start")
		}
		cancelBase()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("HandleEvents() error = %v, want context.Canceled", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("HandleEvents() did not return after base context cancellation")
		}
		if err := <-actionCtxErr; !errors.Is(err, context.Canceled) {
			t.Errorf("action context error = %v, want context.Canceled", err)
		}
		if state := readDedupeState(t, path); len(state) != 0 {
			t.Errorf("dedupe state = %v, want empty after canceled action", state)
		}
	})

	t.Run("action timeout cancels action", func(t *testing.T) {
		path, store := newDedupeStore(t)
		eventsLog := &eventLog{}
		actionCtxErr := make(chan error, 1)
		actionStub := &stubAction{
			name: "spawn_agent",
			log:  eventsLog,
			executeFn: func(ctx context.Context) error {
				select {
				case <-ctx.Done():
					actionCtxErr <- ctx.Err()
					return ctx.Err()
				case <-time.After(2 * time.Second):
					return errors.New("action context was not canceled")
				}
			},
		}
		registry := action.NewRegistry(actionStub)
		r := newTestRouter(t, []config.Route{
			{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
		}, registry)
		e := New(r, registry, store, context.Background(), discardLogger())
		e.actionTimeout = 50 * time.Millisecond

		ev := newEvent("fp:timeout:starts", "first")
		err := e.HandleEvents(context.Background(), []event.Event{ev})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("HandleEvents() error = %v, want context.DeadlineExceeded", err)
		}
		if ctxErr := <-actionCtxErr; !errors.Is(ctxErr, context.DeadlineExceeded) {
			t.Errorf("action context error = %v, want context.DeadlineExceeded", ctxErr)
		}
		if state := readDedupeState(t, path); len(state) != 0 {
			t.Errorf("dedupe state = %v, want empty after timed out action", state)
		}
	})
}

func TestHandleEventsPreservesServerNotRunning(t *testing.T) {
	path, store := newDedupeStore(t)
	eventsLog := &eventLog{}
	actionStub := &stubAction{
		name:       "spawn_agent",
		log:        eventsLog,
		executeErr: fmt.Errorf("start agent: %w", herdr.ErrServerNotRunning),
	}
	registry := action.NewRegistry(actionStub)
	r := newTestRouter(t, []config.Route{
		{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
	}, registry)
	e := New(r, registry, store, context.Background(), discardLogger())

	ev := newEvent("fp:down:starts", "first")
	err := e.HandleEvents(context.Background(), []event.Event{ev})
	if !errors.Is(err, herdr.ErrServerNotRunning) {
		t.Fatalf("HandleEvents() error = %v, want herdr.ErrServerNotRunning", err)
	}
	got := eventsLog.snapshot()
	want := []string{"prepare:spawn_agent", "execute:spawn_agent"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("action log = %v, want %v", got, want)
	}
	if state := readDedupeState(t, path); len(state) != 0 {
		t.Errorf("dedupe state = %v, want empty", state)
	}
}
