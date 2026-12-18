package grafana

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/config"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/herdr"
	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/snapshot"
)

const triggerTestPath = "/webhooks/grafana"

type stubTriggerHandler struct {
	mu    sync.Mutex
	calls [][]event.Event
	err   error
}

func (s *stubTriggerHandler) handle(ctx context.Context, events []event.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, append([]event.Event(nil), events...))
	return s.err
}

func (s *stubTriggerHandler) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.calls)
}

func triggerTestConfig() config.Config {
	return config.Config{
		ListenAddr:  "127.0.0.1:0",
		WebhookPath: triggerTestPath,
		Grafana: config.Grafana{
			HMACSecret:              "test-secret",
			SignatureHeader:         grafanaTestSignatureHeader,
			TimestampMaxSkewSeconds: 300,
		},
	}
}

func newTestTrigger(cfg config.Config, logger *log.Logger) *Trigger {
	if logger == nil {
		logger = log.New(&bytes.Buffer{}, "", 0)
	}
	return NewTrigger(cfg, logger)
}

func signedTriggerRequest(method, path string, body []byte, secret string) *http.Request {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set(grafanaTestSignatureHeader, grafanaSignBody(secret, body))
	return req
}

func TestHandlerAcceptsSignedFiringWebhook(t *testing.T) {
	const secret = "test-secret"
	body := []byte(`{
		"status": "firing",
		"alerts": [
			{
				"status": "firing",
				"fingerprint": "fp-one",
				"startsAt": "2026-01-02T03:04:05Z",
				"labels": {"alertname": "High CPU usage"}
			}
		]
	}`)

	stub := &stubTriggerHandler{}
	trig := newTestTrigger(triggerTestConfig(), nil)
	handler := trig.Handler(stub.handle)

	req := signedTriggerRequest(http.MethodPost, triggerTestPath, body, secret)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, http.StatusOK, rec.Body.String())
	}
	if stub.callCount() != 1 {
		t.Fatalf("handle calls = %d, want 1", stub.callCount())
	}
	if len(stub.calls[0]) != 1 {
		t.Fatalf("len(events) = %d, want 1", len(stub.calls[0]))
	}
	ev := stub.calls[0][0]
	if ev.Source != "grafana" {
		t.Errorf("event Source = %q, want %q", ev.Source, "grafana")
	}
	if ev.ID != "fp-one:2026-01-02T03:04:05Z" {
		t.Errorf("event ID = %q, want %q", ev.ID, "fp-one:2026-01-02T03:04:05Z")
	}
}

