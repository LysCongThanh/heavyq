package fleet

import (
	"strings"
	"testing"
)

func TestOverloadRule(t *testing.T) {
	calm := Reading{Known: true, Cores: 16, Load1: 4, FreeMB: 20000, TotalMB: 32000, PSIMemory: -1}
	for _, c := range []struct {
		name    string
		mutate  func(r *Reading)
		over    bool
		mention string
	}{
		{"calm", func(r *Reading) {}, false, ""},
		{"load 1.0 per core is busy, not overload", func(r *Reading) { r.Load1 = 16 }, false, ""},
		{"load 1.5 per core", func(r *Reading) { r.Load1 = 24 }, true, "load"},
		{"load 45 on 18 cores", func(r *Reading) { r.Cores, r.Load1 = 18, 45 }, true, "load"},
		{"load 56 on 10 cores", func(r *Reading) { r.Cores, r.Load1 = 10, 56 }, true, "load"},
		{"ram under 8 percent", func(r *Reading) { r.FreeMB = 2000 }, true, "RAM"},
		{"ram under 1 GB with unknown total", func(r *Reading) { r.TotalMB, r.FreeMB = 0, 900 }, true, "RAM"},
		{"ram 1 GB free is fine with unknown total", func(r *Reading) { r.TotalMB, r.FreeMB = 0, 1024 }, false, ""},
		{"memory pressure 25", func(r *Reading) { r.PSIMemory = 25 }, true, "pressure"},
		{"memory pressure 24.9", func(r *Reading) { r.PSIMemory = 24.9 }, false, ""},
		{"unknown metrics are not overload", func(r *Reading) { *r = Reading{} }, false, ""},
	} {
		r := calm
		c.mutate(&r)
		over, why := Overload(r)
		if over != c.over {
			t.Errorf("%s: overload = %v (%v), want %v", c.name, over, why, c.over)
		}
		if c.over && !strings.Contains(strings.Join(why, ";"), c.mention) {
			t.Errorf("%s: reasons %v do not mention %q", c.name, why, c.mention)
		}
		if !c.over && len(why) != 0 {
			t.Errorf("%s: reasons %v without overload", c.name, why)
		}
	}
}

func TestSuggestCap(t *testing.T) {
	for _, c := range []struct {
		cores, slots, want int
	}{
		{18, 6, 3}, {10, 4, 2}, {16, 2, 8}, {4, 8, 1}, {8, 0, 8}, {0, 3, 1},
	} {
		got := SuggestCap(c.cores, c.slots)
		if got.Workers != c.want {
			t.Errorf("SuggestCap(%d,%d) = %d, want %d", c.cores, c.slots, got.Workers, c.want)
		}
		if got.Reason == "" {
			t.Errorf("SuggestCap(%d,%d) shows no reasoning", c.cores, c.slots)
		}
	}
	if r := SuggestCap(18, 6).Reason; !strings.Contains(r, "18") || !strings.Contains(r, "6") {
		t.Errorf("reason %q must show the arithmetic", r)
	}
}
