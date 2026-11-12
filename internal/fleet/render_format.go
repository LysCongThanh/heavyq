package fleet

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// fmtDur renders seconds as "35s", "43m", "1h28m", "2d4h".
func fmtDur(sec float64) string {
	s := int(sec + 0.5)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm", s/60)
	case s < 48*3600:
		if m := s % 3600 / 60; m > 0 {
			return fmt.Sprintf("%dh%02dm", s/3600, m)
		}
		return fmt.Sprintf("%dh", s/3600)
	}
	return fmt.Sprintf("%dd%dh", s/86400, s%86400/3600)
}

// fmtWindow renders the window of a report: "24h", "90m", "2h30m".
func fmtWindow(seconds int) string {
	d := (time.Duration(seconds) * time.Second).String()
	if seconds%60 != 0 {
		return d
	}
	d = strings.TrimSuffix(d, "0s")
	if strings.HasSuffix(d, "h0m") {
		d = strings.TrimSuffix(d, "0m")
	}
	return d
}

func fmtGB(mb int) string { return fmt.Sprintf("%.1fG", float64(mb)/1024) }

func pct(f float64) string { return fmt.Sprintf("%.0f%%", f*100) }

// fit cuts a line to n bytes (on a rune boundary) with "..." when it is longer.
func fit(s string, n int) string {
	if len(s) <= n {
		return s
	}
	r := []rune(s)
	for len(string(r))+3 > n && len(r) > 0 {
		r = r[:len(r)-1]
	}
	return string(r) + "..."
}

// busyOwners renders the busy slots by owner: "heavyq 1, batch 2".
func busyOwners(by map[string]int) string {
	var parts []string
	for name, n := range by {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", name, n))
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func busyTotal(by map[string]int) int {
	n := 0
	for _, v := range by {
		n += v
	}
	return n
}

// procLabel renders a process of a top list: "vitest 187% 24thr 500M batch/lane".
func procLabel(p Proc) string {
	who := "outside"
	if p.Queue != "" {
		who = p.Queue + "/" + p.Lane
	}
	return fmt.Sprintf("%s %.0f%% %dthr %dM %s", p.Comm, p.CPUPct, p.Threads, p.RSSMB, who)
}

// statsHead renders the volume of a Stats, statsTail its waits and red runs.
func statsHead(s Stats) string {
	if s.Runs == 0 {
		return "no runs"
	}
	return fmt.Sprintf("runs %d (%.1f/h), %.1f run-hours", s.Runs, s.PerHour, s.RunHours)
}

func statsTail(s Stats) string {
	return fmt.Sprintf("wait p50 %s p90 %s p95 %s | run p50 %s | red %s (infra %s, code %s)",
		fmtDur(s.WaitP50S), fmtDur(s.WaitP90S), fmtDur(s.WaitP95S), fmtDur(s.RunP50S), pct(s.RedRate), pct(s.InfraRate), pct(s.CodeRate))
}

// longest renders the longest waits: "lane 88m, other 61m".
func longest(ls []Live, n int) string {
	var parts []string
	for i, l := range ls {
		if i == n {
			break
		}
		parts = append(parts, fmt.Sprintf("%s %s", l.Lane, fmtDur(l.AgeS)))
	}
	return strings.Join(parts, ", ")
}

// machineHeadline is the one line that says what a machine is doing.
func machineHeadline(m Machine) string {
	if !m.Reachable {
		return "unreachable: " + m.Error
	}
	flag := "ok"
	if m.Overload {
		flag = "OVERLOAD"
	}
	line := fmt.Sprintf("%s %dc load %.1f (%.2f/c) free %s", flag, m.Cores, m.Load1, m.LoadRatio, fmtGB(m.FreeMB))
	if m.Pressure != nil {
		line += fmt.Sprintf(" psi cpu %.0f mem %.0f io %.0f", m.Pressure.CPU, m.Pressure.Memory, m.Pressure.IO)
	}
	slots := m.Slots.Heavy + m.Slots.Light + m.Slots.ForeignHeavy + m.Slots.ForeignLight
	if slots > 0 {
		line += fmt.Sprintf(" slots %d/%d busy", busyTotal(m.Slots.BusyBy), slots)
		if o := busyOwners(m.Slots.BusyBy); o != "" {
			line += " (" + o + ")"
		}
	}
	if m.Cap != nil {
		line += fmt.Sprintf(" cap %d/slot", m.Cap.Workers)
	}
	return line
}
