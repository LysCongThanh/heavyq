package cli

import (
	"path/filepath"
	"sync"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/history"
	"github.com/LysCongThanh/heavyq/internal/remote"
)

// The tool answers of a probeCache (see remote.ProbeTools). They differ from the metrics probe in two ways: they
// are kept on disk (remote.ToolCache), so `why`, `status` and the next run reuse them, and only the scheduler of a
// run asks a remote (refreshTools). Everything that merely reads (`why`, `status`, the dashboard) calls
// missingTools, which opens one small file and never touches the network.

// toolCacheDir is where the answers live: beside the ledger, in the state directory ("" when there is none, and
// then the answers are only remembered by this process).
func toolCacheDir() string {
	p := history.DefaultPath()
	if p == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(p), "remote-tools")
}

func toolCache() remote.ToolCache { return remote.ToolCache{Dir: toolCacheDir()} }

// toolProbeTimeout bounds one tool probe. It is longer than a metrics probe because the job script may first ask
// the remote login shell for its PATH (up to 10 s on a Mac whose profile is slow).
func (c *probeCache) toolProbeTimeout() time.Duration { return 3 * c.timeout }

// remember merges answers into the process memory, keeping the newer answer of each tool. c.mu must be held.
func (c *probeCache) remember(name string, answers map[string]remote.ToolAnswer) {
	if c.tools[name] == nil {
		c.tools[name] = map[string]remote.ToolAnswer{}
	}
	for t, a := range answers {
		if have, ok := c.tools[name][t]; !ok || a.At.After(have.At) {
			c.tools[name][t] = a
		}
	}
}

// refreshTools asks each reachable remote of names about the tools it has no fresh answer for, in parallel, and
// records what it learns. A remote that could not be asked is left alone for probeFailTTL: not knowing is not a
// reason to skip a machine. Call it where probes are allowed: the scheduler of a run, `heavyq doctor`.
func (c *probeCache) refreshTools(cfg *config.Config, names, tools []string) {
	if len(tools) == 0 {
		return
	}
	var wg sync.WaitGroup
	for _, n := range names {
		m, ok := cfg.Machine(n)
		if !ok || m.IsLocal() {
			continue
		}
		if _, up := c.get(n); !up { // its metrics probe failed: it is unreachable, there is nobody to ask
			continue
		}
		disk := toolCache().Load(m)
		c.mu.Lock()
		c.remember(n, disk)
		stale := c.staleTools(n, tools, time.Now())
		recentFail := time.Since(c.toolFail[n]) < probeFailTTL
		c.mu.Unlock()
		if len(stale) == 0 || recentFail {
			continue
		}
		wg.Add(1)
		go func(m config.MachineConfig, stale []string) {
			defer wg.Done()
			found, err := remote.ProbeTools(m, stale, c.toolProbeTimeout())
			now := time.Now()
			upd := map[string]remote.ToolAnswer{}
			for t, ok := range found {
				upd[t] = remote.ToolAnswer{Found: ok, At: now}
			}
			c.mu.Lock()
			if err != nil {
				c.toolFail[m.Name] = now
			} else {
				c.remember(m.Name, upd)
			}
			c.mu.Unlock()
			if err == nil {
				_ = toolCache().Save(m, upd) // best effort: a state directory that cannot be written costs probes only
			}
		}(m, stale)
	}
	wg.Wait()
}

// staleTools are the tools of name without a fresh answer. c.mu must be held.
func (c *probeCache) staleTools(name string, tools []string, now time.Time) []string {
	var out []string
	for _, t := range tools {
		if a, ok := c.tools[name][t]; !ok || !a.Fresh(now) {
			out = append(out, t)
		}
	}
	return out
}

// missingTools are the tools the remote m is known to lack: asked about recently, and not found. An unknown
// answer is not a miss. It reads the answers of this process, and the file of m once if there are none yet; it
// never asks the remote.
func (c *probeCache) missingTools(m config.MachineConfig, tools []string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, loaded := c.tools[m.Name]; !loaded {
		c.remember(m.Name, toolCache().Load(m))
		if c.tools[m.Name] == nil {
			c.tools[m.Name] = map[string]remote.ToolAnswer{}
		}
	}
	now := time.Now()
	var out []string
	for _, t := range tools {
		if a, ok := c.tools[m.Name][t]; ok && a.Fresh(now) && !a.Found {
			out = append(out, t)
		}
	}
	return out
}
