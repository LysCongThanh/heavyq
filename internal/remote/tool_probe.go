package remote

import (
	"fmt"
	"strings"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/toolneed"
)

// ProbeTools asks machine m which of tools resolve as commands, in one round trip. The question is put to the job
// script itself (remote_job.sh, `--tools` mode), so the PATH it is answered on is the one a job gets: the ssh
// PATH, the login shell's PATH on macOS, and m.EnvPath first. Nothing runs and no slot is taken. An error means
// the machine could not be asked (unreachable, timed out, odd output): the caller must not read it as "missing".
func ProbeTools(m config.MachineConfig, tools []string, timeout time.Duration) (map[string]bool, error) {
	if len(tools) == 0 {
		return map[string]bool{}, nil
	}
	for _, t := range tools {
		if !toolneed.ValidName(t) {
			return nil, fmt.Errorf("tool %q is not a plain command name", t)
		}
	}
	env := []string{"HEAVYQ_ENV_PATH=" + m.EnvPath}
	out, err := Transport(m.Transport).OutputEnv(timeout, env, jobScript, append([]string{"--tools"}, tools...)...)
	if err != nil {
		return nil, err
	}
	return parseToolProbe(out, tools)
}

// parseToolProbe reads the "heavyq-tool <name> yes|no" lines of the probe; other lines (a login banner) are
// ignored. Every asked tool must be answered.
func parseToolProbe(out string, tools []string) (map[string]bool, error) {
	got := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 3 || f[0] != "heavyq-tool" {
			continue
		}
		switch f[2] {
		case "yes":
			got[f[1]] = true
		case "no":
			got[f[1]] = false
		default:
			return nil, fmt.Errorf("the remote refused the tool name %q", f[1])
		}
	}
	for _, t := range tools {
		if _, ok := got[t]; !ok {
			return nil, fmt.Errorf("incomplete tool probe output %q", strings.TrimSpace(out))
		}
	}
	return got, nil
}
