package dedupe

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeStateFile(t *testing.T, path string, entries map[string]time.Time) {
	t.Helper()
	data, err := json.Marshal(entries)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}
}

func TestOpenMissingFileStartsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "dedupe.json")

	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}

	seen, err := store.Seen("grafana:fp:ts")
	if err != nil {
		t.Fatalf("Seen() error = %v", err)
	}
	if seen {
		t.Error("Seen() = true, want false for empty store")
	}
}

func TestRecordPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "dedupe.json")

	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if err := store.Record("grafana:fp:ts"); err != nil {
		t.Fatalf("Record() error = %v", err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("Open() after Record error = %v", err)
	}
	seen, err := reopened.Seen("grafana:fp:ts")
	if err != nil {
		t.Fatalf("Seen() error = %v", err)
	}
	if !seen {
		t.Error("Seen() = false, want true after Record and reopen")
	}
}

func TestSeenRefreshesTimestamp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "dedupe.json")
	old := time.Now().UTC().Add(-6 * 24 * time.Hour).Truncate(time.Second)
	writeStateFile(t, path, map[string]time.Time{"grafana:fp:ts": old})

	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	before := time.Now().UTC()
	seen, err := store.Seen("grafana:fp:ts")
	if err != nil {
		t.Fatalf("Seen() error = %v", err)
	}
	if !seen {
		t.Fatal("Seen() = false, want true for existing entry")
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("Open() after Seen error = %v", err)
	}
	ts, ok := reopened.entries["grafana:fp:ts"]
	if !ok {
		t.Fatal("reopened store missing entry grafana:fp:ts")
	}
	if !ts.After(old) {
		t.Errorf("refreshed timestamp = %v, want after %v", ts, old)
	}
	if ts.Before(before.Add(-time.Second)) {
		t.Errorf("refreshed timestamp = %v, want near now %v", ts, before)
	}
}

func TestOpenPrunesExpiredEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "dedupe.json")
	expired := time.Now().UTC().Add(-8 * 24 * time.Hour)
	writeStateFile(t, path, map[string]time.Time{"grafana:fp:ts": expired})

	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if _, ok := store.entries["grafana:fp:ts"]; ok {
		t.Error("expired entry still present in memory after Open")
	}
	seen, err := store.Seen("grafana:fp:ts")
	if err != nil {
		t.Fatalf("Seen() error = %v", err)
	}
	if seen {
		t.Error("Seen() = true, want false for expired entry")
	}
}

func TestCorruptStateFileIsFatal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "dedupe.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatalf("WriteFile(%q) error = %v", path, err)
	}

	_, err := Open(path)
	if err == nil {
		t.Fatal("Open() error = nil, want error for corrupt state file")
	}
	if !strings.Contains(err.Error(), path) {
		t.Errorf("Open() error = %q, want it to name path %q", err, path)
	}
}

func TestStateFileMode0600(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "dedupe.json")

	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	if err := store.Record("grafana:fp:ts"); err != nil {
		t.Fatalf("Record() error = %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat(%q) error = %v", path, err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("state file mode = %04o, want 0600", got)
	}
}
