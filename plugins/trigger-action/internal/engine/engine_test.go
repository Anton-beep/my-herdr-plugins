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

type recordingObserver struct {
	observations []Observation
	err          error
}

func (o *recordingObserver) ObserveEvent(_ context.Context, obs Observation) error {
	o.observations = append(o.observations, obs)
	return o.err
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

func blockDedupeWrites(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Remove(%q) error = %v", path, err)
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", path, err)
	}
}

func assertObservationAttribution(t *testing.T, obs Observation, wantIndex int, wantAction string) {
	t.Helper()
	if obs.RouteIndex == nil {
		t.Fatalf("observation route index = nil, want %d", wantIndex)
	}
	if *obs.RouteIndex != wantIndex {
		t.Errorf("observation route index = %d, want %d", *obs.RouteIndex, wantIndex)
	}
	if obs.Action != wantAction {
		t.Errorf("observation action = %q, want %q", obs.Action, wantAction)
	}
}

func assertNoObservationAttribution(t *testing.T, obs Observation) {
	t.Helper()
	if obs.RouteIndex != nil {
		t.Errorf("observation route index = %d, want nil", *obs.RouteIndex)
	}
	if obs.Action != "" {
		t.Errorf("observation action = %q, want empty", obs.Action)
	}
}

func TestObserverReceivesDuplicateUnmatchedSucceededAndFailed(t *testing.T) {
	t.Run("persistent duplicate", func(t *testing.T) {
		ev := newEvent("fp:dup:starts", "first")
		path := filepath.Join(t.TempDir(), "state", "dedupe.json")
		writeDedupeState(t, path, map[string]time.Time{dedupeKey(ev): time.Now().UTC()})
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
		observer := &recordingObserver{}
		e := New(r, registry, store, context.Background(), discardLogger())
		e.SetObserver(observer)

		if err := e.HandleEvents(context.Background(), []event.Event{ev}); err != nil {
			t.Fatalf("HandleEvents() error = %v, want nil", err)
		}
		if len(observer.observations) != 1 {
			t.Fatalf("observations = %#v, want 1", observer.observations)
		}
		obs := observer.observations[0]
		if !reflect.DeepEqual(obs.Event, ev) {
			t.Errorf("observation event = %#v, want %#v", obs.Event, ev)
		}
		if obs.Outcome != OutcomeDuplicate {
			t.Errorf("observation outcome = %q, want %q", obs.Outcome, OutcomeDuplicate)
		}
		assertNoObservationAttribution(t, obs)
		if obs.Err != nil {
			t.Errorf("observation error = %v, want nil", obs.Err)
		}
		if got := eventsLog.snapshot(); len(got) != 0 {
			t.Errorf("action log = %v, want empty", got)
		}
	})

	t.Run("in-batch duplicate", func(t *testing.T) {
		path, store := newDedupeStore(t)
		eventsLog := &eventLog{}
		actionStub := &stubAction{name: "spawn_agent", log: eventsLog}
		registry := action.NewRegistry(actionStub)
		r := newTestRouter(t, []config.Route{
			{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
		}, registry)
		observer := &recordingObserver{}
		e := New(r, registry, store, context.Background(), discardLogger())
		e.SetObserver(observer)

		ev := newEvent("fp:same:starts", "first")
		if err := e.HandleEvents(context.Background(), []event.Event{ev, ev}); err != nil {
			t.Fatalf("HandleEvents() error = %v, want nil", err)
		}
		if len(observer.observations) != 2 {
			t.Fatalf("observations = %#v, want 2", observer.observations)
		}
		var succeeded, duplicate *Observation
		for i := range observer.observations {
			switch observer.observations[i].Outcome {
			case OutcomeSucceeded:
				succeeded = &observer.observations[i]
			case OutcomeDuplicate:
				duplicate = &observer.observations[i]
			}
		}
		if succeeded == nil {
			t.Fatalf("observations = %#v, want one succeeded observation", observer.observations)
		}
		assertObservationAttribution(t, *succeeded, 0, "spawn_agent")
		if succeeded.Err != nil {
			t.Errorf("succeeded error = %v, want nil", succeeded.Err)
		}
		if duplicate == nil {
			t.Fatalf("observations = %#v, want one duplicate observation", observer.observations)
		}
		assertNoObservationAttribution(t, *duplicate)
		if duplicate.Err != nil {
			t.Errorf("duplicate error = %v, want nil", duplicate.Err)
		}
		wantLog := []string{"prepare:spawn_agent", "execute:spawn_agent"}
		if got := eventsLog.snapshot(); !reflect.DeepEqual(got, wantLog) {
			t.Errorf("action log = %v, want %v", got, wantLog)
		}
		if state := readDedupeState(t, path); len(state) != 1 {
			t.Errorf("dedupe state = %v, want one key", state)
		}
	})

	t.Run("unmatched", func(t *testing.T) {
		path, store := newDedupeStore(t)
		eventsLog := &eventLog{}
		actionStub := &stubAction{name: "spawn_agent", log: eventsLog}
		registry := action.NewRegistry(actionStub)
		r := newTestRouter(t, []config.Route{
			{Match: map[string]string{"labels.alertname": "High CPU"}, Action: "spawn_agent"},
		}, registry)
		observer := &recordingObserver{}
		e := New(r, registry, store, context.Background(), discardLogger())
		e.SetObserver(observer)

		ev := newEvent("fp:none:starts", "Low Disk")
		if err := e.HandleEvents(context.Background(), []event.Event{ev}); err != nil {
			t.Fatalf("HandleEvents() error = %v, want nil", err)
		}
		if len(observer.observations) != 1 {
			t.Fatalf("observations = %#v, want 1", observer.observations)
		}
		obs := observer.observations[0]
		if !reflect.DeepEqual(obs.Event, ev) {
			t.Errorf("observation event = %#v, want %#v", obs.Event, ev)
		}
		if obs.Outcome != OutcomeUnmatched {
			t.Errorf("observation outcome = %q, want %q", obs.Outcome, OutcomeUnmatched)
		}
		assertNoObservationAttribution(t, obs)
		if obs.Err != nil {
			t.Errorf("observation error = %v, want nil", obs.Err)
		}
		if got := eventsLog.snapshot(); len(got) != 0 {
			t.Errorf("action log = %v, want empty", got)
		}
		if state := readDedupeState(t, path); len(state) != 0 {
			t.Errorf("dedupe state = %v, want empty", state)
		}
	})

	t.Run("prepare failure", func(t *testing.T) {
		path, store := newDedupeStore(t)
		eventsLog := &eventLog{}
		prepareErr := errors.New("bad template")
		other := &stubAction{name: "other", log: eventsLog}
		failing := &stubAction{name: "spawn_agent", log: eventsLog, prepareErr: prepareErr}
		registry := action.NewRegistry(other, failing)
		r := newTestRouter(t, []config.Route{
			{Match: map[string]string{"labels.alertname": "other"}, Action: "other"},
			{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
		}, registry)
		observer := &recordingObserver{}
		e := New(r, registry, store, context.Background(), discardLogger())
		e.SetObserver(observer)

		ev := newEvent("fp:prep:starts", "first")
		err := e.HandleEvents(context.Background(), []event.Event{ev})
		if !errors.Is(err, prepareErr) {
			t.Fatalf("HandleEvents() error = %v, want %v", err, prepareErr)
		}
		if len(observer.observations) != 1 {
			t.Fatalf("observations = %#v, want 1", observer.observations)
		}
		obs := observer.observations[0]
		if obs.Outcome != OutcomeFailed {
			t.Errorf("observation outcome = %q, want %q", obs.Outcome, OutcomeFailed)
		}
		assertObservationAttribution(t, obs, 1, "spawn_agent")
		if !errors.Is(obs.Err, prepareErr) {
			t.Errorf("observation error = %v, want %v", obs.Err, prepareErr)
		}
		if obs.Err == nil || !strings.Contains(obs.Err.Error(), "prepare action") {
			t.Errorf("observation error = %v, want prepare action context", obs.Err)
		}
		if got := eventsLog.snapshot(); !reflect.DeepEqual(got, []string{"prepare:spawn_agent"}) {
			t.Errorf("action log = %v, want prepare only", got)
		}
		if state := readDedupeState(t, path); len(state) != 0 {
			t.Errorf("dedupe state = %v, want empty", state)
		}
	})

	t.Run("execute success", func(t *testing.T) {
		path, store := newDedupeStore(t)
		eventsLog := &eventLog{}
		actionStub := &stubAction{name: "spawn_agent", log: eventsLog}
		registry := action.NewRegistry(actionStub)
		r := newTestRouter(t, []config.Route{
			{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
		}, registry)
		observer := &recordingObserver{}
		e := New(r, registry, store, context.Background(), discardLogger())
		e.SetObserver(observer)

		ev := newEvent("fp:ok:starts", "first")
		if err := e.HandleEvents(context.Background(), []event.Event{ev}); err != nil {
			t.Fatalf("HandleEvents() error = %v, want nil", err)
		}
		if len(observer.observations) != 1 {
			t.Fatalf("observations = %#v, want 1", observer.observations)
		}
		obs := observer.observations[0]
		if !reflect.DeepEqual(obs.Event, ev) {
			t.Errorf("observation event = %#v, want %#v", obs.Event, ev)
		}
		if obs.Outcome != OutcomeSucceeded {
			t.Errorf("observation outcome = %q, want %q", obs.Outcome, OutcomeSucceeded)
		}
		assertObservationAttribution(t, obs, 0, "spawn_agent")
		if obs.Err != nil {
			t.Errorf("observation error = %v, want nil", obs.Err)
		}
		if state := readDedupeState(t, path); len(state) != 1 {
			t.Errorf("dedupe state = %v, want one key", state)
		}
	})

	t.Run("execute failure", func(t *testing.T) {
		path, store := newDedupeStore(t)
		eventsLog := &eventLog{}
		executeErr := errors.New("spawn failed")
		actionStub := &stubAction{name: "spawn_agent", log: eventsLog, executeErr: executeErr}
		registry := action.NewRegistry(actionStub)
		r := newTestRouter(t, []config.Route{
			{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
		}, registry)
		observer := &recordingObserver{}
		e := New(r, registry, store, context.Background(), discardLogger())
		e.SetObserver(observer)

		ev := newEvent("fp:execfail:starts", "first")
		err := e.HandleEvents(context.Background(), []event.Event{ev})
		if !errors.Is(err, executeErr) {
			t.Fatalf("HandleEvents() error = %v, want %v", err, executeErr)
		}
		if len(observer.observations) != 1 {
			t.Fatalf("observations = %#v, want 1", observer.observations)
		}
		obs := observer.observations[0]
		if obs.Outcome != OutcomeFailed {
			t.Errorf("observation outcome = %q, want %q", obs.Outcome, OutcomeFailed)
		}
		assertObservationAttribution(t, obs, 0, "spawn_agent")
		if !errors.Is(obs.Err, executeErr) {
			t.Errorf("observation error = %v, want %v", obs.Err, executeErr)
		}
		if obs.Err == nil || !strings.Contains(obs.Err.Error(), "execute action") {
			t.Errorf("observation error = %v, want execute action context", obs.Err)
		}
		wantLog := []string{"prepare:spawn_agent", "execute:spawn_agent"}
		if got := eventsLog.snapshot(); !reflect.DeepEqual(got, wantLog) {
			t.Errorf("action log = %v, want %v", got, wantLog)
		}
		if state := readDedupeState(t, path); len(state) != 0 {
			t.Errorf("dedupe state = %v, want empty", state)
		}
	})

	t.Run("unknown action", func(t *testing.T) {
		_, store := newDedupeStore(t)
		eventsLog := &eventLog{}
		actionStub := &stubAction{name: "spawn_agent", log: eventsLog}
		routerRegistry := action.NewRegistry(actionStub)
		r := newTestRouter(t, []config.Route{
			{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
		}, routerRegistry)
		observer := &recordingObserver{}
		e := New(r, action.NewRegistry(), store, context.Background(), discardLogger())
		e.SetObserver(observer)

		ev := newEvent("fp:missing:starts", "first")
		err := e.HandleEvents(context.Background(), []event.Event{ev})
		if err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("HandleEvents() error = %v, want action not found", err)
		}
		if len(observer.observations) != 1 {
			t.Fatalf("observations = %#v, want 1", observer.observations)
		}
		obs := observer.observations[0]
		if obs.Outcome != OutcomeFailed {
			t.Errorf("observation outcome = %q, want %q", obs.Outcome, OutcomeFailed)
		}
		assertObservationAttribution(t, obs, 0, "spawn_agent")
		if obs.Err == nil || !strings.Contains(obs.Err.Error(), "not found") {
			t.Errorf("observation error = %v, want action not found", obs.Err)
		}
		if got := eventsLog.snapshot(); len(got) != 0 {
			t.Errorf("action log = %v, want empty", got)
		}
	})
}

func TestObserverRouteIndexPointersAreNotSharedBetweenObservations(t *testing.T) {
	_, store := newDedupeStore(t)
	eventsLog := &eventLog{}
	actionStub := &stubAction{name: "spawn_agent", log: eventsLog}
	registry := action.NewRegistry(actionStub)
	r := newTestRouter(t, []config.Route{
		{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
	}, registry)
	observer := &recordingObserver{}
	e := New(r, registry, store, context.Background(), discardLogger())
	e.SetObserver(observer)

	first := newEvent("fp:one:starts", "first")
	second := newEvent("fp:two:starts", "first")
	if err := e.HandleEvents(context.Background(), []event.Event{first, second}); err != nil {
		t.Fatalf("HandleEvents() error = %v, want nil", err)
	}
	if len(observer.observations) != 2 {
		t.Fatalf("observations = %#v, want 2", observer.observations)
	}
	firstIndex := observer.observations[0].RouteIndex
	secondIndex := observer.observations[1].RouteIndex
	if firstIndex == nil || secondIndex == nil {
		t.Fatalf("route indexes = (%v, %v), want both non-nil", firstIndex, secondIndex)
	}
	if *firstIndex != 0 || *secondIndex != 0 {
		t.Errorf("route indexes = (%d, %d), want both 0", *firstIndex, *secondIndex)
	}
	if firstIndex == secondIndex {
		t.Error("route index pointers are shared between observations, want distinct copies")
	}
}

func TestObserverReceivesPrepareFailureWithoutSpeculativeEarlierOutcomes(t *testing.T) {
	path, store := newDedupeStore(t)
	eventsLog := &eventLog{}
	prepareErr := errors.New("bad template")
	firstAction := &stubAction{name: "first", log: eventsLog}
	secondAction := &stubAction{name: "second", log: eventsLog, prepareErr: prepareErr}
	registry := action.NewRegistry(firstAction, secondAction)
	r := newTestRouter(t, []config.Route{
		{Match: map[string]string{"labels.alertname": "first"}, Action: "first"},
		{Match: map[string]string{"labels.alertname": "second"}, Action: "second"},
	}, registry)
	observer := &recordingObserver{}
	e := New(r, registry, store, context.Background(), discardLogger())
	e.SetObserver(observer)

	okEvent := newEvent("fp:ok:starts", "first")
	failingEvent := newEvent("fp:fail:starts", "second")
	err := e.HandleEvents(context.Background(), []event.Event{okEvent, failingEvent})
	if !errors.Is(err, prepareErr) {
		t.Fatalf("HandleEvents() error = %v, want %v", err, prepareErr)
	}
	if len(observer.observations) != 1 {
		t.Fatalf("observations = %#v, want only failed event", observer.observations)
	}
	obs := observer.observations[0]
	if !reflect.DeepEqual(obs.Event, failingEvent) {
		t.Errorf("observation event = %#v, want %#v", obs.Event, failingEvent)
	}
	if obs.Outcome != OutcomeFailed {
		t.Errorf("observation outcome = %q, want %q", obs.Outcome, OutcomeFailed)
	}
	assertObservationAttribution(t, obs, 1, "second")
	if !errors.Is(obs.Err, prepareErr) {
		t.Errorf("observation error = %v, want %v", obs.Err, prepareErr)
	}
	wantLog := []string{"prepare:first", "prepare:second"}
	if got := eventsLog.snapshot(); !reflect.DeepEqual(got, wantLog) {
		t.Errorf("action log = %v, want %v", got, wantLog)
	}
	if state := readDedupeState(t, path); len(state) != 0 {
		t.Errorf("dedupe state = %v, want empty", state)
	}
}

func TestObserverReceivesInternalFailureWithoutRoute(t *testing.T) {
	ev := newEvent("fp:seen:starts", "first")
	path := filepath.Join(t.TempDir(), "state", "dedupe.json")
	writeDedupeState(t, path, map[string]time.Time{dedupeKey(ev): time.Now().UTC()})
	store, err := dedupe.Open(path)
	if err != nil {
		t.Fatalf("dedupe.Open() error = %v", err)
	}
	blockDedupeWrites(t, path)

	eventsLog := &eventLog{}
	actionStub := &stubAction{name: "spawn_agent", log: eventsLog}
	registry := action.NewRegistry(actionStub)
	r := newTestRouter(t, []config.Route{
		{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
	}, registry)
	observer := &recordingObserver{}
	e := New(r, registry, store, context.Background(), discardLogger())
	e.SetObserver(observer)

	err = e.HandleEvents(context.Background(), []event.Event{ev})
	if err == nil || !strings.Contains(err.Error(), "check dedupe key") {
		t.Fatalf("HandleEvents() error = %v, want check dedupe key error", err)
	}
	if len(observer.observations) != 1 {
		t.Fatalf("observations = %#v, want 1", observer.observations)
	}
	obs := observer.observations[0]
	if !reflect.DeepEqual(obs.Event, ev) {
		t.Errorf("observation event = %#v, want %#v", obs.Event, ev)
	}
	if obs.Outcome != OutcomeFailed {
		t.Errorf("observation outcome = %q, want %q", obs.Outcome, OutcomeFailed)
	}
	assertNoObservationAttribution(t, obs)
	if obs.Err == nil || !strings.Contains(obs.Err.Error(), "check dedupe key") {
		t.Errorf("observation error = %v, want check dedupe key error", obs.Err)
	}
	if got := eventsLog.snapshot(); len(got) != 0 {
		t.Errorf("action log = %v, want empty", got)
	}
}

func TestObserverReceivesDedupeRecordFailureAfterExecute(t *testing.T) {
	path, store := newDedupeStore(t)
	blockDedupeWrites(t, path)
	eventsLog := &eventLog{}
	actionStub := &stubAction{name: "spawn_agent", log: eventsLog}
	registry := action.NewRegistry(actionStub)
	r := newTestRouter(t, []config.Route{
		{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
	}, registry)
	observer := &recordingObserver{}
	e := New(r, registry, store, context.Background(), discardLogger())
	e.SetObserver(observer)

	ev := newEvent("fp:record:starts", "first")
	err := e.HandleEvents(context.Background(), []event.Event{ev})
	if err == nil || !strings.Contains(err.Error(), "record dedupe key") {
		t.Fatalf("HandleEvents() error = %v, want record dedupe key error", err)
	}
	if len(observer.observations) != 1 {
		t.Fatalf("observations = %#v, want only failed observation", observer.observations)
	}
	obs := observer.observations[0]
	if obs.Outcome != OutcomeFailed {
		t.Errorf("observation outcome = %q, want %q", obs.Outcome, OutcomeFailed)
	}
	assertObservationAttribution(t, obs, 0, "spawn_agent")
	if obs.Err == nil || !strings.Contains(obs.Err.Error(), "record dedupe key") {
		t.Errorf("observation error = %v, want record dedupe key error", obs.Err)
	}
	wantLog := []string{"prepare:spawn_agent", "execute:spawn_agent"}
	if got := eventsLog.snapshot(); !reflect.DeepEqual(got, wantLog) {
		t.Errorf("action log = %v, want %v", got, wantLog)
	}
}

func TestObserverFailureIsLoggedAndSwallowed(t *testing.T) {
	t.Run("success path", func(t *testing.T) {
		path, store := newDedupeStore(t)
		eventsLog := &eventLog{}
		actionStub := &stubAction{name: "spawn_agent", log: eventsLog}
		registry := action.NewRegistry(actionStub)
		r := newTestRouter(t, []config.Route{
			{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
		}, registry)
		observerErr := errors.New("observer unavailable")
		observer := &recordingObserver{err: observerErr}
		var logBuf bytes.Buffer
		e := New(r, registry, store, context.Background(), log.New(&logBuf, "", 0))
		e.SetObserver(observer)

		ev := newEvent("fp:obsfail:starts", "first")
		if err := e.HandleEvents(context.Background(), []event.Event{ev}); err != nil {
			t.Fatalf("HandleEvents() error = %v, want nil", err)
		}
		if len(observer.observations) != 1 || observer.observations[0].Outcome != OutcomeSucceeded {
			t.Fatalf("observations = %#v, want one succeeded observation", observer.observations)
		}
		if state := readDedupeState(t, path); len(state) != 1 {
			t.Errorf("dedupe state = %v, want one key", state)
		}
		got := logBuf.String()
		if !strings.Contains(got, "observe event outcome") || !strings.Contains(got, observerErr.Error()) {
			t.Errorf("log = %q, want observer error", got)
		}
		wantLog := []string{"prepare:spawn_agent", "execute:spawn_agent"}
		if gotLog := eventsLog.snapshot(); !reflect.DeepEqual(gotLog, wantLog) {
			t.Errorf("action log = %v, want %v", gotLog, wantLog)
		}
	})

	t.Run("engine error preserved", func(t *testing.T) {
		_, store := newDedupeStore(t)
		eventsLog := &eventLog{}
		executeErr := errors.New("spawn failed")
		actionStub := &stubAction{name: "spawn_agent", log: eventsLog, executeErr: executeErr}
		registry := action.NewRegistry(actionStub)
		r := newTestRouter(t, []config.Route{
			{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
		}, registry)
		observerErr := errors.New("observer unavailable")
		observer := &recordingObserver{err: observerErr}
		var logBuf bytes.Buffer
		e := New(r, registry, store, context.Background(), log.New(&logBuf, "", 0))
		e.SetObserver(observer)

		ev := newEvent("fp:obsfailerr:starts", "first")
		err := e.HandleEvents(context.Background(), []event.Event{ev})
		if !errors.Is(err, executeErr) {
			t.Fatalf("HandleEvents() error = %v, want %v", err, executeErr)
		}
		if len(observer.observations) != 1 || observer.observations[0].Outcome != OutcomeFailed {
			t.Fatalf("observations = %#v, want one failed observation", observer.observations)
		}
		if !strings.Contains(logBuf.String(), observerErr.Error()) {
			t.Errorf("log = %q, want observer error", logBuf.String())
		}
	})
}

func TestNilObserverPreservesExistingBehavior(t *testing.T) {
	t.Run("mixed batch keeps prepare execute duplicate and unmatched behavior", func(t *testing.T) {
		dup := newEvent("fp:dup:starts", "first")
		unmatched := newEvent("fp:none:starts", "other")
		ok := newEvent("fp:ok:starts", "first")
		path := filepath.Join(t.TempDir(), "state", "dedupe.json")
		writeDedupeState(t, path, map[string]time.Time{dedupeKey(dup): time.Now().UTC()})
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
		var logBuf bytes.Buffer
		e := New(r, registry, store, context.Background(), log.New(&logBuf, "", 0))

		if err := e.HandleEvents(context.Background(), []event.Event{dup, unmatched, ok}); err != nil {
			t.Fatalf("HandleEvents() error = %v, want nil", err)
		}
		wantLog := []string{"prepare:spawn_agent", "execute:spawn_agent"}
		if got := eventsLog.snapshot(); !reflect.DeepEqual(got, wantLog) {
			t.Errorf("action log = %v, want %v", got, wantLog)
		}
		state := readDedupeState(t, path)
		if _, exists := state[dedupeKey(dup)]; !exists {
			t.Errorf("dedupe state missing duplicate key %q: %v", dedupeKey(dup), state)
		}
		if _, exists := state[dedupeKey(ok)]; !exists {
			t.Errorf("dedupe state missing successful key %q: %v", dedupeKey(ok), state)
		}
		if _, exists := state[dedupeKey(unmatched)]; exists {
			t.Errorf("dedupe state contains unmatched key %q: %v", dedupeKey(unmatched), state)
		}
		if !strings.Contains(logBuf.String(), "no route") {
			t.Errorf("log = %q, want no-route message", logBuf.String())
		}
	})

	t.Run("failure return value unchanged", func(t *testing.T) {
		path, store := newDedupeStore(t)
		eventsLog := &eventLog{}
		prepareErr := errors.New("bad template")
		actionStub := &stubAction{name: "spawn_agent", log: eventsLog, prepareErr: prepareErr}
		registry := action.NewRegistry(actionStub)
		r := newTestRouter(t, []config.Route{
			{Match: map[string]string{"labels.alertname": "first"}, Action: "spawn_agent"},
		}, registry)
		e := New(r, registry, store, context.Background(), discardLogger())

		ev := newEvent("fp:nilfail:starts", "first")
		err := e.HandleEvents(context.Background(), []event.Event{ev})
		if !errors.Is(err, prepareErr) {
			t.Fatalf("HandleEvents() error = %v, want %v", err, prepareErr)
		}
		if got := eventsLog.snapshot(); !reflect.DeepEqual(got, []string{"prepare:spawn_agent"}) {
			t.Errorf("action log = %v, want prepare only", got)
		}
		if state := readDedupeState(t, path); len(state) != 0 {
			t.Errorf("dedupe state = %v, want empty", state)
		}
	})
}
