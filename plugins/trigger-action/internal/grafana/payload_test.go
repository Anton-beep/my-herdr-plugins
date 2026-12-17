package grafana

import (
	"reflect"
	"testing"
)

func mustParseGrafanaEvents(t *testing.T, body string) ParseResult {
	t.Helper()
	result, err := ParseEvents([]byte(body))
	if err != nil {
		t.Fatalf("ParseEvents() error = %v", err)
	}
	return result
}

func TestParseEventsKeepsFiringAndSkipsResolved(t *testing.T) {
	payload := `{
		"status": "firing",
		"alerts": [
			{
				"status": " Firing ",
				"fingerprint": "fp-firing",
				"startsAt": "2026-01-02T03:04:05Z",
				"labels": {"alertname": "High CPU usage"}
			},
			{
				"status": "resolved",
				"labels": {"alertname": "High CPU usage"}
			}
		]
	}`

	result := mustParseGrafanaEvents(t, payload)
	if len(result.Events) != 1 {
		t.Fatalf("len(Events) = %d, want 1", len(result.Events))
	}
	ev := result.Events[0]
	if ev.Source != "grafana" {
		t.Errorf("Source = %q, want %q", ev.Source, "grafana")
	}
	if ev.Kind != "alert.firing" {
		t.Errorf("Kind = %q, want %q", ev.Kind, "alert.firing")
	}
	if ev.ID != "fp-firing:2026-01-02T03:04:05Z" {
		t.Errorf("ID = %q, want %q", ev.ID, "fp-firing:2026-01-02T03:04:05Z")
	}
	if ev.Fields["status"] != "firing" {
		t.Errorf("Fields[status] = %#v, want %q", ev.Fields["status"], "firing")
	}
}

func TestParseEventsPopulatesAllTemplateFields(t *testing.T) {
	payload := `{
		"receiver": "trigger-action",
		"status": "firing",
		"alerts": [
			{
				"status": "firing",
				"labels": {"alertname": "High CPU usage", "severity": "critical"},
				"annotations": {"summary": "CPU is high", "runbook_url": "https://example.test/runbook"},
				"startsAt": "2026-01-02T05:04:05.123+02:00",
				"endsAt": "0001-01-01T00:00:00Z",
				"generatorURL": "https://grafana.example.test/graph",
				"fingerprint": "abc123def456",
				"silenceURL": "https://grafana.example.test/silence",
				"dashboardURL": "https://grafana.example.test/d/abc",
				"panelURL": "https://grafana.example.test/d/abc?viewPanel=1",
				"imageURL": "https://grafana.example.test/render",
				"values": {"B": 1.5, "C": 42, "D": null, "E": "ok", "F": true, "G": 1234567890123456789}
			}
		],
		"groupLabels": {"alertname": "High CPU usage"},
		"commonLabels": {"severity": "critical"},
		"commonAnnotations": {"summary": "CPU is high"},
		"externalURL": "https://alertmanager.example.test",
		"version": "1",
		"groupKey": "{}:{alertname=\"High CPU usage\"}",
		"truncatedAlerts": 2,
		"title": "[FIRING:1] High CPU usage",
		"state": "alerting",
		"message": "Alert message",
		"orgId": 7
	}`

	result := mustParseGrafanaEvents(t, payload)
	if len(result.Events) != 1 {
		t.Fatalf("len(Events) = %d, want 1", len(result.Events))
	}
	ev := result.Events[0]
	if ev.Source != "grafana" {
		t.Errorf("Source = %q, want %q", ev.Source, "grafana")
	}
	if ev.Kind != "alert.firing" {
		t.Errorf("Kind = %q, want %q", ev.Kind, "alert.firing")
	}
	if ev.ID != "abc123def456:2026-01-02T03:04:05.123Z" {
		t.Errorf("ID = %q, want %q", ev.ID, "abc123def456:2026-01-02T03:04:05.123Z")
	}

	wantFields := map[string]any{
		"labels": map[string]string{
			"alertname": "High CPU usage",
			"severity":  "critical",
		},
		"annotations": map[string]string{
			"summary":     "CPU is high",
			"runbook_url": "https://example.test/runbook",
		},
		"values": map[string]string{
			"B": "1.5",
			"C": "42",
			"D": "",
			"E": "ok",
			"F": "true",
			"G": "1234567890123456789",
		},
		"fingerprint":       "abc123def456",
		"startsAt":          "2026-01-02T03:04:05.123Z",
		"endsAt":            "0001-01-01T00:00:00Z",
		"status":            "firing",
		"generatorURL":      "https://grafana.example.test/graph",
		"dashboardURL":      "https://grafana.example.test/d/abc",
		"panelURL":          "https://grafana.example.test/d/abc?viewPanel=1",
		"silenceURL":        "https://grafana.example.test/silence",
		"imageURL":          "https://grafana.example.test/render",
		"receiver":          "trigger-action",
		"orgID":             7,
		"orgId":             7,
		"groupLabels":       map[string]string{"alertname": "High CPU usage"},
		"commonLabels":      map[string]string{"severity": "critical"},
		"commonAnnotations": map[string]string{"summary": "CPU is high"},
		"externalURL":       "https://alertmanager.example.test",
		"title":             "[FIRING:1] High CPU usage",
		"message":           "Alert message",
		"version":           "1",
		"groupKey":          "{}:{alertname=\"High CPU usage\"}",
		"truncatedAlerts":   2,
		"state":             "alerting",
	}

	for key, want := range wantFields {
		got, ok := ev.Fields[key]
		if !ok {
			t.Errorf("Fields[%q] missing", key)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Fields[%q] = %#v, want %#v", key, got, want)
		}
	}
}

