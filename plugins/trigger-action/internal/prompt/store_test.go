package prompt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePromptFile(t *testing.T, dir, name, content string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
}

func TestLoadRendersPromptTemplate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "prompts")
	writePromptFile(t, dir, "hello.md", "Hello {{ .labels.alertname }}")

	store := NewStore(dir)
	tmpl, err := store.Load("hello.md")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	got, err := tmpl.Render(map[string]any{
		"labels": map[string]string{"alertname": "High CPU"},
	})
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	if want := "Hello High CPU"; got != want {
		t.Errorf("Render() = %q, want %q", got, want)
	}
}

func TestLoadRejectsMissingFile(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "prompts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}

	store := NewStore(dir)
	_, err := store.Load("missing.md")
	if err == nil {
		t.Fatal("Load() error = nil, want error for missing file")
	}
	if !strings.Contains(err.Error(), "missing.md") {
		t.Errorf("Load() error = %q, want it to name prompt missing.md", err)
	}
}

func TestLoadRejectsPathTraversalAndAbsolute(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "prompts")
	writePromptFile(t, dir, "ok.md", "ok")
	writePromptFile(t, base, "secret.md", "top secret content")
	writePromptFile(t, dir, "sub/secret.md", "nested secret content")

	store := NewStore(dir)
	for _, name := range []string{"../secret.md", "/etc/passwd", ".", "sub/../../secret.md", ""} {
		t.Run(name, func(t *testing.T) {
			_, err := store.Load(name)
			if err == nil {
				t.Fatalf("Load(%q) error = nil, want rejection", name)
			}
			if strings.Contains(err.Error(), "top secret content") || strings.Contains(err.Error(), "nested secret content") {
				t.Errorf("Load(%q) error leaked file content: %q", name, err)
			}
		})
	}
}

func TestLoadAllowsNestedContainedPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "prompts")
	writePromptFile(t, dir, "team/alert.md", "Team {{ .labels.alertname }}")

	store := NewStore(dir)
	tmpl, err := store.Load("team/alert.md")
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	got, err := tmpl.Render(map[string]any{
		"labels": map[string]string{"alertname": "Disk Full"},
	})
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	if want := "Team Disk Full"; got != want {
		t.Errorf("Render() = %q, want %q", got, want)
	}
}

func TestLoadRejectsDirectoryAndSyntaxError(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "prompts")
	if err := os.MkdirAll(filepath.Join(dir, "subdir"), 0o700); err != nil {
		t.Fatalf("MkdirAll() error = %v", err)
	}
	writePromptFile(t, dir, "broken.md", "secret-token {{ .labels.")

	store := NewStore(dir)
	if _, err := store.Load("subdir"); err == nil {
		t.Fatal("Load(directory) error = nil, want error")
	}

	_, err := store.Load("broken.md")
	if err == nil {
		t.Fatal("Load(syntax error) error = nil, want error")
	}
	if !strings.Contains(err.Error(), "broken.md") {
		t.Errorf("Load() error = %q, want it to name prompt broken.md", err)
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Errorf("Load() error leaked template content: %q", err)
	}
}
