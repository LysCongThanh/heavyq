package cli

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/remote"
	"github.com/LysCongThanh/heavyq/internal/repoconfig"
	"github.com/LysCongThanh/heavyq/internal/toolneed"
)

// commonTools are the commands `heavyq doctor` always asks every remote about: the usual cause of a run that
// goes red on a machine for an environment reason (#148).
var commonTools = []string{"go", "node", "npx", "pnpm", "python3", "cargo", "docker"}

// printRemoteTools is the remote section of `heavyq doctor`: per configured remote, which tools resolve on the
// PATH a job gets there (the common ones, and the needs_tools of this repository's heavyq.toml) and which do not.
// It asks the remotes, in parallel, so it is not a hot path; what it learns is stored for the scheduler. It
// prints nothing without remotes and never changes doctor's exit code: a remote that cannot be asked is told.
func printRemoteTools(w io.Writer, cfgPath string, explicit bool) {
	cfg, err := config.Load(cfgPath, explicit)
	if err != nil || len(cfg.Remotes) == 0 {
		return
	}
	tools := toolneed.Merge(commonTools, declaredTools()...)
	lines := make([]string, len(cfg.Remotes))
	var wg sync.WaitGroup
	for i, m := range cfg.Remotes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			lines[i] = remoteToolsLine(m, tools, cfg.Queue.ProbeTimeout.Duration*3)
		}()
	}
	wg.Wait()
	fmt.Fprintln(w, "remote tools (on the PATH a job gets there, remote.env_path first):")
	for _, l := range lines {
		fmt.Fprintln(w, "  "+l)
	}
}

// declaredTools are the needs_tools of the gates of the repository in the current directory (none outside one,
// or when its heavyq.toml does not load: doctor's config check is about the user config).
func declaredTools() []string {
	wd, err := os.Getwd()
	if err != nil {
		return nil
	}
	repo, err := repoconfig.Load(wd)
	if err != nil || repo == nil {
		return nil
	}
	return repo.NeededTools()
}

// remoteToolsLine asks m about tools and words the answer; the answers are stored for the scheduler.
func remoteToolsLine(m config.MachineConfig, tools []string, timeout time.Duration) string {
	found, err := remote.ProbeTools(m, tools, timeout)
	if err != nil {
		return fmt.Sprintf("remote %s: cannot ask: %v", m.Name, err)
	}
	var have, lack []string
	upd := map[string]remote.ToolAnswer{}
	now := time.Now()
	for _, t := range tools { // the order of the question, not of a map
		upd[t] = remote.ToolAnswer{Found: found[t], At: now}
		if found[t] {
			have = append(have, t)
		} else {
			lack = append(lack, t)
		}
	}
	_ = toolCache().Save(m, upd)
	return fmt.Sprintf("remote %s: found: %s; missing: %s (remote.env_path %s)", m.Name, listOrNone(have), listOrNone(lack), envPathText(m))
}

func listOrNone(l []string) string {
	if len(l) == 0 {
		return "none"
	}
	return strings.Join(l, ", ")
}
