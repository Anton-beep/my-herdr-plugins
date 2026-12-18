package agentorigin

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Anton-beep/my-herdr-plugins/shared/atomicfile"
)

// Store persists one origin record per pane under Dir.
type Store struct {
	Dir string
	Now func() time.Time
	TTL time.Duration
}

// Put normalizes origin, records the current time, and atomically writes the
// pane's origin file with mode 0600.
func (s *Store) Put(origin Origin) error {
	dir, err := s.dir()
	if err != nil {
		return err
	}
	origin = normalizeOrigin(origin)
	if origin.PaneID == "" {
		return errors.New("agent origin: missing pane_id")
	}
	if origin.Source == "" {
		return errors.New("agent origin: missing source")
	}
	if origin.Kind == "" {
		return errors.New("agent origin: missing kind")
	}
	origin.RecordedAt = s.now().UTC()

	data, err := json.Marshal(origin)
	if err != nil {
		return fmt.Errorf("encode agent origin: %w", err)
	}
	if err := atomicfile.WriteFile(recordPath(dir, origin.PaneID), data, 0o600); err != nil {
		return fmt.Errorf("write agent origin: %w", err)
	}
	return nil
}

// Get returns the unexpired origin for paneID. A missing or expired record is
// reported as found=false with a nil error. Expired files are removed.
func (s *Store) Get(paneID string) (Origin, bool, error) {
	dir, err := s.dir()
	if err != nil {
		return Origin{}, false, err
	}
	paneID = strings.TrimSpace(paneID)
	if paneID == "" {
		return Origin{}, false, errors.New("agent origin: missing pane_id")
	}

	path := recordPath(dir, paneID)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Origin{}, false, nil
		}
		return Origin{}, false, fmt.Errorf("read agent origin: %w", err)
	}

	var origin Origin
	if err := json.Unmarshal(data, &origin); err != nil {
		return Origin{}, false, fmt.Errorf("parse agent origin: %w", err)
	}
	if origin.PaneID != paneID {
		return Origin{}, false, fmt.Errorf("agent origin pane_id mismatch: got %q, want %q", origin.PaneID, paneID)
	}
	if s.expired(origin.RecordedAt) {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return Origin{}, false, fmt.Errorf("remove expired agent origin: %w", err)
		}
		return Origin{}, false, nil
	}
	return origin, true, nil
}

// Delete removes paneID's origin record. A missing record is not an error.
func (s *Store) Delete(paneID string) error {
	dir, err := s.dir()
	if err != nil {
		return err
	}
	paneID = strings.TrimSpace(paneID)
	if paneID == "" {
		return errors.New("agent origin: missing pane_id")
	}
	if err := os.Remove(recordPath(dir, paneID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete agent origin: %w", err)
	}
	return nil
}

func (s *Store) dir() (string, error) {
	dir := strings.TrimSpace(s.Dir)
	if dir == "" {
		return "", errors.New("agent origin directory is required")
	}
	return dir, nil
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Store) ttl() time.Duration {
	if s.TTL > 0 {
		return s.TTL
	}
	return DefaultTTL
}

func (s *Store) expired(recordedAt time.Time) bool {
	if recordedAt.IsZero() {
		return true
	}
	return s.now().Sub(recordedAt) > s.ttl()
}

func normalizeOrigin(origin Origin) Origin {
	origin.PaneID = strings.TrimSpace(origin.PaneID)
	origin.Agent = strings.TrimSpace(origin.Agent)
	origin.Source = strings.TrimSpace(origin.Source)
	origin.Kind = strings.TrimSpace(origin.Kind)
	origin.EventID = strings.TrimSpace(origin.EventID)
	origin.AlertName = strings.TrimSpace(origin.AlertName)
	origin.Severity = strings.TrimSpace(origin.Severity)
	origin.Summary = strings.TrimSpace(origin.Summary)
	origin.Fingerprint = strings.TrimSpace(origin.Fingerprint)
	origin.StartsAt = strings.TrimSpace(origin.StartsAt)
	return origin
}

func recordPath(dir, paneID string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(paneID)))
	return filepath.Join(dir, hex.EncodeToString(sum[:])+".json")
}
