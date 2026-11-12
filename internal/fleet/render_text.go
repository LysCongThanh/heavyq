package fleet

import (
	"fmt"
	"io"
	"strings"
)

// textWidth is the widest line RenderText writes.
const textWidth = 118

// RenderText writes the report for a terminal: one line per machine, its
// reasons and top consumers beneath, then one block per queue.
func RenderText(w io.Writer, r Report) {
	p := func(format string, a ...any) { fmt.Fprintln(w, fit(fmt.Sprintf(format, a...), textWidth)) }
	p("heavyq fleet  %s  window %s", r.GeneratedAt.UTC().Format("2006-01-02 15:04 UTC"), fmtWindow(r.Window.Seconds))
	p("")
	p("MACHINES")
	for _, m := range r.Machines {
		p("%-12s %s", m.Name, machineHeadline(m))
		for _, why := range m.OverloadReasons {
			p("  because: %s", why)
		}
		if m.Cap != nil && m.Overload {
			p("  suggest: %s (test runners: --maxWorkers, -j, GOMAXPROCS)", m.Cap.Reason)
		}
		for i, pr := range m.Top {
			if i == 4 {
				break
			}
			p("  %s", procLabel(pr))
		}
		if m.OutsideCPUPct > 0 || m.OutsideRSSMB > 0 {
			p("  outside any queue: %.0f%% CPU, %s RSS (of the processes listed)", m.OutsideCPUPct, fmtGB(m.OutsideRSSMB))
		}
	}
	p("")
	p("QUEUES")
	for _, q := range r.Queues {
		p("%-12s %s", q.Name, statsHead(q.Stats))
		if q.Stats.Runs > 0 {
			p("  %s", statsTail(q.Stats))
		}
		if q.Error != "" {
			p("  unreadable: %s", q.Error)
		}
		p("  now: %d running, %d waiting%s", len(q.Running), len(q.Waiting), staleNote(q))
		if len(q.LongestWaits) > 0 {
			p("  longest waits: %s", longest(q.LongestWaits, 3))
		}
		var per []string
		for i, ms := range q.ByMachine {
			if i == 3 {
				break
			}
			per = append(per, fmt.Sprintf("%s %d runs p90 %s red %s", machineLabel(ms.Machine), ms.Stats.Runs, fmtDur(ms.Stats.WaitP90S), pct(ms.Stats.RedRate)))
		}
		if len(per) > 0 {
			p("  by machine: %s", strings.Join(per, "; "))
		}
	}
}

func machineLabel(name string) string {
	if name == "" {
		return "?"
	}
	return name
}

func staleNote(q Queue) string {
	if q.Stale == 0 {
		return ""
	}
	return fmt.Sprintf(" (%d stale ticket files ignored)", q.Stale)
}
