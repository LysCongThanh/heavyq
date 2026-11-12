package fleet

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/remote"
)

// MachineSpec is one machine to probe.
type MachineSpec struct {
	Name      string
	Transport remote.Transport
	// Local marks the machine heavyq runs on: its tickets' pids are real pids
	// here (process-tree attribution) and its heavyq slots are LocalBusy.
	Local bool
	// ObserveOnly marks a machine heavyq never runs anything on.
	ObserveOnly bool
	// WorkDir is the directory of heavyq's slot locks on a remote.
	WorkDir string
	// HeavySlots and LightSlots are the names of heavyq's own slots there.
	HeavySlots, LightSlots []string
	// LocalBusy are the names of the held slots of the local machine, which
	// the caller read from its lock files.
	LocalBusy map[string]bool
}

// Input is everything Collect needs.
type Input struct {
	Now    time.Time
	Window time.Duration
	// Machines are probed in parallel, each bounded by ProbeTimeout.
	Machines     []MachineSpec
	Foreign      []config.ForeignConfig
	Heavyq       HeavyqInput
	ProbeTimeout time.Duration
	// Top is how many processes a machine lists by CPU and by memory (default 8).
	Top int
	// Alive says whether a ticket owner's process is alive (default: kill -0).
	Alive func(pid int) bool
}

func (in Input) alive() func(int) bool {
	if in.Alive != nil {
		return in.Alive
	}
	return pidAlive
}

// Collect builds the report. It never fails: a machine or queue that cannot be
// read is shown as such, with the reason.
func Collect(in Input) Report {
	since := in.Now.Add(-in.Window)
	r := Report{Schema: Schema, GeneratedAt: in.Now,
		Window: Window{Since: since, Until: in.Now, Seconds: int(in.Window.Seconds())}}

	hq := heavyqQueue(in, since)
	r.Queues = append(r.Queues, hq)
	owners := map[int]Owner{}
	lanes := laneOwners(hq)
	for _, t := range in.Heavyq.Snapshot.Running {
		if t.Pid > 0 {
			owners[t.Pid] = Owner{Queue: hq.Name, Lane: t.Lane}
		}
	}
	for _, f := range in.Foreign {
		q, tickets := foreignQueue(in, f, since)
		r.Queues = append(r.Queues, q)
		lanes = append(lanes, laneOwners(q)...)
		for _, t := range tickets {
			if t.Running {
				owners[t.PID] = Owner{Queue: f.Name, Lane: t.Lane}
			}
		}
	}

	r.Machines = make([]Machine, len(in.Machines))
	var wg sync.WaitGroup
	for i := range in.Machines {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			r.Machines[i] = collectMachine(in, in.Machines[i], owners, lanes)
		}(i)
	}
	wg.Wait()
	return r
}

func laneOwners(q Queue) []Owner {
	var out []Owner
	for _, l := range append(append([]Live{}, q.Running...), q.Waiting...) {
		out = append(out, Owner{Queue: q.Name, Lane: l.Lane})
	}
	return out
}

func roleOf(s MachineSpec) string {
	switch {
	case s.Local:
		return "local"
	case s.ObserveOnly:
		return "observe_only"
	}
	return "remote"
}

// collectMachine probes one machine and applies the overload rule, the slot
// accounting, the attribution and the cap suggestion.
func collectMachine(in Input, s MachineSpec, owners map[int]Owner, lanes []Owner) Machine {
	m := Machine{Name: s.Name, Role: roleOf(s), Top: []Proc{}, Slots: Slots{BusyBy: map[string]int{}}}
	m.Slots.Heavy, m.Slots.Light = len(s.HeavySlots), len(s.LightSlots)
	dirOwner := map[string]string{}
	var dirs []string
	for _, f := range in.Foreign {
		if f.SlotDir != "" {
			d := strings.ReplaceAll(f.SlotDir, config.ForeignMachinePlaceholder, s.Name)
			dirOwner[d] = f.Name
			dirs = append(dirs, d)
		}
	}
	spec := ProbeSpec{WorkDir: s.WorkDir, ForeignSlotDirs: dirs, Top: in.Top}
	if !s.Local { // the local machine's own slots are LocalBusy, not <work_dir>/slots
		spec.HeavySlots = append(append([]string{}, s.HeavySlots...), s.LightSlots...)
	}
	p, err := ProbeMachine(s.Transport, spec, in.ProbeTimeout)
	if err != nil {
		m.Error = strings.TrimSpace(err.Error())
		return m
	}
	m.Reachable = true
	met := p.Metrics
	m.Cores, m.Load1, m.FreeMB, m.TotalMB = met.Cores, met.Load1, met.FreeMB, met.TotalMB
	if met.Known && met.Cores > 0 {
		m.LoadRatio = met.Load1 / float64(met.Cores)
	}
	if p.PSI.CPU >= 0 || p.PSI.Memory >= 0 || p.PSI.IO >= 0 {
		m.Pressure = &Pressure{CPU: max(p.PSI.CPU, 0), Memory: max(p.PSI.Memory, 0), IO: max(p.PSI.IO, 0)}
	}
	m.Overload, m.OverloadReasons = Overload(Reading{Known: met.Known, Cores: met.Cores, Load1: met.Load1,
		FreeMB: met.FreeMB, TotalMB: met.TotalMB, PSIMemory: p.PSI.Memory})
	countSlots(&m, s, p, dirOwner)
	c := SuggestCap(met.Cores, m.Slots.Heavy+m.Slots.ForeignHeavy)
	m.Cap = &c

	if s.Local {
		Attribute(p.Procs, owners, lanes)
	} else {
		Attribute(p.Procs, nil, lanes)
	}
	sort.SliceStable(p.Procs, func(i, j int) bool { return p.Procs[i].CPUPct > p.Procs[j].CPUPct })
	for _, pr := range p.Procs {
		if pr.Queue == "" {
			m.OutsideCPUPct += pr.CPUPct
			m.OutsideRSSMB += pr.RSSMB
		}
	}
	m.Top = append(m.Top, p.Procs...)
	return m
}

// countSlots fills the slot counts and who holds the busy ones.
func countSlots(m *Machine, s MachineSpec, p Probe, dirOwner map[string]string) {
	busy := p.HeavyqBusy
	if s.Local {
		busy = s.LocalBusy
	}
	for _, name := range append(append([]string{}, s.HeavySlots...), s.LightSlots...) {
		if busy[name] {
			m.Slots.BusyBy[config.ForeignQueueName]++
		}
	}
	for _, fs := range p.ForeignSlots {
		if fs.Light {
			m.Slots.ForeignLight++
		} else {
			m.Slots.ForeignHeavy++
		}
		if fs.Busy {
			owner := dirOwner[fs.Dir]
			if owner == "" {
				owner = "foreign"
			}
			m.Slots.BusyBy[owner]++
		}
	}
}
