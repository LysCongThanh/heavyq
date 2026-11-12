package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LysCongThanh/heavyq/internal/fleet"
)

// fleetRig is a rig with a foreign queue in its documented layout (a TSV
// history and a tickets directory), a machine heavyq only observes (reached
// through `sh -c`, like the other fake remotes) and one that never answers.
func fleetRig(t *testing.T, silent bool) *rig {
	t.Helper()
	h := newRig(t, "")
	hist := filepath.Join(h.root, "foreign-history.tsv")
	tickets := filepath.Join(h.root, "foreign-tickets")
	if err := os.Mkdir(tickets, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	var b strings.Builder
	for i := 5; i >= 0; i-- { // appended in time order, like a real history
		exit := []int{0, 0, 1, 255, 0, 75}[i]
		fmt.Fprintf(&b, "%d\tlocal\tgate-%d\t3\t0\t%d\t%d\t%d\n", now.Add(-time.Duration(i+1)*time.Hour).Unix(), i, 100*(i+1), 600, exit)
	}
	if err := os.WriteFile(hist, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	// A waiting ticket owned by a live process: this test process.
	name := fmt.Sprintf("3-%020d-%d-stuck-gate", now.Add(-40*time.Minute).UnixNano(), os.Getpid())
	if err := os.WriteFile(filepath.Join(tickets, name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	silentMachine := ""
	if silent {
		silentMachine = `
[[remote]]
name = "silent"
observe_only = true
transport = ["sh", "-c", "exit 3"]`
	}
	h.setConfig(baseConfig + `
[[remote]]
name = "watched"
observe_only = true
transport = ["sh", "-c"]` + silentMachine + `
[[foreign]]
name = "batch"
history = "` + hist + `"
tickets_dir = "` + tickets + `"
infra_exits = [75]
`)
	return h
}

func TestE2EFleetJSON(t *testing.T) {
	h := fleetRig(t, true)
	rc, out := h.run("--config", filepath.Join(h.root, "config.toml"), "fleet", "--json", "--timeout", "60s")
	if rc != 0 {
		t.Fatalf("rc=%d\n%s", rc, out)
	}
	var r fleet.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	names := map[string]fleet.Machine{}
	for _, m := range r.Machines {
		names[m.Name] = m
	}
	if !names["local"].Reachable || !names["watched"].Reachable || names["watched"].Role != "observe_only" {
		t.Fatalf("machines = %+v", r.Machines)
	}
	if s := names["silent"]; s.Reachable || s.Error == "" {
		t.Fatalf("a machine whose connection fails is unreachable, with a reason: %+v", s)
	}
	var batch *fleet.Queue
	for i := range r.Queues {
		if r.Queues[i].Name == "batch" {
			batch = &r.Queues[i]
		}
	}
	if batch == nil || batch.Stats.Runs != 6 || batch.Stats.Infra != 2 || batch.Stats.Code != 1 {
		t.Fatalf("batch = %+v", batch)
	}
	if len(batch.Waiting) != 1 || batch.Waiting[0].Lane != "stuck-gate" {
		t.Fatalf("live tickets of the foreign queue: %+v", batch.Waiting)
	}
}

func TestE2EFleetMarkdownAgentAndWindow(t *testing.T) {
	h := fleetRig(t, false)
	md := filepath.Join(h.root, "out", "fleet.md")
	if err := os.Mkdir(filepath.Dir(md), 0o700); err != nil {
		t.Fatal(err)
	}
	if rc, out := h.run("fleet", "--timeout", "60s", "--md", md); rc != 0 {
		t.Fatalf("rc=%d\n%s", rc, out)
	}
	b, err := os.ReadFile(md)
	if err != nil || !strings.Contains(string(b), "Generated at") || !strings.Contains(string(b), "## Queues") {
		t.Fatalf("markdown: %v\n%s", err, b)
	}
	if ents, _ := os.ReadDir(filepath.Dir(md)); len(ents) != 1 {
		t.Fatalf("temp file left behind: %v", ents)
	}

	rc, digest := h.run("fleet", "--timeout", "60s", "--agent")
	if rc != 0 || len(digest) >= 4096 || strings.Contains(digest, "\x1b[") || !strings.Contains(digest, "batch") {
		t.Fatalf("agent digest rc=%d len=%d:\n%s", rc, len(digest), digest)
	}

	// Two hours back holds 1 or 2 of the six runs (they are 1..6 hours old).
	_, out := h.run("fleet", "--timeout", "60s", "--json", "--since", "2h30m")
	var r fleet.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, q := range r.Queues {
		if q.Name == "batch" && q.Stats.Runs != 2 {
			t.Fatalf("--since 2h30m kept %d runs, want 2", q.Stats.Runs)
		}
	}
}

func TestE2EFleetRefusesBadInputAndObservedMachinesTakeNoRuns(t *testing.T) {
	h := fleetRig(t, false)
	for _, args := range [][]string{
		{"fleet", "--since", "soon"}, {"fleet", "--since", "-1h"}, {"fleet", "--timeout", "0s"}, {"fleet", "extra"},
		{"fleet", "--json", "--agent"},
	} {
		if rc, out := h.run(args...); rc != 2 {
			t.Errorf("heavyq %v: rc=%d, want 2\n%s", args, rc, out)
		}
	}
	// "watched" is only observed: it never receives a run.
	if rc, out := h.run("3", "--remote", "watched", "--", "true"); rc == 0 {
		t.Fatalf("a run was placed on an observe_only machine\n%s", out)
	}
}
