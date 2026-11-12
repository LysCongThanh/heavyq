package fleet

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/history"
	"github.com/LysCongThanh/heavyq/internal/queue"
	"github.com/LysCongThanh/heavyq/internal/remote"
)

// fixture writes a foreign queue in its documented layout (a TSV history and a
// tickets directory) and returns an Input over it, with a calm local machine, an
// observed one reached the same way, and a dead one.
func fixture(t *testing.T) (Input, time.Time) {
	t.Helper()
	root := t.TempDir()
	now := time.Unix(1_800_000_000, 0)
	hist := ""
	add := func(ago time.Duration, machine, lane string, wait, run float64, exit int) {
		hist += tsvLine(now.Add(-ago).Unix(), machine, lane, 3, 0, wait, run, exit)
	}
	add(48*time.Hour, "local", "too-old", 1, 1, 0) // outside the 24 h window
	add(3*time.Hour, "local", "gate-a", 2580, 900, 0)
	add(2*time.Hour, "local", "gate-b", 5280, 900, 1)
	add(90*time.Minute, "far", "gate-c", 600, 900, 255)
	add(30*time.Minute, "far", "gate-d", 60, 900, 75)
	histPath := filepath.Join(root, "history.tsv")
	if err := os.WriteFile(histPath, []byte(hist), 0o600); err != nil {
		t.Fatal(err)
	}
	tickets := filepath.Join(root, "tickets")
	if err := os.Mkdir(tickets, 0o700); err != nil {
		t.Fatal(err)
	}
	stamp := func(ago time.Duration) string { return padNanos(now.Add(-ago)) } // 20 digits, zero padded
	for name := range map[string]bool{
		"3-" + stamp(2*time.Hour) + "-111-slow-lane":         true,
		"3-" + stamp(10*time.Minute) + "-222-fresh-lane":     true,
		"1-" + stamp(5*time.Minute) + "-333-active-lane.run": true,
	} {
		if err := os.WriteFile(filepath.Join(tickets, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	in := Input{
		Now: now, Window: 24 * time.Hour, Top: 5, ProbeTimeout: 20 * time.Second,
		Alive: func(int) bool { return true },
		Machines: []MachineSpec{
			{Name: "local", Local: true, Transport: local, WorkDir: root, HeavySlots: []string{"h1", "h2"}, LightSlots: []string{"l1"}},
			{Name: "watched", ObserveOnly: true, Transport: local, WorkDir: root},
			{Name: "dead", ObserveOnly: true, Transport: remote.Transport{"false"}, WorkDir: root},
		},
		Foreign: []config.ForeignConfig{{
			Name: "batch", History: histPath, Format: "tsv", Columns: config.DefaultForeignColumns,
			TicketsDir: tickets, InfraExits: []int{75},
		}},
		Heavyq: HeavyqInput{Runs: []history.Record{
			{End: now.Add(-time.Hour), Machine: "local", Lane: "own-lane", WaitSecs: 5, RunSecs: 30, Exit: 0},
			{End: now.Add(-50 * time.Hour), Machine: "local", Lane: "ancient", RunSecs: 30},
			{End: now.Add(-20 * time.Minute), Machine: "local", Lane: "own-red", RunSecs: 30, Exit: 76},
			{End: now.Add(-10 * time.Minute), Machine: "local", Lane: "never-ran", Exit: 78, Result: history.OutcomeCancelled},
		}},
	}
	return in, now
}

func padNanos(t time.Time) string {
	s := ""
	n := t.UnixNano()
	for i := 0; i < 20; i++ {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func machineNamed(r Report, name string) *Machine {
	for i := range r.Machines {
		if r.Machines[i].Name == name {
			return &r.Machines[i]
		}
	}
	return nil
}

func queueNamed(r Report, name string) *Queue {
	for i := range r.Queues {
		if r.Queues[i].Name == name {
			return &r.Queues[i]
		}
	}
	return nil
}

func TestCollectBuildsTheWholeFleetReport(t *testing.T) {
	in, now := fixture(t)
	start := time.Now()
	r := Collect(in)
	if d := time.Since(start); d > 15*time.Second {
		t.Fatalf("collect took %s", d)
	}
	if r.Schema != Schema || !r.GeneratedAt.Equal(now) || r.Window.Seconds != 86400 || !r.Window.Since.Equal(now.Add(-24*time.Hour)) {
		t.Fatalf("header = %+v", r)
	}

	loc, watched, dead := machineNamed(r, "local"), machineNamed(r, "watched"), machineNamed(r, "dead")
	if loc == nil || watched == nil || dead == nil {
		t.Fatalf("machines = %+v", r.Machines)
	}
	if !loc.Reachable || loc.Role != "local" || loc.Cores < 1 || loc.Cap == nil || loc.Cap.Reason == "" {
		t.Fatalf("local = %+v", loc)
	}
	if loc.Slots.Heavy != 2 || loc.Slots.Light != 1 {
		t.Fatalf("local slots = %+v", loc.Slots)
	}
	if !watched.Reachable || watched.Role != "observe_only" || watched.Slots.Heavy != 0 {
		t.Fatalf("observed machine = %+v", watched)
	}
	if dead.Reachable || dead.Error == "" || dead.Overload {
		t.Fatalf("a dead machine is unreachable with a reason, not overloaded: %+v", dead)
	}

	heavyq, batch := queueNamed(r, "heavyq"), queueNamed(r, "batch")
	if heavyq == nil || batch == nil {
		t.Fatalf("queues = %+v", r.Queues)
	}
	if heavyq.Stats.Runs != 2 || heavyq.Stats.Infra != 1 || heavyq.Stats.Code != 0 {
		t.Fatalf("heavyq stats = %+v (the cancelled run never ran, the ancient one is outside the window, 76 is infra)", heavyq.Stats)
	}
	if batch.Stats.Runs != 4 || batch.Stats.Red != 3 || batch.Stats.Infra != 2 || batch.Stats.Code != 1 {
		t.Fatalf("batch stats = %+v", batch.Stats)
	}
	if len(batch.ByMachine) != 2 {
		t.Fatalf("batch by machine = %+v", batch.ByMachine)
	}
	if len(batch.Running) != 1 || batch.Running[0].Lane != "active-lane" {
		t.Fatalf("running = %+v", batch.Running)
	}
	if len(batch.Waiting) != 2 || len(batch.LongestWaits) == 0 || batch.LongestWaits[0].Lane != "slow-lane" ||
		batch.LongestWaits[0].AgeS != 7200 {
		t.Fatalf("waiting = %+v longest = %+v", batch.Waiting, batch.LongestWaits)
	}
}

func TestCollectReportsAnUnreadableQueueWithoutLosingTheRest(t *testing.T) {
	in, _ := fixture(t)
	in.Foreign[0].History = filepath.Join(t.TempDir(), "missing.tsv")
	r := Collect(in)
	b := queueNamed(r, "batch")
	if b == nil || b.Error == "" {
		t.Fatalf("batch = %+v", b)
	}
	if queueNamed(r, "heavyq") == nil || machineNamed(r, "local") == nil {
		t.Fatal("one broken adapter must not hide the other queue or the machines")
	}
}

func TestCollectAttributesLocalProcessesToTickets(t *testing.T) {
	in, _ := fixture(t)
	in.Alive = func(pid int) bool { return true }
	r := Collect(in)
	loc := machineNamed(r, "local")
	for _, p := range loc.Top {
		if p.Queue != "" && p.Lane == "" {
			t.Fatalf("an attributed process names its lane: %+v", p)
		}
	}
	if loc.Slots.BusyBy == nil {
		t.Fatal("busy slots by owner must always be present")
	}
}

func TestQueueSnapshotOfHeavyqShowsLiveTickets(t *testing.T) {
	in, now := fixture(t)
	in.Heavyq.Snapshot = queue.Snapshot{
		Waiting: []*queue.Ticket{{Lane: "w1", Prio: 2, Since: now.Add(-30 * time.Minute)}},
		Running: []*queue.Ticket{{Lane: "r1", Prio: 3, Since: now.Add(-time.Hour), ClaimedAt: now.Add(-10 * time.Minute), Machine: "local", Slot: "h1", Running: true}},
	}
	r := Collect(in)
	h := queueNamed(r, "heavyq")
	if len(h.Running) != 1 || h.Running[0].Machine != "local" || h.Running[0].Slot != "h1" || h.Running[0].AgeS != 600 {
		t.Fatalf("running = %+v", h.Running)
	}
	if len(h.Waiting) != 1 || h.Waiting[0].AgeS != 1800 {
		t.Fatalf("waiting = %+v", h.Waiting)
	}
}
