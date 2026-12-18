// Package engine serializes event handling through routing, preparation, and
// action execution.
package engine

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/action"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/dedupe"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/router"
)

const defaultActionTimeout = 90 * time.Second

// Engine routes, prepares, and executes event batches sequentially.
type Engine struct {
	router        *router.Router
	actions       *action.Registry
	store         *dedupe.Store
	baseCtx       context.Context
	logger        *log.Logger
	actionTimeout time.Duration
	observer      Observer
	mu            sync.Mutex
}

// New returns an engine with default background context, logger, and 90-second
// action timeout.
func New(r *router.Router, actions *action.Registry, store *dedupe.Store, baseCtx context.Context, logger *log.Logger) *Engine {
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	if logger == nil {
		logger = log.Default()
	}
	return &Engine{
		router:        r,
		actions:       actions,
		store:         store,
		baseCtx:       baseCtx,
		logger:        logger,
		actionTimeout: defaultActionTimeout,
	}
}

// SetObserver installs observer for subsequent event outcomes. A nil observer
// disables observation.
func (e *Engine) SetObserver(observer Observer) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.observer = observer
}

type preparedAction struct {
	key        string
	routeIndex int
	actionName string
	action     action.Action
	prepared   action.Prepared
	event      event.Event
}

func (e *Engine) observe(ctx context.Context, obs Observation) {
	if e.observer == nil {
		return
	}
	if err := e.observer.ObserveEvent(ctx, obs); err != nil {
		e.logger.Printf("observe event outcome: %v", err)
	}
}

// HandleEvents prepares every event in the batch before executing any action,
// then executes prepared actions in order and records dedupe keys on success.
// ctx is accepted for the handler interface; actions run under the engine's
// base context capped by the action timeout.
func (e *Engine) HandleEvents(ctx context.Context, events []event.Event) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	prepared := make([]preparedAction, 0, len(events))
	seenInBatch := make(map[string]bool)
	for i, ev := range events {
		key := ""
		if ev.ID != "" {
			key = ev.Source + ":" + ev.ID
			if seenInBatch[key] {
				e.observe(ctx, Observation{Event: ev, Outcome: OutcomeDuplicate})
				continue
			}
			seenInBatch[key] = true
			seen, err := e.store.Seen(key)
			if err != nil {
				wrapped := fmt.Errorf("handle event %d: check dedupe key %q: %w", i, key, err)
				e.observe(ctx, Observation{Event: ev, Outcome: OutcomeFailed, Err: wrapped})
				return wrapped
			}
			if seen {
				e.observe(ctx, Observation{Event: ev, Outcome: OutcomeDuplicate})
				continue
			}
		}

		invocation, ok := e.router.Route(ev)
		if !ok {
			e.logger.Printf("no route for event source=%q kind=%q id=%q", ev.Source, ev.Kind, ev.ID)
			e.observe(ctx, Observation{Event: ev, Outcome: OutcomeUnmatched})
			continue
		}

		act, ok := e.actions.Get(invocation.Action)
		if !ok {
			wrapped := fmt.Errorf("handle event %d: action %q not found", i, invocation.Action)
			e.observe(ctx, Observation{
				Event:      ev,
				RouteIndex: routeIndexPtr(invocation.RouteIndex),
				Action:     invocation.Action,
				Outcome:    OutcomeFailed,
				Err:        wrapped,
			})
			return wrapped
		}

		item, err := act.Prepare(action.Request{Event: ev, Params: invocation.Params})
		if err != nil {
			wrapped := fmt.Errorf("handle event %d: prepare action %q: %w", i, invocation.Action, err)
			e.observe(ctx, Observation{
				Event:      ev,
				RouteIndex: routeIndexPtr(invocation.RouteIndex),
				Action:     invocation.Action,
				Outcome:    OutcomeFailed,
				Err:        wrapped,
			})
			return wrapped
		}

		prepared = append(prepared, preparedAction{
			key:        key,
			routeIndex: invocation.RouteIndex,
			actionName: invocation.Action,
			action:     act,
			prepared:   item,
			event:      ev,
		})
	}

	for _, item := range prepared {
		actionCtx, cancel := context.WithTimeout(e.baseCtx, e.actionTimeout)
		err := item.action.Execute(actionCtx, item.prepared)
		cancel()
		if err != nil {
			wrapped := fmt.Errorf("handle event source=%q id=%q: execute action %q: %w", item.event.Source, item.event.ID, item.action.Name(), err)
			e.observe(ctx, Observation{
				Event:      item.event,
				RouteIndex: routeIndexPtr(item.routeIndex),
				Action:     item.actionName,
				Outcome:    OutcomeFailed,
				Err:        wrapped,
			})
			return wrapped
		}
		if item.key != "" {
			if err := e.store.Record(item.key); err != nil {
				wrapped := fmt.Errorf("handle event source=%q id=%q: record dedupe key %q: %w", item.event.Source, item.event.ID, item.key, err)
				e.observe(ctx, Observation{
					Event:      item.event,
					RouteIndex: routeIndexPtr(item.routeIndex),
					Action:     item.actionName,
					Outcome:    OutcomeFailed,
					Err:        wrapped,
				})
				return wrapped
			}
		}
		e.observe(ctx, Observation{
			Event:      item.event,
			RouteIndex: routeIndexPtr(item.routeIndex),
			Action:     item.actionName,
			Outcome:    OutcomeSucceeded,
		})
	}

	return nil
}
