package agentorigin

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPutGetDeleteRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "origins")
	now := time.Date(2026, 12, 18, 10, 30, 0, 0, time.UTC)
	store := &Store{Dir: dir, Now: func() time.Time { return now }}

	input := Origin{
		PaneID:      "  w1:p1  ",
		Agent:       "  alert-abc  ",
		Source:      "  grafana  ",
		Kind:        "  alert.firing  ",
		EventID:     "  fp1:2026-01-02T03:04:05Z  ",
		AlertName:   "  High CPU  ",
		Severity:    "  critical  ",
		Summary:     "  CPU usage is high  ",
		Fingerprint: "  fp1  ",
		StartsAt:    "  2026-01-02T03:04:05Z  ",
		RecordedAt:  time.Date(1999, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if err := store.Put(input); err != nil {
		t.Fatalf("Put() error = %v", err)
	}

	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat origin directory: %v", err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Errorf("origin directory mode = %o, want 700", got)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read origin directory: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("origin directory entries = %d, want 1", len(entries))
	}
	fileInfo, err := os.Stat(filepath.Join(dir, entries[0].Name()))
	if err != nil {
		t.Fatalf("stat origin file: %v", err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o600 {
		t.Errorf("origin file mode = %o, want 600", got)
	}

	got, found, err := store.Get("w1:p1")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if !found {
		t.Fatal("Get() found = false, want true")
	}
	want := Origin{
		PaneID:      "w1:p1",
		Agent:       "alert-abc",
		Source:      "grafana",
		Kind:        "alert.firing",
		EventID:     "fp1:2026-01-02T03:04:05Z",
		AlertName:   "High CPU",
		Severity:    "critical",
		Summary:     "CPU usage is high",
		Fingerprint: "fp1",
		StartsAt:    "2026-01-02T03:04:05Z",
		RecordedAt:  now,
	}
	if got != want {
		t.Errorf("Get() = %+v, want %+v", got, want)
	}

	if err := store.Delete("w1:p1"); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, found, err := store.Get("w1:p1"); err != nil || found {
		t.Errorf("Get() after Delete() = (found=%v, err=%v), want (false, nil)", found, err)
	}
	if err := store.Delete("w1:p1"); err != nil {
		t.Errorf("Delete() missing record error = %v, want nil", err)
	}
}

func TestStoreKeepsSeparatePaneRecordsAndOverwrites(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	store := &Store{Dir: dir, Now: func() time.Time { return now }}

	if err := store.Put(Origin{PaneID: "pane-1", Source: "grafana", Kind: "alert.firing", AlertName: "first"}); err != nil {
		t.Fatalf("Put(pane-1) error = %v", err)
	}
	if err := store.Put(Origin{PaneID: "pane-2", Source: "grafana", Kind: "alert.firing", AlertName: "second"}); err != nil {
		t.Fatalf("Put(pane-2) error = %v", err)
	}

	now = now.Add(time.Hour)
	if err := store.Put(Origin{PaneID: "pane-1", Source: "grafana", Kind: "alert.firing", AlertName: "updated"}); err != nil {
		t.Fatalf("Put(updated pane-1) error = %v", err)
	}

	first, found, err := store.Get("pane-1")
	if err != nil || !found {
		t.Fatalf("Get(pane-1) = (found=%v, err=%v), want found", found, err)
	}
	if first.AlertName != "updated" || !first.RecordedAt.Equal(now) {
		t.Errorf("Get(pane-1) = %+v, want updated AlertName at %v", first, now)
	}

	second, found, err := store.Get("pane-2")
	if err != nil || !found {
		t.Fatalf("Get(pane-2) = (found=%v, err=%v), want found", found, err)
	}
	if second.AlertName != "second" {
		t.Errorf("Get(pane-2).AlertName = %q, want %q", second.AlertName, "second")
	}
}

func TestGetTreatsExpiredRecordAsAbsentAndRemovesIt(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	store := &Store{Dir: dir, Now: func() time.Time { return now }}

	if err := store.Put(Origin{PaneID: "pane-1", Source: "grafana", Kind: "alert.firing"}); err != nil {
		t.Fatalf("Put() error = %v", err)
	}

	now = now.Add(DefaultTTL)
	if _, found, err := store.Get("pane-1"); err != nil || !found {
		t.Fatalf("Get() at TTL = (found=%v, err=%v), want (true, nil)", found, err)
	}

	now = now.Add(time.Nanosecond)
	if _, found, err := store.Get("pane-1"); err != nil || found {
		t.Fatalf("Get() past TTL = (found=%v, err=%v), want (false, nil)", found, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read origin directory: %v", err)
	}
	if len(entries) != 0 {
		t.Errorf("origin directory entries after expiry = %d, want 0", len(entries))
	}
}

func TestGetMissingRecordOrDirectoryIsAbsent(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		store := &Store{Dir: t.TempDir()}
		if _, found, err := store.Get("pane-1"); err != nil || found {
			t.Errorf("Get() = (found=%v, err=%v), want (false, nil)", found, err)
		}
	})

	t.Run("missing directory", func(t *testing.T) {
		store := &Store{Dir: filepath.Join(t.TempDir(), "missing")}
		if _, found, err := store.Get("pane-1"); err != nil || found {
			t.Errorf("Get() = (found=%v, err=%v), want (false, nil)", found, err)
		}
	})
}

func TestPutValidatesOriginFieldsAndStoreDirectory(t *testing.T) {
	cases := []struct {
		name       string
		store      *Store
		origin     Origin
		wantSubstr string
	}{
		{
			name:       "empty directory",
			store:      &Store{},
			origin:     Origin{PaneID: "pane-1", Source: "grafana", Kind: "alert.firing"},
			wantSubstr: "directory",
		},
		{
			name:       "missing pane id",
			store:      &Store{Dir: t.TempDir()},
			origin:     Origin{Source: "grafana", Kind: "alert.firing"},
			wantSubstr: "pane_id",
		},
		{
			name:       "missing source",
			store:      &Store{Dir: t.TempDir()},
			origin:     Origin{PaneID: "pane-1", Kind: "alert.firing"},
			wantSubstr: "source",
		},
		{
			name:       "missing kind",
			store:      &Store{Dir: t.TempDir()},
			origin:     Origin{PaneID: "pane-1", Source: "grafana"},
			wantSubstr: "kind",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.store.Put(tc.origin)
			if err == nil {
				t.Fatal("Put() error = nil, want error")
			}
			if !strings.Contains(err.Error(), tc.wantSubstr) {
				t.Errorf("Put() error = %q, want substring %q", err, tc.wantSubstr)
			}
		})
	}
}

