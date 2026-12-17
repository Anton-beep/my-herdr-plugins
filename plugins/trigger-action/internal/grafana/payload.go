package grafana

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/event"
)

const (
	eventSource          = "grafana"
	eventKindAlertFiring = "alert.firing"
)

// ParseResult contains the firing alert events parsed from one webhook payload.
type ParseResult struct {
	Events          []event.Event
	TruncatedAlerts int
}

type webhookPayload struct {
	Receiver          string            `json:"receiver"`
	Status            string            `json:"status"`
	Alerts            []webhookAlert    `json:"alerts"`
	GroupLabels       map[string]string `json:"groupLabels"`
	CommonLabels      map[string]string `json:"commonLabels"`
	CommonAnnotations map[string]string `json:"commonAnnotations"`
	ExternalURL       string            `json:"externalURL"`
	Version           string            `json:"version"`
	GroupKey          string            `json:"groupKey"`
	TruncatedAlerts   int               `json:"truncatedAlerts"`
	Title             string            `json:"title"`
	State             string            `json:"state"`
	Message           string            `json:"message"`
	OrgID             int               `json:"orgId"`
}

type webhookAlert struct {
	Status       string            `json:"status"`
	Labels       map[string]string `json:"labels"`
	Annotations  map[string]string `json:"annotations"`
	StartsAt     string            `json:"startsAt"`
	EndsAt       string            `json:"endsAt"`
	GeneratorURL string            `json:"generatorURL"`
	Fingerprint  string            `json:"fingerprint"`
	SilenceURL   string            `json:"silenceURL"`
	DashboardURL string            `json:"dashboardURL"`
	PanelURL     string            `json:"panelURL"`
	ImageURL     string            `json:"imageURL"`
	Values       map[string]any    `json:"values"`
}

// ParseEvents parses a Grafana alert webhook payload and returns one event per
// firing alert, skipping resolved alerts.
func ParseEvents(body []byte) (ParseResult, error) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()

	var payload webhookPayload
	if err := dec.Decode(&payload); err != nil {
		return ParseResult{}, fmt.Errorf("parse grafana payload: decode JSON: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err == nil {
			return ParseResult{}, fmt.Errorf("parse grafana payload: unexpected trailing JSON data")
		}
		return ParseResult{}, fmt.Errorf("parse grafana payload: decode trailing data: %w", err)
	}

	var events []event.Event
	for i, alert := range payload.Alerts {
		status := strings.ToLower(strings.TrimSpace(alert.Status))
		if status != "firing" {
			continue
		}

		if strings.TrimSpace(alert.Fingerprint) == "" {
			return ParseResult{}, fmt.Errorf("parse grafana payload: alerts[%d]: missing fingerprint", i)
		}
		startsAtRaw := strings.TrimSpace(alert.StartsAt)
		if startsAtRaw == "" {
			return ParseResult{}, fmt.Errorf("parse grafana payload: alerts[%d]: missing startsAt", i)
		}
		startsAt, err := time.Parse(time.RFC3339Nano, startsAtRaw)
		if err != nil {
			return ParseResult{}, fmt.Errorf("parse grafana payload: alerts[%d]: invalid startsAt: %w", i, err)
		}
		normalizedStartsAt := startsAt.UTC().Format(time.RFC3339Nano)

		fields := map[string]any{
			"labels":            copyStringMap(alert.Labels),
			"annotations":       copyStringMap(alert.Annotations),
			"values":            stringifyValues(alert.Values),
			"fingerprint":       alert.Fingerprint,
			"startsAt":          normalizedStartsAt,
			"endsAt":            alert.EndsAt,
			"status":            status,
			"generatorURL":      alert.GeneratorURL,
			"dashboardURL":      alert.DashboardURL,
			"panelURL":          alert.PanelURL,
			"silenceURL":        alert.SilenceURL,
			"imageURL":          alert.ImageURL,
			"receiver":          payload.Receiver,
			"orgID":             payload.OrgID,
			"orgId":             payload.OrgID,
			"groupLabels":       copyStringMap(payload.GroupLabels),
			"commonLabels":      copyStringMap(payload.CommonLabels),
			"commonAnnotations": copyStringMap(payload.CommonAnnotations),
			"externalURL":       payload.ExternalURL,
			"title":             payload.Title,
			"message":           payload.Message,
			"version":           payload.Version,
			"groupKey":          payload.GroupKey,
			"truncatedAlerts":   payload.TruncatedAlerts,
			"state":             payload.State,
		}

		events = append(events, event.Event{
			Source: eventSource,
			Kind:   eventKindAlertFiring,
			ID:     alert.Fingerprint + ":" + normalizedStartsAt,
			Fields: fields,
		})
	}

	return ParseResult{
		Events:          events,
		TruncatedAlerts: payload.TruncatedAlerts,
	}, nil
}

func copyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func stringifyValues(in map[string]any) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		if value == nil {
			out[key] = ""
			continue
		}
		out[key] = fmt.Sprint(value)
	}
	return out
}
