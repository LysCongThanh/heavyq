package fleet

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/LysCongThanh/heavyq/internal/remote"
	"github.com/LysCongThanh/heavyq/internal/slots"
)

// local is the transport of the machine heavyq runs on: the probe script goes
// through `sh -c`, as it goes through `ssh host` for a remote.
var local = remote.Transport{"sh", "-c"}

func TestParseProbeReadsEveryLine(t *testing.T) {
	out := "motd noise\n" +
		"heavyq-probe 4096 1.50 8 h1,l1\n" +
		"fleet-mem 16000\n" +
		"fleet-psi 1.50 22.25 -\n" +
		"fleet-slot\ts1\t1\n" +
		"fleet-slot\tl1\t0\n" +
		"fleet-proc\t4242\t4200,4100,1\t187.5\t24\t512000\tvitest\t/work/app-wt-fix/web\tnode /work/node_modules/.bin/vitest --token=abc123secret\n" +
		"fleet-proc\t77\t\t3.0\t1\t1024\tsh\t\t\n"
	p, err := ParseProbe(out)
	if err != nil {
		t.Fatal(err)
	}
	m := p.Metrics
	if !m.Known || m.FreeMB != 4096 || m.TotalMB != 16000 || m.Cores != 8 || m.Load1 != 1.5 {
		t.Fatalf("metrics = %+v", m)
	}
	if !p.HeavyqBusy["h1"] || !p.HeavyqBusy["l1"] {
		t.Fatalf("heavyq busy = %v", p.HeavyqBusy)
	}
	if p.PSI.CPU != 1.5 || p.PSI.Memory != 22.25 || p.PSI.IO != -1 {
		t.Fatalf("psi = %+v", p.PSI)
	}
	if len(p.ForeignSlots) != 2 || p.ForeignSlots[0].Name != "s1" || !p.ForeignSlots[0].Busy || p.ForeignSlots[0].Light ||
		p.ForeignSlots[1].Name != "l1" || p.ForeignSlots[1].Busy || !p.ForeignSlots[1].Light {
		t.Fatalf("foreign slots = %+v", p.ForeignSlots)
	}
	if len(p.Procs) != 2 {
		t.Fatalf("procs = %+v", p.Procs)
	}
	v := p.Procs[0]
	if v.PID != 4242 || v.Comm != "vitest" || v.Threads != 24 || v.CPUPct != 187.5 || v.RSSMB != 500 ||
		v.CWD != "/work/app-wt-fix/web" || len(v.Ancestors) != 3 || v.Ancestors[0] != 4200 {
		t.Fatalf("proc = %+v", v)
	}
	if v.Cmd == "" || containsSecret(v.Cmd) {
		t.Fatalf("command line %q must be kept and redacted", v.Cmd)
	}
	if p.Procs[1].CWD != "" || len(p.Procs[1].Ancestors) != 0 {
		t.Fatalf("empty fields must stay empty: %+v", p.Procs[1])
	}
}

func containsSecret(s string) bool {
	for i := 0; i+len("abc123secret") <= len(s); i++ {
		if s[i:i+len("abc123secret")] == "abc123secret" {
			return true
		}
	}
	return false
}

func TestParseProbeUnknownMetricsAndGarbage(t *testing.T) {
	p, err := ParseProbe("heavyq-probe - - 4 -\n")
	if err != nil || p.Metrics.Known || p.PSI.CPU != -1 || len(p.Procs) != 0 {
		t.Fatalf("unknown metrics: %+v %v", p, err)
	}
	if _, err := ParseProbe("garbage"); err == nil {
		t.Fatal("output without the probe line must be an error")
	}
}