func TestHandlerRejectsBadRequestsAndAuth(t *testing.T) {
	const secret = "test-secret"
	validBody := []byte(`{"status":"firing","alerts":[{"status":"firing","fingerprint":"fp","startsAt":"2026-01-02T03:04:05Z"}]}`)

	t.Run("wrong path returns 404", func(t *testing.T) {
		stub := &stubTriggerHandler{}
		handler := newTestTrigger(triggerTestConfig(), nil).Handler(stub.handle)

		req := signedTriggerRequest(http.MethodPost, "/other", validBody, secret)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
		}
		if stub.callCount() != 0 {
			t.Fatalf("handle calls = %d, want 0", stub.callCount())
		}
	})

	t.Run("GET returns 405 with Allow POST", func(t *testing.T) {
		stub := &stubTriggerHandler{}
		handler := newTestTrigger(triggerTestConfig(), nil).Handler(stub.handle)

		req := httptest.NewRequest(http.MethodGet, triggerTestPath, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
		}
		if allow := rec.Header().Get("Allow"); allow != http.MethodPost {
			t.Fatalf("Allow header = %q, want %q", allow, http.MethodPost)
		}
		if stub.callCount() != 0 {
			t.Fatalf("handle calls = %d, want 0", stub.callCount())
		}
	})

	t.Run("missing signature returns 401", func(t *testing.T) {
		stub := &stubTriggerHandler{}
		handler := newTestTrigger(triggerTestConfig(), nil).Handler(stub.handle)

		req := httptest.NewRequest(http.MethodPost, triggerTestPath, bytes.NewReader(validBody))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
		}
		if stub.callCount() != 0 {
			t.Fatalf("handle calls = %d, want 0", stub.callCount())
		}
	})

	t.Run("bad signature returns 401", func(t *testing.T) {
		stub := &stubTriggerHandler{}
		handler := newTestTrigger(triggerTestConfig(), nil).Handler(stub.handle)

		req := signedTriggerRequest(http.MethodPost, triggerTestPath, validBody, "wrong-secret")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
		}
		if stub.callCount() != 0 {
			t.Fatalf("handle calls = %d, want 0", stub.callCount())
		}
	})

	t.Run("mixed valid and invalid firing batch returns 400", func(t *testing.T) {
		stub := &stubTriggerHandler{}
		handler := newTestTrigger(triggerTestConfig(), nil).Handler(stub.handle)

		body := []byte(`{
			"status": "firing",
			"alerts": [
				{"status": "firing", "fingerprint": "fp-ok", "startsAt": "2026-01-02T03:04:05Z"},
				{"status": "firing", "startsAt": "2026-01-02T03:04:05Z"}
			]
		}`)
		req := signedTriggerRequest(http.MethodPost, triggerTestPath, body, secret)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
		}
		if stub.callCount() != 0 {
			t.Fatalf("handle calls = %d, want 0", stub.callCount())
		}
	})

	t.Run("malformed JSON returns 400", func(t *testing.T) {
		stub := &stubTriggerHandler{}
		handler := newTestTrigger(triggerTestConfig(), nil).Handler(stub.handle)

		req := signedTriggerRequest(http.MethodPost, triggerTestPath, []byte(`{"alerts":`), secret)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
		}
		if stub.callCount() != 0 {
			t.Fatalf("handle calls = %d, want 0", stub.callCount())
		}
	})

	t.Run("body over 1MiB returns 413", func(t *testing.T) {
		stub := &stubTriggerHandler{}
		handler := newTestTrigger(triggerTestConfig(), nil).Handler(stub.handle)

		body := bytes.Repeat([]byte("a"), (1<<20)+1)
		req := signedTriggerRequest(http.MethodPost, triggerTestPath, body, secret)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusRequestEntityTooLarge)
		}
		if stub.callCount() != 0 {
			t.Fatalf("handle calls = %d, want 0", stub.callCount())
		}
	})
}

func TestHandlerPassesBatchAndMapsErrors(t *testing.T) {
	const secret = "test-secret"
	batchBody := []byte(`{
		"status": "firing",
		"alerts": [
			{"status": "firing", "fingerprint": "fp-1", "startsAt": "2026-01-02T03:04:05Z"},
			{"status": "firing", "fingerprint": "fp-2", "startsAt": "2026-01-02T03:04:06Z"}
		]
	}`)
	noFiringBody := []byte(`{
		"status": "resolved",
		"alerts": [
			{"status": "resolved", "fingerprint": "fp-1", "startsAt": "2026-01-02T03:04:05Z"}
		]
	}`)

	t.Run("two firing alerts passed as one batch", func(t *testing.T) {
		stub := &stubTriggerHandler{}
		handler := newTestTrigger(triggerTestConfig(), nil).Handler(stub.handle)

		req := signedTriggerRequest(http.MethodPost, triggerTestPath, batchBody, secret)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		if stub.callCount() != 1 {
			t.Fatalf("handle calls = %d, want 1", stub.callCount())
		}
		if len(stub.calls[0]) != 2 {
			t.Fatalf("len(events) = %d, want 2", len(stub.calls[0]))
		}
		if stub.calls[0][0].ID != "fp-1:2026-01-02T03:04:05Z" {
			t.Errorf("events[0].ID = %q, want %q", stub.calls[0][0].ID, "fp-1:2026-01-02T03:04:05Z")
		}
		if stub.calls[0][1].ID != "fp-2:2026-01-02T03:04:06Z" {
			t.Errorf("events[1].ID = %q, want %q", stub.calls[0][1].ID, "fp-2:2026-01-02T03:04:06Z")
		}
	})

	t.Run("herdr server not running maps to 503", func(t *testing.T) {
		stub := &stubTriggerHandler{err: fmt.Errorf("execute action: %w", herdr.ErrServerNotRunning)}
		handler := newTestTrigger(triggerTestConfig(), nil).Handler(stub.handle)

		req := signedTriggerRequest(http.MethodPost, triggerTestPath, batchBody, secret)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
		}
		if stub.callCount() != 1 {
			t.Fatalf("handle calls = %d, want 1", stub.callCount())
		}
	})

	t.Run("other handler error maps to 500", func(t *testing.T) {
		stub := &stubTriggerHandler{err: errors.New("boom")}
		handler := newTestTrigger(triggerTestConfig(), nil).Handler(stub.handle)

		req := signedTriggerRequest(http.MethodPost, triggerTestPath, batchBody, secret)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusInternalServerError)
		}
		if stub.callCount() != 1 {
			t.Fatalf("handle calls = %d, want 1", stub.callCount())
		}
	})

	t.Run("no firing alerts returns 200 without handle", func(t *testing.T) {
		stub := &stubTriggerHandler{}
		handler := newTestTrigger(triggerTestConfig(), nil).Handler(stub.handle)

		req := signedTriggerRequest(http.MethodPost, triggerTestPath, noFiringBody, secret)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
		}
		if stub.callCount() != 0 {
			t.Fatalf("handle calls = %d, want 0", stub.callCount())
		}
	})
}

