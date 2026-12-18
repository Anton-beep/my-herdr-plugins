package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNewClientDefaults(t *testing.T) {
	client := NewClient()
	if client == nil {
		t.Fatal("NewClient() = nil, want non-nil")
	}
	if client.BaseURL != "https://api.telegram.org" {
		t.Errorf("NewClient().BaseURL = %q, want %q", client.BaseURL, "https://api.telegram.org")
	}
	if client.HTTPClient == nil {
		t.Fatal("NewClient().HTTPClient = nil, want non-nil")
	}
	if client.HTTPClient.Timeout != 10*time.Second {
		t.Errorf("NewClient().HTTPClient.Timeout = %v, want %v", client.HTTPClient.Timeout, 10*time.Second)
	}
}

type capturedRequest struct {
	method      string
	path        string
	contentType string
	body        []byte
}

func TestSendMessagePostsJSON(t *testing.T) {
	requests := make(chan capturedRequest, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		requests <- capturedRequest{
			method:      r.Method,
			path:        r.URL.Path,
			contentType: r.Header.Get("Content-Type"),
			body:        body,
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	defer srv.Close()

	client := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	const chatID = "-1001234567890"
	const text = "✅ Agent finished"
	if err := client.SendMessage(context.Background(), "secret-token", chatID, text); err != nil {
		t.Fatalf("SendMessage() error = %v, want nil", err)
	}

	var got capturedRequest
	select {
	case got = <-requests:
	default:
		t.Fatal("server received no request")
	}

	if got.method != http.MethodPost {
		t.Errorf("request method = %q, want %q", got.method, http.MethodPost)
	}
	if got.path != "/botsecret-token/sendMessage" {
		t.Errorf("request path = %q, want %q", got.path, "/botsecret-token/sendMessage")
	}
	if got.contentType != "application/json" {
		t.Errorf("Content-Type = %q, want %q", got.contentType, "application/json")
	}

	var payload map[string]any
	if err := json.Unmarshal(got.body, &payload); err != nil {
		t.Fatalf("decode request body %q: %v", got.body, err)
	}
	if len(payload) != 3 {
		t.Errorf("payload keys = %v, want exactly chat_id, text, disable_web_page_preview", payload)
	}
	if payload["chat_id"] != chatID {
		t.Errorf("payload chat_id = %#v, want %q", payload["chat_id"], chatID)
	}
	if payload["text"] != text {
		t.Errorf("payload text = %#v, want %q", payload["text"], text)
	}
	if payload["disable_web_page_preview"] != true {
		t.Errorf("payload disable_web_page_preview = %#v, want true", payload["disable_web_page_preview"])
	}
}

func TestSendMessageNon2xxError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"ok":false,"description":"Bad Request: chat not found"}`)
	}))
	defer srv.Close()

	client := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	err := client.SendMessage(context.Background(), "secret-token", "12345", "hello")
	if err == nil {
		t.Fatal("SendMessage() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "400") {
		t.Errorf("SendMessage() error = %q, want it to include %q", err, "400")
	}
	if !strings.Contains(err.Error(), "Bad Request: chat not found") {
		t.Errorf("SendMessage() error = %q, want it to include %q", err, "Bad Request: chat not found")
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Errorf("SendMessage() error leaks token: %q", err)
	}
}

func TestSendMessageCapsErrorBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, strings.Repeat("x", 10000)+"TAIL-MARKER")
	}))
	defer srv.Close()

	client := &Client{BaseURL: srv.URL, HTTPClient: srv.Client()}
	err := client.SendMessage(context.Background(), "secret-token", "12345", "hello")
	if err == nil {
		t.Fatal("SendMessage() error = nil, want error")
	}
	if strings.Contains(err.Error(), "TAIL-MARKER") {
		t.Errorf("SendMessage() error contains truncated tail marker: %q", err)
	}
	if got := len(err.Error()); got >= 5000 {
		t.Errorf("SendMessage() error length = %d, want < 5000", got)
	}
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestSendMessageRedactsTransportError(t *testing.T) {
	client := &Client{
		BaseURL: "https://api.telegram.org",
		HTTPClient: &http.Client{
			Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				return nil, errors.New("connection refused")
			}),
		},
	}

	err := client.SendMessage(context.Background(), "super-secret-token", "12345", "hello")
	if err == nil {
		t.Fatal("SendMessage() error = nil, want error")
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Errorf("SendMessage() error leaks token: %q", err)
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("SendMessage() error = %q, want it to include %q", err, "connection refused")
	}
}
