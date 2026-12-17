package render

import (
	"strings"
	"testing"
)

func TestRenderMatchedLabels(t *testing.T) {
	fields := map[string]any{
		"labels": map[string]string{"alertname": "High CPU"},
	}

	got, err := String("prompt", "Alert {{ .labels.alertname }}", fields)
	if err != nil {
		t.Fatalf("String() error = %v", err)
	}
	if want := "Alert High CPU"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestRenderMissingNestedMapKeyIsEmpty(t *testing.T) {
	fields := map[string]any{
		"labels":       map[string]string{"alertname": "High CPU"},
		"dashboardURL": "",
	}

	got, err := String("prompt", "zone={{ .labels.zone }} url={{ .dashboardURL }}", fields)
	if err != nil {
		t.Fatalf("String() error = %v", err)
	}
	if want := "zone= url="; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}

func TestRenderUnknownTopLevelFieldFails(t *testing.T) {
	fields := map[string]any{
		"labels": map[string]string{"alertname": "High CPU"},
	}

	_, err := String("prompt", "{{ .bogus }}", fields)
	if err == nil {
		t.Fatal("String() error = nil, want unknown field error")
	}
	if !strings.Contains(err.Error(), "bogus") {
		t.Errorf("String() error = %q, want it to name field bogus", err)
	}
}

func TestCompileRejectsSyntaxError(t *testing.T) {
	if _, err := Compile("prompt", "{{ .labels."); err == nil {
		t.Fatal("Compile() error = nil, want syntax error")
	}
}

func TestRenderIndexMissingAnnotationIsEmpty(t *testing.T) {
	fields := map[string]any{
		"annotations": map[string]string{"summary": "CPU is high"},
	}

	got, err := String("prompt", `{{ index .annotations "missing" }}`, fields)
	if err != nil {
		t.Fatalf("String() error = %v", err)
	}
	if got != "" {
		t.Errorf("String() = %q, want empty string", got)
	}
}
