package fleet

import "fmt"

// The overload rule (docs/fleet.md). A machine is OVERLOADED when any of:
//
//   - load1 / cores >= OverloadLoadRatio (a runnable queue 1.5 times longer
//     than the cores can serve);
//   - free RAM < OverloadFreeRAMFraction of total RAM (or, when the total is
//     unknown, below OverloadFreeRAMFloorMB);
//   - Linux memory pressure (some, avg10) >= OverloadMemoryPressure.
//
// A machine whose load and RAM could not be read is not overloaded: unknown is
// not a verdict.
const (
	OverloadLoadRatio       = 1.5
	OverloadFreeRAMFraction = 0.08
	OverloadFreeRAMFloorMB  = 1024
	OverloadMemoryPressure  = 25.0
)

// Reading is what the overload rule looks at.
type Reading struct {
	Known     bool
	Cores     int
	Load1     float64
	FreeMB    int
	TotalMB   int
	PSIMemory float64 // memory pressure avg10 in percent; negative when unavailable
}

// Overload applies the rule and says which parts of it tripped.
func Overload(r Reading) (bool, []string) {
	if !r.Known || r.Cores < 1 {
		return false, nil
	}
	var why []string
	if ratio := r.Load1 / float64(r.Cores); ratio >= OverloadLoadRatio {
		why = append(why, fmt.Sprintf("load %.1f on %d cores (%.2f per core, limit %.1f)", r.Load1, r.Cores, ratio, OverloadLoadRatio))
	}
	if r.TotalMB > 0 {
		if float64(r.FreeMB) < OverloadFreeRAMFraction*float64(r.TotalMB) {
			why = append(why, fmt.Sprintf("RAM %d of %d MB free (under %.0f%%)", r.FreeMB, r.TotalMB, OverloadFreeRAMFraction*100))
		}
	} else if r.FreeMB < OverloadFreeRAMFloorMB {
		why = append(why, fmt.Sprintf("RAM %d MB free (under %d MB)", r.FreeMB, OverloadFreeRAMFloorMB))
	}
	if r.PSIMemory >= OverloadMemoryPressure {
		why = append(why, fmt.Sprintf("memory pressure %.1f%% (limit %.0f%%)", r.PSIMemory, OverloadMemoryPressure))
	}
	return len(why) > 0, why
}

// SuggestCap is the cap on workers per heavy slot: the cores divided by the
// heavy slots that may run at once, at least 1. Without a known slot count it
// assumes one heavy job at a time.
func SuggestCap(cores, heavySlots int) Cap {
	if cores < 1 {
		return Cap{Workers: 1, Reason: "cores unknown: 1 worker per slot"}
	}
	if heavySlots < 1 {
		return Cap{Workers: cores, Reason: fmt.Sprintf("%d cores, no heavy slot known (give a [[foreign]] a slot_dir): one job may use all %d", cores, cores)}
	}
	w := max(1, cores/heavySlots)
	return Cap{Workers: w, Reason: fmt.Sprintf("%d cores / %d heavy slots = %d workers per slot", cores, heavySlots, w)}
}