func TestHandlerAuthFailureLogsOmitSecretAndSignature(t *testing.T) {
	const secret = "test-secret"
	var logs bytes.Buffer
	stub := &stubTriggerHandler{}
	handler := newTestTrigger(triggerTestConfig(), log.New(&logs, "", 0)).Handler(stub.handle)

	body := []byte(`{"status":"firing","alerts":[{"status":"firing","fingerprint":"fp","startsAt":"2026-01-02T03:04:05Z"}]}`)
	supplied := grafanaSignBody("wrong-secret", body)
	req := httptest.NewRequest(http.MethodPost, triggerTestPath, bytes.NewReader(body))
	req.Header.Set(grafanaTestSignatureHeader, supplied)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if stub.callCount() != 0 {
		t.Fatalf("handle calls = %d, want 0", stub.callCount())
	}
	output := logs.String()
	if !strings.Contains(output, "authentication failed") {
		t.Errorf("logs = %q, want authentication failure message", output)
	}
	if strings.Contains(output, secret) {
		t.Errorf("logs = %q, must not contain configured secret", output)
	}
	if strings.Contains(output, supplied) {
		t.Errorf("logs = %q, must not contain supplied signature", output)
	}
}

func TestHandlerLogsTruncatedAlertsWarning(t *testing.T) {
	const secret = "test-secret"
	body := []byte(`{
		"status": "firing",
		"truncatedAlerts": 3,
		"alerts": [
			{"status": "firing", "fingerprint": "fp-1", "startsAt": "2026-01-02T03:04:05Z"}
		]
	}`)

	var logs bytes.Buffer
	stub := &stubTriggerHandler{}
	handler := newTestTrigger(triggerTestConfig(), log.New(&logs, "", 0)).Handler(stub.handle)

	req := signedTriggerRequest(http.MethodPost, triggerTestPath, body, secret)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	output := logs.String()
	if !strings.Contains(output, "truncated") {
		t.Errorf("logs = %q, want warning mentioning truncated alerts", output)
	}
	if !strings.Contains(output, strconv.Itoa(3)) {
		t.Errorf("logs = %q, want warning containing count %d", output, 3)
	}
}

