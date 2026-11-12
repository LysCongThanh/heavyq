package remote

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
)

// How long an answer of ProbeTools is believed. A tool that is there rarely goes away; one that is missing is
// asked about again soon, because installing it (or fixing env_path, which changes the fingerprint at once) is
// what the person who sees "lacks" does next.
const (
	FoundTTL   = 10 * time.Minute
	MissingTTL = time.Minute
)

// ToolAnswer is what one probe said about one tool on one remote.
type ToolAnswer struct {
	Found bool      `json:"found"`
	At    time.Time `json:"at"`
}

// Fresh reports whether the answer may still be used at now. An answer from the future (a clock set back, a file
// edited by hand) is not fresh.
func (a ToolAnswer) Fresh(now time.Time) bool {
	age := now.Sub(a.At)
	ttl := MissingTTL
	if a.Found {
		ttl = FoundTTL
	}
	return age >= 0 && age < ttl
}

// ToolCache keeps the answers per remote, one small JSON file each in Dir, so that every heavyq process (the
// scheduler of each run, `why`, `status`) sees what the others learned without asking the remote again. Dir ""
// keeps nothing. Reads and writes are best effort: a lost or unreadable file only costs another probe.
type ToolCache struct{ Dir string }

// toolFile is the on-disk shape. Fingerprint ties the answers to what they were about.
type toolFile struct {
	Fingerprint string                `json:"fingerprint"`
	Tools       map[string]ToolAnswer `json:"tools"`
}

// fingerprint is what a remote's answers depend on besides its name: the way to reach it and the PATH it adds.
func fingerprint(m config.MachineConfig) string {
	sum := sha256.Sum256([]byte(m.EnvPath + "\x00" + strings.Join(m.Transport, "\x00")))
	return hex.EncodeToString(sum[:8])
}

func (c ToolCache) file(m config.MachineConfig) string {
	if c.Dir == "" || !config.SafeName.MatchString(m.Name) {
		return ""
	}
	return filepath.Join(c.Dir, m.Name+".json")
}

// Load returns the stored answers of m (all of them, fresh or not; the caller asks Fresh). A missing, damaged or
// foreign file (another env_path or transport) gives none.
func (c ToolCache) Load(m config.MachineConfig) map[string]ToolAnswer {
	path := c.file(m)
	if path == "" {
		return nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f toolFile
	if json.Unmarshal(b, &f) != nil || f.Fingerprint != fingerprint(m) {
		return nil
	}
	return f.Tools
}

// Save merges answers into the file of m, dropping answers that are no longer fresh, and replaces the file
// atomically (another heavyq may be writing: the last writer wins, and a lost answer is only asked again).
func (c ToolCache) Save(m config.MachineConfig, answers map[string]ToolAnswer) error {
	path := c.file(m)
	if path == "" {
		return nil
	}
	now := time.Now()
	f := toolFile{Fingerprint: fingerprint(m), Tools: map[string]ToolAnswer{}}
	for t, a := range c.Load(m) {
		if a.Fresh(now) {
			f.Tools[t] = a
		}
	}
	for t, a := range answers {
		f.Tools[t] = a
	}
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.Dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(c.Dir, ".tools-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		os.Remove(tmp.Name())
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}
