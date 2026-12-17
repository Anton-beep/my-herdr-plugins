package prompt

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Anton-beep/my-herdr-plugins/plugins/trigger-action/internal/render"
)

// Store loads prompt templates from a configured directory and caches
// successfully compiled templates by relative path.
type Store struct {
	dir   string
	mu    sync.Mutex
	cache map[string]*render.Template
}

// NewStore returns a prompt store rooted at dir.
func NewStore(dir string) *Store {
	return &Store{
		dir:   dir,
		cache: make(map[string]*render.Template),
	}
}

// Load reads and compiles the named prompt file under the store directory.
func (s *Store) Load(name string) (*render.Template, error) {
	if name == "" {
		return nil, fmt.Errorf("load prompt: prompt name is empty")
	}
	if filepath.IsAbs(name) {
		return nil, fmt.Errorf("load prompt %q: absolute path is not allowed", name)
	}

	cleaned := filepath.Clean(name)
	if cleaned == "." {
		return nil, fmt.Errorf("load prompt %q: invalid prompt path", name)
	}

	fullPath := filepath.Join(s.dir, cleaned)
	rel, err := filepath.Rel(s.dir, fullPath)
	if err != nil {
		return nil, fmt.Errorf("load prompt %q: resolve path: %w", name, err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, fmt.Errorf("load prompt %q: path escapes prompt directory", name)
	}

	s.mu.Lock()
	cached := s.cache[cleaned]
	s.mu.Unlock()
	if cached != nil {
		return cached, nil
	}

	info, err := os.Stat(fullPath)
	if err != nil {
		return nil, fmt.Errorf("load prompt %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("load prompt %q (%s): not a regular file", name, fullPath)
	}

	content, err := os.ReadFile(fullPath)
	if err != nil {
		return nil, fmt.Errorf("load prompt %q: %w", name, err)
	}

	tmpl, err := render.Compile(name, string(content))
	if err != nil {
		return nil, fmt.Errorf("load prompt %q: %w", name, err)
	}

	s.mu.Lock()
	if existing := s.cache[cleaned]; existing != nil {
		tmpl = existing
	} else {
		s.cache[cleaned] = tmpl
	}
	s.mu.Unlock()

	return tmpl, nil
}
