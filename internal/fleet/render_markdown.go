package fleet

import (
	"fmt"
	"strings"
)

// RenderMarkdown is the report as a markdown file for other agents to read: a
// generated-at line and the data window first, then a table per section.
func RenderMarkdown(r Report) string {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format+"\n", a...) }
	w("# Fleet report")
	w("")
	w("Generated at %s. Window: %s (%s to %s).", r.GeneratedAt.UTC().Format("2006-01-02T15:04:05Z"), fmtWindow(r.Window.Seconds),
		r.Window.Since.UTC().Format("2006-01-02T15:04:05Z"), r.Window.Until.UTC().Format("2006-01-02T15:04:05Z"))
	w("Read-only observation by `heavyq fleet`; the rule for OVERLOAD and the caps are in docs/fleet.md.")
	w("")
	w("## Machines")
	w("")
	w("| machine | role | state | cores | load1 | load/core | free RAM | pressure | slots busy | cap/slot |")
	w("|---|---|---|---|---|---|---|---|---|---|")
	for _, m := range r.Machines {
		state := "ok"
		switch {
		case !m.Reachable:
			state = "unreachable: " + cell(m.Error)
		case m.Overload:
			state = "**OVERLOAD**"
		}
		if !m.Reachable {
			w("| %s | %s | %s | | | | | | | |", m.Name, m.Role, state)
			continue
		}
		psi := "-"
		if m.Pressure != nil {
			psi = fmt.Sprintf("cpu %.0f mem %.0f io %.0f", m.Pressure.CPU, m.Pressure.Memory, m.Pressure.IO)
		}
		busy := "-"
		if o := busyOwners(m.Slots.BusyBy); o != "" {
			busy = o
		}
		capN := 0
		if m.Cap != nil {
			capN = m.Cap.Workers
		}
		w("| %s | %s | %s | %d | %.1f | %.2f | %s | %s | %s | %d |", m.Name, m.Role, state, m.Cores, m.Load1, m.LoadRatio, fmtGB(m.FreeMB), psi, busy, capN)
	}
	for _, m := range r.Machines {
		if !m.Reachable {
			continue
		}
		w("")
		w("### %s", m.Name)
		for _, why := range m.OverloadReasons {
			w("- overload: %s", why)
		}
		if m.Cap != nil {
			w("- suggested cap: %d workers per heavy slot (%s)", m.Cap.Workers, m.Cap.Reason)
		}
		if len(m.Top) > 0 {
			w("- outside any queue (of the processes listed): %.0f%% CPU, %s RSS", m.OutsideCPUPct, fmtGB(m.OutsideRSSMB))
			w("")
			w("| process | pid | CPU | threads | RSS | owner | command |")
			w("|---|---|---|---|---|---|---|")
			for _, p := range m.Top {
				owner := "outside"
				if p.Queue != "" {
					owner = p.Queue + "/" + p.Lane
				}
				w("| %s | %d | %.0f%% | %d | %d MB | %s | `%s` |", cell(p.Comm), p.PID, p.CPUPct, p.Threads, p.RSSMB, cell(owner), cell(p.Cmd))
			}
		}
	}
	w("")
	w("## Queues")
	for _, q := range r.Queues {
		w("")
		w("### %s", q.Name)
		if q.Error != "" {
			w("")
			w("Unreadable: %s", cell(q.Error))
		}
		s := q.Stats
		w("")
		w("| runs | run-hours | per hour | wait p50 | wait p90 | wait p95 | run p50 | red | infra | code |")
		w("|---|---|---|---|---|---|---|---|---|---|")
		w("| %d | %.1f | %.1f | %s | %s | %s | %s | %s | %s | %s |", s.Runs, s.RunHours, s.PerHour, fmtDur(s.WaitP50S), fmtDur(s.WaitP90S),
			fmtDur(s.WaitP95S), fmtDur(s.RunP50S), pct(s.RedRate), pct(s.InfraRate), pct(s.CodeRate))
		if len(q.ByMachine) > 0 {
			w("")
			w("| machine | runs | wait p50 | wait p90 | run p50 | red | infra | code |")
			w("|---|---|---|---|---|---|---|---|")
			for _, ms := range q.ByMachine {
				s := ms.Stats
				w("| %s | %d | %s | %s | %s | %s | %s | %s |", machineLabel(ms.Machine), s.Runs, fmtDur(s.WaitP50S), fmtDur(s.WaitP90S), fmtDur(s.RunP50S),
					pct(s.RedRate), pct(s.InfraRate), pct(s.CodeRate))
			}
		}
		w("")
		w("Now: %d running, %d waiting%s.", len(q.Running), len(q.Waiting), staleNote(q))
		if len(q.LongestWaits) > 0 {
			w("")
			w("Longest waits now:")
			for _, l := range q.LongestWaits {
				w("- %s (p%d): %s", cell(l.Lane), l.Prio, fmtDur(l.AgeS))
			}
		}
	}
	return b.String()
}

// cell makes text safe inside a markdown table cell.
func cell(s string) string {
	return strings.NewReplacer("|", "/", "\n", " ", "`", "'").Replace(s)
}
