package transcript

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTranscript(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
	return path
}

func TestReadExtractsLatestTaskAndAssistantText(t *testing.T) {
	content := strings.Join([]string{
		`{"type":"session","version":1}`,
		`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"old task"}]}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"old reply"}]}}`,
		`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"new task"},{"type":"image","data":"ignored"}]}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"thinking","text":"hidden"},{"type":"toolCall","name":"bash","arguments":{}}]}}`,
		`{"type":"message","message":{"role":"toolResult","content":[{"type":"text","text":"tool output"}]}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"thinking","text":"hidden"},{"type":"text","text":"first part"},{"type":"text","text":"second part"}]}}`,
	}, "\n")

	got, err := Read(writeTranscript(t, content))
	if err != nil {
		t.Fatalf("Read() error = %v, want nil", err)
	}
	want := Messages{Task: "new task", LastMessage: "first part\n\nsecond part"}
	if got != want {
		t.Errorf("Read() = %+v, want %+v", got, want)
	}
}

func TestReadStopsAtLatestUserTurnWithoutAssistantText(t *testing.T) {
	content := strings.Join([]string{
		`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"old task"}]}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"old reply"}]}}`,
		`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"new task"}]}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"toolCall","name":"bash","arguments":{}}]}}`,
	}, "\n")

	got, err := Read(writeTranscript(t, content))
	if err != nil {
		t.Fatalf("Read() error = %v, want nil", err)
	}
	want := Messages{Task: "new task"}
	if got != want {
		t.Errorf("Read() = %+v, want %+v", got, want)
	}
}

func TestReadSupportsStringContent(t *testing.T) {
	content := strings.Join([]string{
		`{"type":"message","message":{"role":"user","content":"string task"}}`,
		`{"type":"message","message":{"role":"assistant","content":"string reply"}}`,
	}, "\n")

	got, err := Read(writeTranscript(t, content))
	if err != nil {
		t.Fatalf("Read() error = %v, want nil", err)
	}
	want := Messages{Task: "string task", LastMessage: "string reply"}
	if got != want {
		t.Errorf("Read() = %+v, want %+v", got, want)
	}
}

func TestReadSkipsMalformedAndNonMessageLines(t *testing.T) {
	content := strings.Join([]string{
		`{"type":"session","version":1}`,
		`not json`,
		`{"type":"model_change","modelId":"x"}`,
		`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"task"}]}}`,
		`{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"reply"}]}}`,
		`{"type":"message",`,
	}, "\n")

	got, err := Read(writeTranscript(t, content))
	if err != nil {
		t.Fatalf("Read() error = %v, want nil", err)
	}
	want := Messages{Task: "task", LastMessage: "reply"}
	if got != want {
		t.Errorf("Read() = %+v, want %+v", got, want)
	}
}

func TestReadReturnsErrorForMissingFile(t *testing.T) {
	_, err := Read(filepath.Join(t.TempDir(), "missing.jsonl"))
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Read() error = %v, want os.ErrNotExist", err)
	}
}

func TestReadBoundedTail(t *testing.T) {
	t.Run("finds recent messages past padding", func(t *testing.T) {
		big := `{"type":"message","message":{"role":"toolResult","content":[{"type":"text","text":"` + strings.Repeat("x", maxReadBytes) + `"}]}}`
		content := strings.Join([]string{
			`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"old task"}]}}`,
			`{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"old reply"}]}}`,
			big,
			`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"recent task"}]}}`,
			`{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"recent reply"}]}}`,
		}, "\n")

		got, err := Read(writeTranscript(t, content))
		if err != nil {
			t.Fatalf("Read() error = %v, want nil", err)
		}
		want := Messages{Task: "recent task", LastMessage: "recent reply"}
		if got != want {
			t.Errorf("Read() = %+v, want %+v", got, want)
		}
	})

	t.Run("ignores messages before tail window", func(t *testing.T) {
		big := `{"type":"message","message":{"role":"toolResult","content":[{"type":"text","text":"` + strings.Repeat("x", maxReadBytes) + `"}]}}`
		content := strings.Join([]string{
			`{"type":"message","message":{"role":"user","content":[{"type":"text","text":"old task"}]}}`,
			`{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"old reply"}]}}`,
			big,
		}, "\n")

		got, err := Read(writeTranscript(t, content))
		if err != nil {
			t.Fatalf("Read() error = %v, want nil", err)
		}
		if got != (Messages{}) {
			t.Errorf("Read() = %+v, want empty Messages", got)
		}
	})
}

func TestReadKeepsMessageAtExactTailBoundary(t *testing.T) {
	userLine := `{"type":"message","message":{"role":"user","content":[{"type":"text","text":"recent task"}]}}`
	assistantLine := `{"type":"message","message":{"role":"assistant","content":[{"type":"text","text":"recent reply"}]}}`
	prefixLen := 20
	prefix := strings.Repeat("p", prefixLen-1) + "\n"
	tailLen := maxReadBytes
	fixed := userLine + "\n" + assistantLine + "\n"
	if len(fixed) >= tailLen {
		t.Fatalf("fixed tail length = %d, want < %d", len(fixed), tailLen)
	}
	content := prefix + fixed + strings.Repeat("x", tailLen-len(fixed))

	got, err := Read(writeTranscript(t, content))
	if err != nil {
		t.Fatalf("Read() error = %v, want nil", err)
	}
	want := Messages{Task: "recent task", LastMessage: "recent reply"}
	if got != want {
		t.Errorf("Read() = %+v, want %+v", got, want)
	}
}
