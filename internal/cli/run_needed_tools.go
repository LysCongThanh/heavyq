package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/proof"
	"github.com/LysCongThanh/heavyq/internal/toolneed"
)

// Placement by tools (#148, docs/remote.md "Placement by tools"). A run needs the commands it names: the one it
// starts (argv[0], through env and sh -c), those declared with --needs-tool, and a gate's needs_tools. A remote
// whose job PATH lacks one is passed over, so a run is not sent where it can only end in "command not found".
// Local runs are not probed: the command either runs on this machine or exits 127 as it always did.

// addNeedTools merges one --needs-tool value into o.NeedTools. The flag may repeat; names are checked as plain
// command names (they are sent to a remote script) and a name given twice counts once.
func (o *runOptions) addNeedTools(spec string) error {
	ts, err := toolneed.ParseList(spec)
	if err != nil {
		return fmt.Errorf("--needs-tool: %w", err)
	}
	all, err := toolneed.CheckList(append(slices.Clone(o.NeedTools), ts...))
	if err != nil {
		return fmt.Errorf("--needs-tool: %w", err)
	}
	o.NeedTools = all
	return nil
}

// impliedTools is what the command itself needs. A gate command arrives wrapped by proof.Argv (a shell that
// adds pipefail): its tool is that of the gate's own command string.
func impliedTools(argv []string) []string {
	if len(argv) == 5 && argv[3] == proof.GateMarker {
		return toolneed.FromScript(argv[4])
	}
	return toolneed.FromArgv(argv)
}

// neededTools are the tools to ask the remote candidates about; none when no remote can take the run.
func (r *run) neededTools() []string {
	if len(remoteCandidates(r.pl.candidates)) == 0 {
		return nil
	}
	return toolneed.Merge(r.opts.NeedTools, impliedTools(r.opts.Argv)...)
}

// checkTools asks the remote candidates about the run's tools (answers still fresh are reused) and gives up
// (exit 2, before any code is shipped) when no candidate can run it. Only the scheduler of a run probes: this is
// called before the ticket is queued and on every poll, where a cached answer costs one small file read.
func (r *run) checkTools() int {
	if len(r.me.Tools) == 0 {
		return 0
	}
	r.probes.refreshTools(r.cfg, remoteCandidates(r.me.Candidates), r.me.Tools)
	msg := r.toolRefusal()
	if msg == "" {
		return 0
	}
	r.toolGap = true
	r.giveUp("%s", msg)
	return ExitUsage
}

// toolRefusal says why the run can never be placed, or "" when some candidate may take it: local is a
// candidate, or a remote is not known to lack a tool.
func (r *run) toolRefusal() string {
	var lacks []string
	for _, n := range r.me.Candidates {
		m, ok := r.cfg.Machine(n)
		if !ok || m.IsLocal() {
			return ""
		}
		missing := r.probes.missingTools(m, r.me.Tools)
		if len(missing) == 0 {
			return ""
		}
		lacks = append(lacks, fmt.Sprintf("remote %s lacks %s (remote.env_path %s)", m.Name, strings.Join(missing, ", "), envPathText(m)))
	}
	if len(lacks) == 0 {
		return ""
	}
	return strings.Join(lacks, "; ") + ": put the directory that has them in remote.env_path, or run elsewhere (--remote local)"
}

// toolReason is the wait reason of a remote that lacks tools of the ticket, "" when it has them or is not known to
// lack any. It reads the cached answers only, so `why` and `status` stay off the network.
func (in evalInput) toolReason(machine string) string {
	m, ok := in.cfg.Machine(machine)
	if !ok || m.IsLocal() || in.probes == nil || len(in.ticket.Tools) == 0 {
		return ""
	}
	missing := in.probes.missingTools(m, in.ticket.Tools)
	if len(missing) == 0 {
		return ""
	}
	return toolGapPrefix + strings.Join(missing, ", ") + " on its PATH (see remote.env_path)"
}

// toolGapPrefix starts every reason toolReason returns.
const toolGapPrefix = "lacks "

// isToolReason reports whether a wait reason is a toolReason one. Waiting longer, or the anti-starvation bypass,
// does not give a machine its tools.
func isToolReason(reason string) bool { return strings.HasPrefix(reason, toolGapPrefix) }

// envPathText words a remote's env_path for a message.
func envPathText(m config.MachineConfig) string {
	if m.EnvPath == "" {
		return "is not set"
	}
	return fmt.Sprintf("is %q", m.EnvPath)
}

// notFoundOn is the hint for exit 127 on a remote: what PATH the command had there, and what to change.
func notFoundOn(m config.MachineConfig) string {
	return fmt.Sprintf("command not found on %s: its PATH is the ssh PATH plus remote.env_path (%s); set it, or declare the tools with --needs-tool so placement avoids this remote",
		m.Name, strings.TrimPrefix(envPathText(m), "is "))
}
