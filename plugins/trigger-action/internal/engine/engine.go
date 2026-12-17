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

type preparedAction struct {
	key      string
	action   action.Action
	prepared action.Prepared
	event    event.Event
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
				continue
			}
			seenInBatch[key] = true
			seen, err := e.store.Seen(key)
			if err != nil {
				return fmt.Errorf("handle event %d: check dedupe key %q: %w", i, key, err)
			}
			if seen {
				continue
			}
		}

		invocation, ok := e.router.Route(ev)
		if !ok {
			e.logger.Printf("no route for event source=%q kind=%q id=%q", ev.Source, ev.Kind, ev.ID)
			continue
		}

		act, ok := e.actions.Get(invocation.Action)
		if !ok {
			return fmt.Errorf("handle event %d: action %q not found", i, invocation.Action)
		}

		item, err := act.Prepare(action.Request{Event: ev, Params: invocation.Params})
		if err != nil {
			return fmt.Errorf("handle event %d: prepare action %q: %w", i, invocation.Action, err)
		}

		prepared = append(prepared, preparedAction{
			key:      key,
			action:   act,
			prepared: item,
			event:    ev,
		})
	}

	for _, item := range prepared {
		actionCtx, cancel := context.WithTimeout(e.baseCtx, e.actionTimeout)
		err := item.action.Execute(actionCtx, item.prepared)
		cancel()
		if err != nil {
			return fmt.Errorf("handle event source=%q id=%q: execute action %q: %w", item.event.Source, item.event.ID, item.action.Name(), err)
		}
		if item.key != "" {
			if err := e.store.Record(item.key); err != nil {
				return fmt.Errorf("handle event source=%q id=%q: record dedupe key %q: %w", item.event.Source, item.event.ID, item.key, err)
			}
		}
	}

	return nil
}
