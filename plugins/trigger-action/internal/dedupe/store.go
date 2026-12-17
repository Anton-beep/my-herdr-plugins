package dedupe

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// TTL is how long a recorded key remains active since its last occurrence.
const TTL = 7 * 24 * time.Hour

// Store persists seen alert keys with their last-seen timestamps in a JSON
// state file.
type Store struct {
	path    string
	mu      sync.Mutex
	entries map[string]time.Time
}

// Open loads the dedupe state file at path. A missing file starts an empty
// store; an unreadable or corrupt file is an error. Expired entries are pruned.
func Open(path string) (*Store, error) {
	if path == "" {
		return nil, fmt.Errorf("open dedupe store: path is empty")
	}

	entries := make(map[string]time.Time)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Store{path: path, entries: entries}, nil
		}
		return nil, fmt.Errorf("open dedupe store %s: read state: %w", path, err)
	}

	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("open dedupe store %s: parse state: %w", path, err)
	}
	if entries == nil {
		entries = make(map[string]time.Time)
	}

	now := time.Now().UTC()
	for key, lastSeen := range entries {
		if now.Sub(lastSeen) > TTL {
			delete(entries, key)
		}
	}

	return &Store{path: path, entries: entries}, nil
}

// Seen reports whether key is present and unexpired. An expired entry is
// removed and reported as absent without refreshing its timestamp. When present
// and unexpired, it refreshes the key's timestamp and persists the state; the
// in-memory timestamp is updated even if persistence fails.
func (s *Store) Seen(key string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now().UTC()
	lastSeen, ok := s.entries[key]
	if !ok {
		return false, nil
	}
	if now.Sub(lastSeen) > TTL {
		delete(s.entries, key)
		return false, nil
	}

	s.entries[key] = now
	if err := s.persistLocked(); err != nil {
		return true, fmt.Errorf("seen dedupe key %q: %w", key, err)
	}
	return true, nil
}

// Record marks key as seen now and persists the state.
func (s *Store) Record(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.entries[key] = time.Now().UTC()
	if err := s.persistLocked(); err != nil {
		return fmt.Errorf("record dedupe key %q: %w", key, err)
	}
	return nil
}

func (s *Store) persistLocked() error {
	now := time.Now().UTC()
	for key, lastSeen := range s.entries {
		if now.Sub(lastSeen) > TTL {
			delete(s.entries, key)
		}
	}

	data, err := json.Marshal(s.entries)
	if err != nil {
		return fmt.Errorf("encode state: %w", err)
	}

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create state directory %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".dedupe-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp state file in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	removeTemp := true
	defer func() {
		if removeTemp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("set mode on temp state file %s: %w", tmpPath, err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp state file %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp state file %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return fmt.Errorf("replace state file %s: %w", s.path, err)
	}

	removeTemp = false
	return nil
}
