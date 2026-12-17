package atomicfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWriteFileCreatesParentAndSetsMode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing", "state")
	path := filepath.Join(dir, "state.json")

	if err := WriteFile(path, []byte("content"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("target mode = %04o, want 0600", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	if got := string(data); got != "content" {
		t.Errorf("target content = %q, want %q", got, "content")
	}

	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat parent: %v", err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Errorf("parent mode = %04o, want 0700", got)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read parent: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "state.json" {
		t.Errorf("parent entries = %v, want only state.json", entries)
	}
}

func TestWriteFileSetsExecutableMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "run-service.sh")

	if err := WriteFile(path, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o700 {
		t.Errorf("target mode = %04o, want 0700", got)
	}
}

func TestWriteFileReplacesExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatalf("write existing file: %v", err)
	}

	if err := WriteFile(path, []byte("new"), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	if got := string(data); got != "new" {
		t.Errorf("target content = %q, want %q", got, "new")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read parent: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "state.json" {
		t.Errorf("parent entries = %v, want only state.json", entries)
	}
}

func TestWriteFileCleansUpTempFileWhenRenameFails(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "state.json")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatalf("create target directory: %v", err)
	}

	if err := WriteFile(target, []byte("data"), 0o600); err == nil {
		t.Fatal("WriteFile() error = nil, want rename error")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read parent: %v", err)
	}
	for _, entry := range entries {
		if entry.Name() != "state.json" {
			t.Errorf("leftover temp entry %q after failed write", entry.Name())
		}
	}
}
