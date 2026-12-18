package grafana

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/herdr"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/snapshot"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/trigger"
)

const (
	maxWebhookBodyBytes    = 1 << 20
	defaultShutdownTimeout = 15 * time.Second
	readHeaderTimeout      = 5 * time.Second
	writeTimeout           = 2 * time.Minute
)

// Trigger serves Grafana alert webhooks over HTTP.
type Trigger struct {
	Addr            string
	Path            string
	Verifier        Verifier
	Logger          *log.Logger
	ShutdownTimeout time.Duration
}

// NewTrigger builds a Grafana HTTP trigger from cfg with a default logger and
// 15-second shutdown timeout.
func NewTrigger(cfg config.Config, logger *log.Logger) *Trigger {
	if logger == nil {
		logger = log.Default()
	}
	return &Trigger{
		Addr: cfg.ListenAddr,
		Path: cfg.WebhookPath,
		Verifier: Verifier{
			Secret:          cfg.Grafana.HMACSecret,
			SignatureHeader: cfg.Grafana.SignatureHeader,
			TimestampHeader: cfg.Grafana.TimestampHeader,
			MaxSkew:         time.Duration(cfg.Grafana.TimestampMaxSkewSeconds) * time.Second,
		},
		Logger:          logger,
		ShutdownTimeout: defaultShutdownTimeout,
	}
}

// Name returns the trigger name.
func (t *Trigger) Name() string {
	return "grafana"
}

// Descriptor returns the runtime snapshot metadata for this webhook trigger.
func (t *Trigger) Descriptor() snapshot.Trigger {
	return snapshot.Trigger{
		ID:       t.Name(),
		Name:     "Grafana webhook",
		Kind:     "webhook",
		Endpoint: "http://" + t.Addr + t.Path,
	}
}

func (t *Trigger) logger() *log.Logger {
	if t.Logger != nil {
		return t.Logger
	}
	return log.Default()
}

// Handler returns the HTTP handler that verifies, parses, and forwards firing
// alerts to handle.
func (t *Trigger) Handler(handle trigger.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != t.Path {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBodyBytes))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		if err := t.Verifier.Verify(r.Header, body); err != nil {
			t.logger().Printf("grafana webhook authentication failed: %v", err)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		result, err := ParseEvents(body)
		if err != nil {
			t.logger().Printf("grafana webhook payload rejected: %v", err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}

		if result.TruncatedAlerts > 0 {
			t.logger().Printf("warning: grafana webhook truncated alerts: count=%d", result.TruncatedAlerts)
		}
		if len(result.Events) == 0 {
			w.WriteHeader(http.StatusOK)
			return
		}

		if err := handle(r.Context(), result.Events); err != nil {
			t.logger().Printf("grafana webhook handling failed: %v", err)
			if errors.Is(err, herdr.ErrServerNotRunning) {
				http.Error(w, "service unavailable", http.StatusServiceUnavailable)
				return
			}
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
}

// Run serves the webhook handler until ctx is canceled or the listener fails.
func (t *Trigger) Run(ctx context.Context, handle trigger.Handler) error {
	srv := &http.Server{
		Addr:              t.Addr,
		Handler:           t.Handler(handle),
		ReadHeaderTimeout: readHeaderTimeout,
		WriteTimeout:      writeTimeout,
	}

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.ListenAndServe()
	}()

	select {
	case err := <-serveErr:
		if err == nil || errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("serve grafana webhook on %s: %w", t.Addr, err)
	case <-ctx.Done():
	}

	timeout := t.ShutdownTimeout
	if timeout <= 0 {
		timeout = defaultShutdownTimeout
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	shutdownErr := srv.Shutdown(shutdownCtx)
	if shutdownErr != nil {
		t.logger().Printf("grafana webhook shutdown failed: %v; closing server", shutdownErr)
		if err := srv.Close(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			t.logger().Printf("close grafana webhook server: %v", err)
		}
	}

	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		if shutdownErr == nil {
			return fmt.Errorf("serve grafana webhook on %s: %w", t.Addr, err)
		}
		t.logger().Printf("grafana webhook server exited after shutdown: %v", err)
	}
	return nil
}
