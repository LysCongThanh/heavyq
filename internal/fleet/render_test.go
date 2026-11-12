package fleet

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReportJSONShape(t *testing.T) {
	in, _ := fixture(t)
	r := Collect(in)
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]any
	if err := json.Unmarshal(b, &top); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"schema", "generated_at", "window", "machines", "queues"} {
		if _, ok := top[k]; !ok {
			t.Errorf("top-level key %q missing", k)
		}
	}
	if top["schema"].(float64) != Schema {
		t.Errorf("schema = %v", top["schema"])
	}
	m := top["machines"].([]any)[0].(map[string]any)
	for _, k := range []string{"name", "role", "reachable", "cores", "load1", "load_ratio", "free_mb", "overload", "top", "slots", "cap"} {
		if _, ok := m[k]; !ok {
			t.Errorf("machine key %q missing: %v", k, m)
		}
	}
	q := top["queues"].([]any)[0].(map[string]any)
	for _, k := range []string{"name", "kind", "stats", "by_machine", "running", "waiting", "longest_waits"} {
		if _, ok := q[k]; !ok {
			t.Errorf("queue key %q missing: %v", k, q)
		}
	}
	s := q["stats"].(map[string]any)
	for _, k := range []string{"runs", "run_hours", "wait_p50_s", "wait_p90_s", "wait_p95_s", "run_p50_s", "per_hour", "red", "infra", "code", "red_rate"} {
		if _, ok := s[k]; !ok {
			t.Errorf("stats key %q missing: %v", k, s)
		}
	}
}

func TestMarkdownCarriesTimestampWindowAndSections(t *testing.T) {
	in, now := fixture(t)
	r := Collect(in)
	md := RenderMarkdown(r)
	for _, want := range []string{
		"# Fleet report", "Generated at " + now.UTC().Format("2006-01-02T15:04:05Z"), "Window: 24h", "## Machines", "## Queues",
		"### batch", "### heavyq", "slow-lane", "dead", "unreachable", "| runs ",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
}

func TestTextFitsATerminalAndFlagsOverload(t *testing.T) {
	in, _ := fixture(t)
	r := Collect(in)
	r.Machines[0].Overload, r.Machines[0].OverloadReasons = true, []string{"load 45.0 on 18 cores (2.50 per core)"}
	var b bytes.Buffer
	RenderText(&b, r)
	out := b.String()
	if !strings.Contains(out, "OVERLOAD") || !strings.Contains(out, "unreachable") || !strings.Contains(out, "batch") {
		t.Fatalf("text:\n%s", out)
	}
	for _, line := range strings.Split(out, "\n") {
		if len(line) > 120 {
			t.Errorf("line of %d columns: %q", len(line), line)
		}
	}
}

func bigReport() Report {
	r := Report{Schema: Schema}
	for i := 0; i < 30; i++ {
		m := Machine{Name: fmt.Sprintf("machine-%02d", i), Role: "observe_only", Reachable: true, Cores: 16, Load1: 40, LoadRatio: 2.5,
			Overload: i%2 == 0, OverloadReasons: []string{"load 40.0 on 16 cores (2.50 per core)", "RAM 900 MB free"},
			Cap: &Cap{Workers: 2, Reason: strings.Repeat("a long reasoning ", 6)}}
		for j := 0; j < 8; j++ {
			m.Top = append(m.Top, Proc{PID: j, Comm: "vitest-worker", Threads: 12, CPUPct: 99, RSSMB: 900, Cmd: strings.Repeat("x", 150), Queue: "batch", Lane: "some-long-lane-name-that-goes-on"})
		}
		r.Machines = append(r.Machines, m)
	}
	for i := 0; i < 10; i++ {
		q := Queue{Name: fmt.Sprintf("queue-%d", i), Stats: Stats{Runs: 500, WaitP50S: 2580, WaitP90S: 5280}}
		for j := 0; j < 20; j++ {
			q.LongestWaits = append(q.LongestWaits, Live{Lane: strings.Repeat("lane", 8), AgeS: 3000})
		}
		r.Queues = append(r.Queues, q)
	}
	return r
}

func TestAgentDigestStaysUnder4KBAndLeadsWithTheWorst(t *testing.T) {
	d := RenderAgent(bigReport())
	if len(d) >= 4096 {
		t.Fatalf("digest is %d bytes, budget is 4096", len(d))
	}
	if strings.Contains(d, "\x1b[") {
		t.Fatal("no ANSI in agent output")
	}
	if !strings.Contains(d, "OVERLOAD") || !strings.Contains(d, "machine-00") {
		t.Fatalf("digest hides the overloaded machines:\n%s", d)
	}
	in, _ := fixture(t)
	small := RenderAgent(Collect(in))
	if !strings.Contains(small, "batch") || !strings.Contains(small, "dead") {
		t.Fatalf("small digest lacks the queues and the dead machine:\n%s", small)
	}
}

func TestWriteFileAtomicReplacesWholeFileAndLeavesNoTemp(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fleet.md")
	if err := os.WriteFile(path, []byte("old report"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(path, []byte("new report")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new report" {
		t.Fatalf("content = %q", b)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("a temp file was left behind: %v", ents)
	}
	// The directory is gone: the error is reported and nothing is half written.
	if err := WriteFileAtomic(filepath.Join(dir, "missing", "fleet.md"), []byte("x")); err == nil {
		t.Fatal("expected an error")
	}
	// A reader never sees a partial file: rename, not truncate-and-write.
	before, _ := os.Stat(path)
	if err := WriteFileAtomic(path, bytes.Repeat([]byte("y"), 1<<20)); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(path)
	if os.SameFile(before, after) {
		t.Fatal("the file was rewritten in place instead of replaced by a rename")
	}
}