func TestParseEventsRejectsInvalidFiringAlert(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{
			name: "missing fingerprint",
			body: `{"alerts":[{"status":"firing","startsAt":"2026-01-02T03:04:05Z"}]}`,
		},
		{
			name: "blank fingerprint",
			body: `{"alerts":[{"status":"firing","fingerprint":"   ","startsAt":"2026-01-02T03:04:05Z"}]}`,
		},
		{
			name: "missing startsAt",
			body: `{"alerts":[{"status":"firing","fingerprint":"fp"}]}`,
		},
		{
			name: "unparseable startsAt",
			body: `{"alerts":[{"status":"firing","fingerprint":"fp","startsAt":"not-a-time"}]}`,
		},
		{
			name: "malformed JSON",
			body: `{"alerts":[`,
		},
		{
			name: "trailing JSON data",
			body: `{"alerts":[]}{"alerts":[]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseEvents([]byte(tc.body)); err == nil {
				t.Fatal("ParseEvents() error = nil, want error")
			}
		})
	}
}

func TestParseEventsIgnoresUnknownFieldsAndEmptyAlerts(t *testing.T) {
	t.Run("unknown fields with empty alerts", func(t *testing.T) {
		body := `{
			"alerts": [],
			"futureTopLevel": {"nested": true},
			"anotherUnknown": "ignored"
		}`
		result := mustParseGrafanaEvents(t, body)
		if len(result.Events) != 0 {
			t.Fatalf("len(Events) = %d, want 0", len(result.Events))
		}
	})

	t.Run("absent alerts with trailing whitespace", func(t *testing.T) {
		body := "{\"receiver\":\"trigger-action\"} \n\t"
		result := mustParseGrafanaEvents(t, body)
		if len(result.Events) != 0 {
			t.Fatalf("len(Events) = %d, want 0", len(result.Events))
		}
	})

	t.Run("unknown alert fields with firing alert", func(t *testing.T) {
		body := `{
			"alerts": [{
				"status": "firing",
				"fingerprint": "fp",
				"startsAt": "2026-01-02T03:04:05Z",
				"unknownAlertField": "ignored"
			}],
			"futureTopLevel": 42
		}`
		result := mustParseGrafanaEvents(t, body)
		if len(result.Events) != 1 {
			t.Fatalf("len(Events) = %d, want 1", len(result.Events))
		}
	})
}

func TestParseEventsReportsTruncatedAlerts(t *testing.T) {
	body := `{
		"truncatedAlerts": 3,
		"alerts": [{
			"status": "firing",
			"fingerprint": "fp",
			"startsAt": "2026-01-02T03:04:05Z"
		}]
	}`
	result := mustParseGrafanaEvents(t, body)
	if result.TruncatedAlerts != 3 {
		t.Errorf("TruncatedAlerts = %d, want 3", result.TruncatedAlerts)
	}

	emptyBody := `{"truncatedAlerts": 3, "alerts": []}`
	emptyResult := mustParseGrafanaEvents(t, emptyBody)
	if emptyResult.TruncatedAlerts != 3 {
		t.Errorf("TruncatedAlerts with empty alerts = %d, want 3", emptyResult.TruncatedAlerts)
	}
}

func TestParseEventsUsesNonNilEmptyMaps(t *testing.T) {
	body := `{
		"alerts": [{
			"status": "firing",
			"fingerprint": "fp",
			"startsAt": "2026-01-02T03:04:05Z"
		}]
	}`
	result := mustParseGrafanaEvents(t, body)
	if len(result.Events) != 1 {
		t.Fatalf("len(Events) = %d, want 1", len(result.Events))
	}
	fields := result.Events[0].Fields

	mapKeys := []string{
		"labels",
		"annotations",
		"values",
		"groupLabels",
		"commonLabels",
		"commonAnnotations",
	}
	for _, key := range mapKeys {
		got, ok := fields[key]
		if !ok {
			t.Errorf("Fields[%q] missing", key)
			continue
		}
		values, ok := got.(map[string]string)
		if !ok {
			t.Errorf("Fields[%q] type = %T, want map[string]string", key, got)
			continue
		}
		if values == nil {
			t.Errorf("Fields[%q] = nil, want non-nil empty map", key)
		}
		if len(values) != 0 {
			t.Errorf("Fields[%q] len = %d, want 0", key, len(values))
		}
	}

	wantStringFields := map[string]string{
		"endsAt":       "",
		"status":       "firing",
		"generatorURL": "",
		"dashboardURL": "",
		"panelURL":     "",
		"silenceURL":   "",
		"imageURL":     "",
		"receiver":     "",
		"externalURL":  "",
		"title":        "",
		"message":      "",
		"version":      "",
		"groupKey":     "",
		"state":        "",
		"fingerprint":  "fp",
		"startsAt":     "2026-01-02T03:04:05Z",
	}
	for key, want := range wantStringFields {
		got, ok := fields[key]
		if !ok {
			t.Errorf("Fields[%q] missing", key)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Fields[%q] = %#v, want %#v", key, got, want)
		}
	}

	wantZeroFields := map[string]any{
		"orgID":           0,
		"orgId":           0,
		"truncatedAlerts": 0,
	}
	for key, want := range wantZeroFields {
		got, ok := fields[key]
		if !ok {
			t.Errorf("Fields[%q] missing", key)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Fields[%q] = %#v, want %#v", key, got, want)
		}
	}
}