func TestGetReturnsErrorsForEmptyDirectoryAndBadRecords(t *testing.T) {
	t.Run("empty directory", func(t *testing.T) {
		store := &Store{}
		if _, _, err := store.Get("pane-1"); err == nil || !strings.Contains(err.Error(), "directory") {
			t.Errorf("Get() error = %v, want directory error", err)
		}
		if err := store.Delete("pane-1"); err == nil || !strings.Contains(err.Error(), "directory") {
			t.Errorf("Delete() error = %v, want directory error", err)
		}
	})

	t.Run("corrupt JSON", func(t *testing.T) {
		dir := t.TempDir()
		store := &Store{Dir: dir}
		if err := os.WriteFile(recordPath(dir, "pane-1"), []byte("{"), 0o600); err != nil {
			t.Fatalf("write corrupt record: %v", err)
		}
		if _, found, err := store.Get("pane-1"); err == nil {
			t.Fatalf("Get() = (found=%v, err=nil), want error", found)
		} else if !strings.Contains(err.Error(), "parse agent origin") {
			t.Errorf("Get() error = %q, want parse error", err)
		}
	})

	t.Run("pane mismatch", func(t *testing.T) {
		dir := t.TempDir()
		store := &Store{Dir: dir}
		data, err := json.Marshal(Origin{PaneID: "pane-2", Source: "grafana", Kind: "alert.firing"})
		if err != nil {
			t.Fatalf("marshal origin: %v", err)
		}
		if err := os.WriteFile(recordPath(dir, "pane-1"), data, 0o600); err != nil {
			t.Fatalf("write mismatched record: %v", err)
		}
		if _, found, err := store.Get("pane-1"); err == nil {
			t.Fatalf("Get() = (found=%v, err=nil), want error", found)
		} else if !strings.Contains(err.Error(), "pane_id") {
			t.Errorf("Get() error = %q, want pane_id error", err)
		}
	})
}
