// Package cache stores registry answers on disk so repeat scans are instant
// and work offline.
package cache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/celaldrg/realdeps/internal/registry"
)

// TTLs: a missing package is re-checked sooner, because a squatter can
// register a hallucinated name at any moment.
const (
	FoundTTL   = 24 * time.Hour
	MissingTTL = time.Hour
)

type entry struct {
	Info    registry.Info `json:"info"`
	Fetched time.Time     `json:"fetched"`
}

// Cache is a JSON file of registry answers keyed by "ecosystem:name".
type Cache struct {
	path    string
	mu      sync.Mutex
	entries map[string]entry
	dirty   bool
}

// DefaultPath is the per-user cache file location.
func DefaultPath() string {
	if p := os.Getenv("REALDEPS_CACHE"); p != "" {
		return p
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "realdeps", "registry.json")
}

// Open loads the cache at path; an empty path gives a memory-only cache.
func Open(path string) *Cache {
	c := &Cache{path: path, entries: map[string]entry{}}
	if path == "" {
		return c
	}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &c.entries)
	}
	return c
}

// Get returns a fresh cached answer. stale=true returns expired ones too
// (used by --offline).
func (c *Cache) Get(key string, now time.Time, stale bool) (registry.Info, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return registry.Info{}, false
	}
	ttl := FoundTTL
	if !e.Info.Exists {
		ttl = MissingTTL
	}
	if !stale && now.Sub(e.Fetched) > ttl {
		return registry.Info{}, false
	}
	return e.Info, true
}

// Put records an answer.
func (c *Cache) Put(key string, info registry.Info, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = entry{info, now}
	c.dirty = true
}

// Save writes the cache back if it changed.
func (c *Cache) Save() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.path == "" || !c.dirty {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(c.path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(c.entries)
	if err != nil {
		return err
	}
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, c.path)
}
