package fleet

import (
	"math"
	"sort"
	"time"
)

// Run is one finished run of a queue, in the neutral shape every adapter
// produces.
type Run struct {
	End     time.Time
	Machine string
	Lane    string
	Prio    int
	Light   bool
	WaitS   float64
	RunS    float64
	Exit    int
}

// Percentile is the nearest-rank percentile (p in 0..100) of sorted values; 0
// for none.
func Percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	rank := int(math.Ceil(p / 100 * float64(len(sorted))))
	return sorted[min(max(rank, 1), len(sorted))-1]
}

// Summarize folds runs into Stats. infra are the queue's own infrastructure
// exit codes; window is the period the runs were taken from (for PerHour).
func Summarize(runs []Run, infra []int, window time.Duration) Stats {
	var s Stats
	s.Runs = len(runs)
	if s.Runs == 0 {
		return s
	}
	waits, runsS := make([]float64, 0, len(runs)), make([]float64, 0, len(runs))
	var total float64
	for _, r := range runs {
		waits = append(waits, r.WaitS)
		runsS = append(runsS, r.RunS)
		total += r.RunS
		switch Classify(r.Exit, infra) {
		case ClassInfra:
			s.Infra++
		case ClassCode:
			s.Code++
		}
	}
	s.Red = s.Infra + s.Code
	sort.Float64s(waits)
	sort.Float64s(runsS)
	s.RunHours = total / 3600
	s.WaitP50S, s.WaitP90S, s.WaitP95S = Percentile(waits, 50), Percentile(waits, 90), Percentile(waits, 95)
	s.RunP50S = Percentile(runsS, 50)
	if h := window.Hours(); h > 0 {
		s.PerHour = float64(s.Runs) / h
	}
	n := float64(s.Runs)
	s.RedRate, s.InfraRate, s.CodeRate = float64(s.Red)/n, float64(s.Infra)/n, float64(s.Code)/n
	return s
}

// byMachine summarises runs per machine, the busiest machine first.
func byMachine(runs []Run, infra []int, window time.Duration) []MachineStats {
	groups := map[string][]Run{}
	for _, r := range runs {
		groups[r.Machine] = append(groups[r.Machine], r)
	}
	out := make([]MachineStats, 0, len(groups))
	for m, rs := range groups {
		out = append(out, MachineStats{Machine: m, Stats: Summarize(rs, infra, window)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Stats.Runs != out[j].Stats.Runs {
			return out[i].Stats.Runs > out[j].Stats.Runs
		}
		return out[i].Machine < out[j].Machine
	})
	return out
}
