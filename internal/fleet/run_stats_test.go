package fleet

import (
	"math"
	"testing"
	"time"
)

func TestPercentileNearestRank(t *testing.T) {
	v := []float64{10, 20, 30, 40, 50, 60, 70, 80, 90, 100}
	for p, want := range map[float64]float64{50: 50, 90: 90, 95: 100, 100: 100, 1: 10} {
		if got := Percentile(v, p); got != want {
			t.Errorf("p%v = %v, want %v", p, got, want)
		}
	}
	if Percentile(nil, 50) != 0 {
		t.Error("empty input must give 0")
	}
}

func TestSummarizeSplitsRedRunsByCause(t *testing.T) {
	end := time.Unix(1_800_000_000, 0)
	runs := []Run{
		{End: end, RunS: 900, WaitS: 60, Exit: 0},
		{End: end, RunS: 900, WaitS: 120, Exit: 0},
		{End: end, RunS: 900, WaitS: 180, Exit: 1},   // code
		{End: end, RunS: 900, WaitS: 240, Exit: 255}, // infra: ssh drop
		{End: end, RunS: 900, WaitS: 300, Exit: 137}, // infra: killed
		{End: end, RunS: 900, WaitS: 360, Exit: 9},   // infra by adapter
		{End: end, RunS: 1800, WaitS: 420, Exit: 0},
		{End: end, RunS: 0, WaitS: 480, Exit: 0},
	}
	s := Summarize(runs, []int{9}, 4*time.Hour)
	if s.Runs != 8 || s.Red != 4 || s.Infra != 3 || s.Code != 1 {
		t.Fatalf("counts = %+v", s)
	}
	if math.Abs(s.RedRate-0.5) > 1e-9 || math.Abs(s.InfraRate-0.375) > 1e-9 {
		t.Fatalf("rates = red %v infra %v", s.RedRate, s.InfraRate)
	}
	if want := (900.0*5 + 1800) / 3600; math.Abs(s.RunHours-want) > 1e-9 {
		t.Fatalf("run hours = %v, want %v", s.RunHours, want)
	}
	if s.WaitP50S != 240 || s.WaitP90S != 480 || s.WaitP95S != 480 || s.RunP50S != 900 {
		t.Fatalf("percentiles = %+v", s)
	}
	if math.Abs(s.PerHour-2) > 1e-9 { // 8 runs over a 4 h window
		t.Fatalf("per hour = %v", s.PerHour)
	}
	if z := Summarize(nil, nil, time.Hour); z.Runs != 0 || z.PerHour != 0 || z.RedRate != 0 {
		t.Fatalf("empty = %+v", z)
	}
}
