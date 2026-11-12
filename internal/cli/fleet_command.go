package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/LysCongThanh/heavyq/internal/agentmode"
	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/fleet"
	"github.com/LysCongThanh/heavyq/internal/history"
	"github.com/LysCongThanh/heavyq/internal/procinfo"
	"github.com/LysCongThanh/heavyq/internal/queue"
	"github.com/LysCongThanh/heavyq/internal/remote"
	"github.com/LysCongThanh/heavyq/internal/slots"
)

const (
	fleetDefaultWindow  = 24 * time.Hour
	fleetMinWindow      = time.Minute
	fleetDefaultTimeout = 15 * time.Second
	// fleetMaxLedgerRecords bounds the heavyq ledger read of one report, whatever the window.
	fleetMaxLedgerRecords = 200000
)

// fleetCommand is `heavyq fleet`: a read-only report on every machine and
// queue. It is never on the hook path; heavyq's own ledger is read with a
// bounded tail and the foreign histories by time window.
func fleetCommand(cfg *config.Config, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("fleet", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print the report as JSON")
	asAgent := fs.Bool("agent", false, "print a compact digest")
	mdPath := fs.String("md", "", "write a markdown report to FILE atomically")
	since := fs.Duration("since", fleetDefaultWindow, "window of the queue statistics")
	timeout := fs.Duration("timeout", fleetDefaultTimeout, "per-machine probe timeout")
	usage := "usage: heavyq [--config FILE] fleet [--since 24h] [--timeout 15s] [--json | --agent] [--md FILE]"
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 || *since < fleetMinWindow || *timeout <= 0 || (*asJSON && *asAgent) {
		fmt.Fprintln(stderr, usage)
		return ExitUsage
	}
	explicit := *asJSON || *asAgent
	if mode, _ := agentmode.Resolve(os.LookupEnv); !explicit && *mdPath == "" {
		*asAgent, *asJSON = mode == agentmode.Agent, mode == agentmode.JSON
	}

	in, warn := fleetInput(cfg, *since, *timeout)
	for _, w := range warn {
		fmt.Fprintln(stderr, "heavyq: warning:", w)
	}
	report := fleet.Collect(in)

	if *mdPath != "" {
		if err := fleet.WriteFileAtomic(*mdPath, []byte(fleet.RenderMarkdown(report))); err != nil {
			fmt.Fprintln(stderr, "heavyq:", err)
			return ExitUsage
		}
		if !explicit {
			fmt.Fprintln(stdout, "heavyq: fleet report written to", *mdPath)
			return 0
		}
	}
	switch {
	case *asJSON:
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintln(stderr, "heavyq:", err)
			return ExitUsage
		}
	case *asAgent:
		fmt.Fprint(stdout, fleet.RenderAgent(report))
	default:
		fleet.RenderText(stdout, report)
	}
	return 0
}

// fleetInput gathers what Collect needs: the machines of the config, heavyq's
// own ledger window and live queue, and the foreign queues. warn lists what
// could not be read (the report is still made).
func fleetInput(cfg *config.Config, window, timeout time.Duration) (fleet.Input, []string) {
	var warn []string
	now := time.Now()
	in := fleet.Input{Now: now, Window: window, ProbeTimeout: timeout, Foreign: cfg.Foreign}

	in.Machines = append(in.Machines, localFleetSpec(cfg))
	for _, m := range cfg.Remotes {
		in.Machines = append(in.Machines, fleet.MachineSpec{Name: m.Name, Transport: m.Transport, WorkDir: m.WorkDir,
			HeavySlots: remote.SlotNames(m, false), LightSlots: remote.SlotNames(m, true)})
	}
	for _, m := range cfg.Observed {
		in.Machines = append(in.Machines, fleet.MachineSpec{Name: m.Name, Transport: m.Transport, WorkDir: m.WorkDir, ObserveOnly: true})
	}

	recs, err := history.ReadTail(history.DefaultPath(), history.TailLimit{Since: now.Add(-window), Max: fleetMaxLedgerRecords})
	if err != nil {
		warn = append(warn, "heavyq history unreadable: "+err.Error())
	}
	in.Heavyq.Runs = recs
	if q, err := queue.Open(QueueDir()); err != nil {
		warn = append(warn, "heavyq queue unreadable: "+err.Error())
	} else if snap, err := q.List(); err == nil {
		in.Heavyq.Snapshot = liveOnly(snap) // read-only: dead tickets are left for the next run to prune
	}
	return in, warn
}

// localFleetSpec describes this machine: its probe goes through `sh -c`, and
// the held state of its slots is read from heavyq's own lock files.
func localFleetSpec(cfg *config.Config) fleet.MachineSpec {
	s := fleet.MachineSpec{Name: config.LocalName, Local: true, Transport: remote.Transport{"sh", "-c"}, LocalBusy: map[string]bool{}}
	for _, light := range []bool{false, true} {
		for _, p := range localSlotPaths(cfg, light) {
			name := slotName(p)
			if light {
				s.LightSlots = append(s.LightSlots, name)
			} else {
				s.HeavySlots = append(s.HeavySlots, name)
			}
			s.LocalBusy[name] = slots.Busy(p)
		}
	}
	return s
}

// liveOnly drops the tickets whose process is gone.
func liveOnly(s queue.Snapshot) queue.Snapshot {
	keep := func(ts []*queue.Ticket) []*queue.Ticket {
		var out []*queue.Ticket
		for _, t := range ts {
			if procinfo.Default.Alive(t.Pid, t.Start) {
				out = append(out, t)
			}
		}
		return out
	}
	return queue.Snapshot{Waiting: keep(s.Waiting), Running: keep(s.Running)}
}
