package configfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestReadReturnsFileContents(t *testing.T) {
	path := writeConfig(t, `{"name":"value"}`)

	data, err := Read(path)
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}
	if got, want := string(data), `{"name":"value"}`; got != want {
		t.Errorf("Read() = %q, want %q", got, want)
	}
}

func TestReadWrapsPathOnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.json")

	_, err := Read(path)
	if err == nil {
		t.Fatal("Read() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "read config "+path) {
		t.Errorf("Read() error = %q, want it to include %q", err, "read config "+path)
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Read() error = %v, want wrapped os.ErrNotExist", err)
	}
}

func TestDecodeValidJSON(t *testing.T) {
	path := writeConfig(t, `{"name":"value"}`)
	var cfg struct {
		Name string `json:"name"`
	}

	if err := Decode(path, []byte(`{"name":"value"}`), &cfg); err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if cfg.Name != "value" {
		t.Errorf("cfg.Name = %q, want %q", cfg.Name, "value")
	}
}

func TestDecodeAllowsUnknownFields(t *testing.T) {
	path := writeConfig(t, `{"name":"value","extra":true}`)
	var cfg struct {
		Name string `json:"name"`
	}

	if err := Decode(path, []byte(`{"name":"value","extra":true}`), &cfg); err != nil {
		t.Fatalf("Decode() error = %v", err)
	}
	if cfg.Name != "value" {
		t.Errorf("cfg.Name = %q, want %q", cfg.Name, "value")
	}
}

func TestDecodeRejectsMalformedJSONWithPath(t *testing.T) {
	path := writeConfig(t, `{`)
	var cfg struct{}

	err := Decode(path, []byte(`{`), &cfg)
	if err == nil {
		t.Fatal("Decode() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "parse config "+path) {
		t.Errorf("Decode() error = %q, want it to include %q", err, "parse config "+path)
	}
}

func TestDecodeStrictValidJSON(t *testing.T) {
	path := writeConfig(t, `{"name":"value"}`)
	var cfg struct {
		Name string `json:"name"`
	}

	if err := DecodeStrict(path, []byte(`{"name":"value"}`), &cfg); err != nil {
		t.Fatalf("DecodeStrict() error = %v", err)
	}
	if cfg.Name != "value" {
		t.Errorf("cfg.Name = %q, want %q", cfg.Name, "value")
	}
}

func TestDecodeStrictRejectsUnknownField(t *testing.T) {
	path := writeConfig(t, `{"name":"value","unknown_field":true}`)
	var cfg struct {
		Name string `json:"name"`
	}

	err := DecodeStrict(path, []byte(`{"name":"value","unknown_field":true}`), &cfg)
	if err == nil {
		t.Fatal("DecodeStrict() error = nil, want error")
	}
	for _, want := range []string{"parse config " + path, "unknown_field"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("DecodeStrict() error = %q, want it to include %q", err, want)
		}
	}
}

func TestDecodeStrictRejectsTrailingJSONValue(t *testing.T) {
	path := writeConfig(t, `{"name":"value"}{"name":"other"}`)
	var cfg struct {
		Name string `json:"name"`
	}

	err := DecodeStrict(path, []byte(`{"name":"value"}{"name":"other"}`), &cfg)
	if err == nil {
		t.Fatal("DecodeStrict() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "parse config "+path+": unexpected trailing JSON value") {
		t.Errorf("DecodeStrict() error = %q, want unexpected trailing JSON value with path", err)
	}
}

func TestDecodeStrictRejectsTrailingInvalidData(t *testing.T) {
	path := writeConfig(t, `{"name":"value"} garbage`)
	var cfg struct {
		Name string `json:"name"`
	}

	err := DecodeStrict(path, []byte(`{"name":"value"} garbage`), &cfg)
	if err == nil {
		t.Fatal("DecodeStrict() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "parse config "+path+": trailing data:") {
		t.Errorf("DecodeStrict() error = %q, want trailing data error with path", err)
	}
}

func TestDecodeStrictAllowsTrailingWhitespace(t *testing.T) {
	path := writeConfig(t, `{"name":"value"} `+"\n\t")
	var cfg struct {
		Name string `json:"name"`
	}

	if err := DecodeStrict(path, []byte(`{"name":"value"} `+"\n\t"), &cfg); err != nil {
		t.Fatalf("DecodeStrict() error = %v", err)
	}
	if cfg.Name != "value" {
		t.Errorf("cfg.Name = %q, want %q", cfg.Name, "value")
	}
}

func TestDecodeStrictRejectsMalformedJSON(t *testing.T) {
	path := writeConfig(t, `{`)
	var cfg struct{}

	err := DecodeStrict(path, []byte(`{`), &cfg)
	if err == nil {
		t.Fatal("DecodeStrict() error = nil, want error")
	}
	if !strings.Contains(err.Error(), "parse config "+path) {
		t.Errorf("DecodeStrict() error = %q, want it to include %q", err, "parse config "+path)
	}
}
