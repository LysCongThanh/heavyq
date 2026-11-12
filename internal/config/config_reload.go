package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
)

// defaultsIdentity is the identity of a config read from no file.
const defaultsIdentity = "defaults"

// missingIdentity marks a file that was there and is gone.
const missingIdentity = "missing"

// contentSum names the bytes of a config file (16 hex digits of SHA-256).
func contentSum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:8])
}

// Identity names what this config was read from: a hash of the file's bytes,
// or "defaults" when there was no file. Two processes that read the same file
// content have the same identity, so status can tell whether a waiting ticket
// schedules with the config status itself reads.
func (c *Config) Identity() string {
	if c.sum == "" {
		return defaultsIdentity
	}
	return c.sum
}

// Reloader rereads the file a config came from, for a process that lives long
// (a waiting ticket). It reads the file on every call (a config is a few KB)
// and parses it only when its bytes changed.
type Reloader struct {
	path     string
	required bool
	seen     string // identity of the content examined last, good or not
}

// NewReloader watches the file cfg was loaded from (the path given to Load,
// whether or not it existed then).
func NewReloader(cfg *Config) *Reloader {
	return &Reloader{path: cfg.asked, required: cfg.required, seen: cfg.Identity()}
}

// Next returns the new config when the file changed since the last call and
// loads, nil when it did not change. An error means the file changed but does
// not load (or is gone): the caller keeps the config it has. Each such content
// is reported once; nothing is returned again until the file changes again.
// A file that disappears is an error, never a silent fall back to the
// defaults: the defaults may allow more than the file did.
func (w *Reloader) Next() (*Config, error) {
	if w.path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(w.path)
	switch {
	case errors.Is(err, os.ErrNotExist) && !w.required && w.seen == defaultsIdentity:
		return nil, nil // there was no file and there is none
	case errors.Is(err, os.ErrNotExist):
		if w.seen == missingIdentity {
			return nil, nil
		}
		w.seen = missingIdentity
		return nil, fmt.Errorf("config %s is gone", w.path)
	case err != nil:
		return nil, fmt.Errorf("config %s: %w", w.path, err) // transient: retried on the next call
	}
	sum := contentSum(data)
	if sum == w.seen {
		return nil, nil
	}
	w.seen = sum
	cfg, err := parse(w.path, data)
	if err != nil {
		return nil, err
	}
	cfg.asked, cfg.required = w.path, w.required
	return cfg, nil
}
