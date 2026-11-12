package fleet

import (
	"fmt"
	"strings"
)

// AgentBudget is the most bytes of the agent digest (docs/agent-mode.md keeps
// every digest under 4 KB; this one leaves room for the closing line).
const AgentBudget = 3800

// RenderAgent is the compact digest for a coding agent: what needs attention
// first (overloaded and unreachable machines), then one block per queue, then
// the calm machines in one line. No ANSI; lines are dropped from the end, and
// the last line says how many, so the digest never goes over AgentBudget.
func RenderAgent(r Report) string {
	var lines []string
	add := func(format string, a ...any) { lines = append(lines, fmt.Sprintf(format, a...)) }
	add("heavyq fleet %s window %s (full report: heavyq fleet --json | --md FILE)", r.GeneratedAt.UTC().Format("2006-01-02T15:04Z"), fmtWindow(r.Window.Seconds))

	var calm, down, more []string
	shown := 0
	for _, m := range r.Machines {
		switch {
		case !m.Reachable:
			down = append(down, m.Name+" ("+fit(m.Error, 60)+")")
		case m.Overload && shown < 6:
			shown++
			add("OVERLOAD %s: %s", m.Name, fit(strings.Join(m.OverloadReasons, "; "), 150))
			if m.Cap != nil {
				add("  suggest %d workers per slot (%s)", m.Cap.Workers, fit(m.Cap.Reason, 70))
			}
			for i, p := range m.Top {
				if i == 3 {
					break
				}
				add("  %s", fit(procLabel(p), 100))
			}
		case m.Overload:
			more = append(more, m.Name)
		default:
			calm = append(calm, fmt.Sprintf("%s %.2f/c", m.Name, m.LoadRatio))
		}
	}
	if len(more) > 0 {
		add("also OVERLOAD: %s", strings.Join(more, ", "))
	}
	if len(down) > 0 {
		add("UNREACHABLE: %s", strings.Join(down, "; "))
	}
	for _, q := range r.Queues {
		s := q.Stats
		add("queue %s: runs %d wait p50 %s p90 %s run p50 %s red %s (infra %s code %s) now %d running %d waiting",
			q.Name, s.Runs, fmtDur(s.WaitP50S), fmtDur(s.WaitP90S), fmtDur(s.RunP50S), pct(s.RedRate), pct(s.InfraRate), pct(s.CodeRate), len(q.Running), len(q.Waiting))
		if q.Error != "" {
			add("  unreadable: %s", fit(q.Error, 100))
		}
		if len(q.LongestWaits) > 0 {
			add("  longest waits: %s", fit(longest(q.LongestWaits, 3), 150))
		}
	}
	if len(calm) > 0 {
		add("ok: %s", strings.Join(calm, ", "))
	}
	return fitBudget(lines)
}

// fitBudget joins lines, dropping from the end what would not fit.
func fitBudget(lines []string) string {
	var b strings.Builder
	for i, l := range lines {
		if b.Len()+len(l)+1 > AgentBudget {
			fmt.Fprintf(&b, "(+%d lines cut for the 4 KB budget; use --json or --md FILE)\n", len(lines)-i)
			break
		}
		b.WriteString(l + "\n")
	}
	return b.String()
}