func TestHandlerTimestampHeaderVerification(t *testing.T) {
	const secret = "test-secret"
	body := []byte(`{"status":"firing","alerts":[{"status":"firing","fingerprint":"fp-1","startsAt":"2026-01-02T03:04:05Z"}]}`)
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	cfg := triggerTestConfig()
	cfg.Grafana.TimestampHeader = grafanaTestTimestampHeader
	trig := newTestTrigger(cfg, nil)
	trig.Verifier.Now = func() time.Time { return now }
	stub := &stubTriggerHandler{}
	handler := trig.Handler(stub.handle)

	signedRequest := func(timestamp string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, triggerTestPath, bytes.NewReader(body))
		req.Header.Set(grafanaTestTimestampHeader, timestamp)
		req.Header.Set(grafanaTestSignatureHeader, grafanaSignTimestamp(secret, timestamp, body))
		return req
	}

	validTimestamp := strconv.FormatInt(now.Unix(), 10)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, signedRequest(validTimestamp))
	if rec.Code != http.StatusOK {
		t.Fatalf("valid timestamp status = %d, want %d", rec.Code, http.StatusOK)
	}

	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, signedRequest(strconv.FormatInt(now.Add(-10*time.Minute).Unix(), 10)))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("stale timestamp status = %d, want %d", rec.Code, http.StatusUnauthorized)
	}
	if stub.callCount() != 1 {
		t.Fatalf("handle calls = %d, want 1", stub.callCount())
	}
}

func TestDescriptor(t *testing.T) {
	cfg := triggerTestConfig()
	cfg.ListenAddr = "127.0.0.1:8787"
	cfg.WebhookPath = "/webhooks/custom"

	got := NewTrigger(cfg, nil).Descriptor()
	want := snapshot.Trigger{
		ID:       "grafana",
		Name:     "Grafana webhook",
		Kind:     "webhook",
		Endpoint: "http://127.0.0.1:8787/webhooks/custom",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Descriptor() = %#v, want %#v", got, want)
	}
}

func TestNewTriggerDefaultsAndName(t *testing.T) {
	cfg := triggerTestConfig()
	cfg.Grafana.TimestampHeader = grafanaTestTimestampHeader
	cfg.Grafana.TimestampMaxSkewSeconds = 120

	trig := NewTrigger(cfg, nil)

	if trig.Name() != "grafana" {
		t.Errorf("Name() = %q, want %q", trig.Name(), "grafana")
	}
	if trig.Addr != cfg.ListenAddr {
		t.Errorf("Addr = %q, want %q", trig.Addr, cfg.ListenAddr)
	}
	if trig.Path != cfg.WebhookPath {
		t.Errorf("Path = %q, want %q", trig.Path, cfg.WebhookPath)
	}
	if trig.Verifier.Secret != cfg.Grafana.HMACSecret {
		t.Errorf("Verifier.Secret = %q, want configured secret", trig.Verifier.Secret)
	}
	if trig.Verifier.SignatureHeader != cfg.Grafana.SignatureHeader {
		t.Errorf("Verifier.SignatureHeader = %q, want %q", trig.Verifier.SignatureHeader, cfg.Grafana.SignatureHeader)
	}
	if trig.Verifier.TimestampHeader != cfg.Grafana.TimestampHeader {
		t.Errorf("Verifier.TimestampHeader = %q, want %q", trig.Verifier.TimestampHeader, cfg.Grafana.TimestampHeader)
	}
	if trig.Verifier.MaxSkew != 120*time.Second {
		t.Errorf("Verifier.MaxSkew = %v, want %v", trig.Verifier.MaxSkew, 120*time.Second)
	}
	if trig.Logger == nil {
		t.Error("Logger = nil, want default logger")
	}
	if trig.ShutdownTimeout != 15*time.Second {
		t.Errorf("ShutdownTimeout = %v, want %v", trig.ShutdownTimeout, 15*time.Second)
	}
}

func TestRunShutsDownOnContextCancel(t *testing.T) {
	stub := &stubTriggerHandler{}
	trig := newTestTrigger(triggerTestConfig(), nil)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- trig.Run(ctx, stub.handle)
	}()

	time.Sleep(50 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run() after cancel error = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not return after context cancellation")
	}
}

func TestRunReturnsListenErrorBeforeCancel(t *testing.T) {
	cfg := triggerTestConfig()
	cfg.ListenAddr = "127.0.0.1:-1"
	trig := newTestTrigger(cfg, nil)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() {
		done <- trig.Run(ctx, (&stubTriggerHandler{}).handle)
	}()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Run() with invalid listen addr error = nil, want error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run() did not return listen error")
	}
}
