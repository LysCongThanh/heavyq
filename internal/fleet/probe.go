package fleet

import (
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LysCongThanh/heavyq/internal/metrics"
	"github.com/LysCongThanh/heavyq/internal/redact"
	"github.com/LysCongThanh/heavyq/internal/remote"
)

// maxCmdRunes is how much of a command line a report keeps.
const maxCmdRunes = 120

// ProbeSpec says what to measure on one machine.
type ProbeSpec struct {
	// WorkDir is the directory of heavyq's slot locks on the machine (".heavyq" by default).
	WorkDir string
	// HeavySlots are the names of heavyq's own slots to test (none: nothing to test).
	HeavySlots []string
	// ForeignSlotDirs are the slot directories of the foreign queues on the machine.
	ForeignSlotDirs []string
	// Top is how many processes to report by CPU and by memory (default 8).
	Top int
	// Pids are processes to report whatever their rank (when they exist).
	Pids []int
}

// ForeignSlot is one lock file of a foreign queue's slot directory.
type ForeignSlot struct {
	Dir   string // the slot directory it was found in ("" when the output named none)
	Name  string
	Busy  bool
	Light bool
}

// Probe is what one machine answered.
type Probe struct {
	Metrics      metrics.Metrics
	HeavyqBusy   map[string]bool
	PSI          Pressure // a field below 0 is unavailable
	ForeignSlots []ForeignSlot
	Procs        []Proc
}

// ProbeMachine measures a machine through its transport with one connection.
// An error means unreachable (the connection failed or timed out).
func ProbeMachine(tr remote.Transport, spec ProbeSpec, timeout time.Duration) (Probe, error) {
	work, foreign, top := spec.WorkDir, strings.Join(spec.ForeignSlotDirs, ":"), spec.Top
	if work == "" {
		work = ".heavyq"
	}
	if foreign == "" {
		foreign = "-"
	}
	if top < 1 {
		top = 8
	}
	watch := "-"
	if len(spec.Pids) > 0 {
		ps := make([]string, len(spec.Pids))
		for i, p := range spec.Pids {
			ps[i] = strconv.Itoa(p)
		}
		watch = strings.Join(ps, ",")
	}
	args := append([]string{work, foreign, strconv.Itoa(top), watch}, spec.HeavySlots...)
	out, err := tr.Output(timeout, fleetScript(), args...)
	if err != nil {
		return Probe{}, err
	}
	return ParseProbe(out)
}

// ParseProbe reads the output of the fleet probe script.
func ParseProbe(out string) (Probe, error) {
	base, err := remote.ParseProbe(out)
	if err != nil {
		return Probe{}, err
	}
	p := Probe{Metrics: base.Metrics, HeavyqBusy: base.Busy, PSI: Pressure{CPU: -1, Memory: -1, IO: -1}}
	dir := ""
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "fleet-dir\t"):
			dir = line[len("fleet-dir\t"):]
		case strings.HasPrefix(line, "fleet-mem "):
			if mb, err := strconv.Atoi(strings.TrimSpace(line[len("fleet-mem "):])); err == nil && mb > 0 {
				p.Metrics.TotalMB = mb
			}
		case strings.HasPrefix(line, "fleet-psi "):
			if f := strings.Fields(line); len(f) == 4 {
				p.PSI = Pressure{CPU: percent(f[1]), Memory: percent(f[2]), IO: percent(f[3])}
			}
		case strings.HasPrefix(line, "fleet-slot\t"):
			if f := strings.Split(line, "\t"); len(f) == 3 && f[1] != "" {
				p.ForeignSlots = append(p.ForeignSlots, ForeignSlot{Dir: dir, Name: f[1], Busy: f[2] == "1", Light: lightSlotName(f[1])})
			}
		case strings.HasPrefix(line, "fleet-proc\t"):
			if pr, ok := parseProcLine(line); ok {
				p.Procs = append(p.Procs, pr)
			}
		}
	}
	return p, nil
}

// percent reads a pressure figure; "-" and anything unreadable is -1.
func percent(s string) float64 {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return -1
	}
	return v
}

// lightSlotName: a foreign slot is light when it is named light or l<digit>.
func lightSlotName(name string) bool {
	n := strings.ToLower(name)
	return strings.Contains(n, "light") || (len(n) > 1 && n[0] == 'l' && n[1] >= '0' && n[1] <= '9')
}

func parseProcLine(line string) (Proc, bool) {
	f := strings.Split(line, "\t")
	if len(f) != 9 {
		return Proc{}, false
	}
	pid, err := strconv.Atoi(f[1])
	cpu, err2 := strconv.ParseFloat(f[3], 64)
	thr, _ := strconv.Atoi(f[4])
	rss, err3 := strconv.Atoi(f[5])
	if err != nil || err2 != nil || err3 != nil || pid < 1 {
		return Proc{}, false
	}
	pr := Proc{PID: pid, CPUPct: cpu, Threads: thr, RSSMB: rss / 1024, Comm: path.Base(strings.TrimSpace(f[6])), CWD: f[7],
		Cmd: cutRunes(redact.Command(strings.ToValidUTF8(strings.TrimSpace(f[8]), "?")), maxCmdRunes)}
	for _, a := range strings.Split(f[2], ",") {
		if n, err := strconv.Atoi(a); err == nil {
			pr.Ancestors = append(pr.Ancestors, n)
		}
	}
	return pr, true
}

func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return fmt.Sprintf("%s...", string(r[:n]))
}