// A real busy process in a real directory shows up as a top consumer with its
// parent chain; real flock'd lock files are reported busy without taking them.
func TestProbeMachineSeesARealBurnerAndRealSlots(t *testing.T) {
	root := t.TempDir()
	cwd := filepath.Join(root, "app-wt-fix")
	if err := os.Mkdir(cwd, 0o700); err != nil {
		t.Fatal(err)
	}
	burner := exec.Command("sh", "-c", "while :; do :; done")
	burner.Dir = cwd
	if err := burner.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = burner.Process.Kill(); _ = burner.Wait() })

	work := filepath.Join(root, "work")
	slotsDir := filepath.Join(root, "foreign-slots")
	for _, d := range []string{filepath.Join(work, "slots"), slotsDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	heldHeavyq, err := slots.TryLock(filepath.Join(work, "slots", "h1.lock"))
	if err != nil || heldHeavyq == nil {
		t.Fatalf("lock h1: %v", err)
	}
	defer heldHeavyq.Release()
	heldForeign, err := slots.TryLock(filepath.Join(slotsDir, "s1.lock"))
	if err != nil || heldForeign == nil {
		t.Fatalf("lock s1: %v", err)
	}
	defer heldForeign.Release()
	for _, free := range []string{"s2.lock", "l1.lock"} {
		if err := os.WriteFile(filepath.Join(slotsDir, free), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(300 * time.Millisecond) // let the burner own a CPU

	p, err := ProbeMachine(local, ProbeSpec{WorkDir: work, HeavySlots: []string{"h1", "h2"}, ForeignSlotDirs: []string{slotsDir}, Top: 8,
		Pids: []int{burner.Process.Pid}}, 90*time.Second) // pinned: a machine busier than this one cannot push it out of the top
	if err != nil {
		t.Fatal(err)
	}
	if p.Metrics.Cores < 1 || (p.Metrics.Known && p.Metrics.TotalMB <= 0) {
		t.Fatalf("metrics = %+v", p.Metrics)
	}
	if !p.HeavyqBusy["h1"] || p.HeavyqBusy["h2"] {
		t.Fatalf("heavyq slots busy = %v", p.HeavyqBusy)
	}
	busy := map[string]bool{}
	for _, s := range p.ForeignSlots {
		busy[s.Name] = s.Busy
	}
	if len(p.ForeignSlots) != 3 || !busy["s1"] || busy["s2"] || busy["l1"] {
		t.Fatalf("foreign slots = %+v", p.ForeignSlots)
	}
	var found *Proc
	for i := range p.Procs {
		if p.Procs[i].PID == burner.Process.Pid {
			found = &p.Procs[i]
		}
	}
	if found == nil {
		t.Fatalf("the burner (pid %d) is not among the top consumers: %+v", burner.Process.Pid, p.Procs)
	}
	if found.CPUPct <= 0 {
		t.Fatalf("a busy loop shows %.1f%% CPU, want some", found.CPUPct)
	}
	if found.RSSMB < 0 || found.Comm == "" {
		t.Fatalf("burner = %+v", found)
	}
	hasParent := false
	for _, a := range found.Ancestors {
		hasParent = hasParent || a == os.Getpid()
	}
	if !hasParent {
		t.Fatalf("ancestors %v must lead to this test process %d", found.Ancestors, os.Getpid())
	}
	if runtime.GOOS == "linux" {
		if found.Threads < 1 || found.CWD != cwd {
			t.Fatalf("linux details: threads %d cwd %q want %q", found.Threads, found.CWD, cwd)
		}
	}
}

func TestProbeMachineUnreachableAndHangingNeverBlock(t *testing.T) {
	start := time.Now()
	if _, err := ProbeMachine(remote.Transport{"false"}, ProbeSpec{WorkDir: "w"}, 5*time.Second); err == nil {
		t.Fatal("a transport that fails must be an error")
	}
	// A machine that accepts the connection and never answers.
	if _, err := ProbeMachine(remote.Transport{"sh", "-c", "sleep 30"}, ProbeSpec{WorkDir: "w"}, 600*time.Millisecond); err == nil {
		t.Fatal("a hanging machine must time out")
	}
	if d := time.Since(start); d > 30*time.Second {
		t.Fatalf("the report waited %s for dead machines", d)
	}
}
