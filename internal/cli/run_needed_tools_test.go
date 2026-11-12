package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/proof"
	"github.com/LysCongThanh/heavyq/internal/queue"
	"github.com/LysCongThanh/heavyq/internal/remote"
)

func TestImpliedToolsOfAGateCommandComeFromItsOwnString(t *testing.T) {
	for _, c := range []struct {
		argv []string
		want []string
	}{
		{proof.Argv("npm test"), []string{"npm"}},
		{proof.Argv("cd web && pnpm lint"), []string{"pnpm"}},
		{proof.Argv("bash ci/api.sh"), nil}, // a script file: declare its tools with needs_tools
		{proof.Argv("go test ./... | tail -3"), []string{"go"}},
		{[]string{"go", "vet", "./..."}, []string{"go"}},
		{[]string{"sh", "-c", "cargo build"}, []string{"cargo"}},
		{[]string{"./gradlew", "test"}, nil},
	} {
		if got := impliedTools(c.argv); !reflect.DeepEqual(got, c.want) {
			t.Errorf("impliedTools(%q) = %v, want %v", c.argv, got, c.want)
		}
	}
}

func TestAddNeedToolsMergesRepeatsAndFailsClosed(t *testing.T) {
	var o runOptions
	for _, spec := range []string{"go,node", "node,psql", "envsubst"} {
		if err := o.addNeedTools(spec); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{"go", "node", "psql", "envsubst"}; !reflect.DeepEqual(o.NeedTools, want) {
		t.Fatalf("NeedTools = %v, want %v", o.NeedTools, want)
	}
	for _, bad := range []string{"", "a/b", "a;b", "$(x)", "-x", "a,,b"} {
		before := append([]string(nil), o.NeedTools...)
		err := o.addNeedTools(bad)
		if err == nil || !strings.HasPrefix(err.Error(), "--needs-tool:") {
			t.Errorf("addNeedTools(%q) = %v, want an error naming the flag", bad, err)
		}
		if !reflect.DeepEqual(o.NeedTools, before) {
			t.Errorf("a refused value must change nothing: %v -> %v", before, o.NeedTools)
		}
	}
}

func TestToolReasonsAreRecognisedAndNeverCountAsBypassable(t *testing.T) {
	in := evalInput{cfg: &config.Config{Local: config.MachineConfig{Name: config.LocalName}}, probes: newProbeCache(time.Second),
		ticket: &queue.Ticket{Tools: []string{"node"}}}
	if reason := in.toolReason("local"); reason != "" {
		t.Fatalf("local is never probed: %q", reason)
	}
	if reason := in.toolReason("ghost"); reason != "" {
		t.Fatalf("an unknown machine is not this check's business: %q", reason)
	}
	for _, r := range []string{toolGapPrefix + "node on its PATH (see remote.env_path)", "lacks x"} {
		if !isToolReason(r) {
			t.Errorf("%q is a tool reason", r)
		}
	}
	for _, r := range []string{"", "all heavy slots busy", "paused (heavyq resume to admit again)", "load 9.1 > 6.0"} {
		if isToolReason(r) {
			t.Errorf("%q is not a tool reason", r)
		}
	}
}

// failingTransport is a real executable standing in for ssh that counts its calls and always fails.
func failingTransport(t *testing.T) (path, counter string) {
	t.Helper()
	dir := t.TempDir()
	counter = filepath.Join(dir, "calls")
	path = filepath.Join(dir, "transport.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho call >> "+counter+"\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path, counter
}

func countLines(path string) int {
	b, _ := os.ReadFile(path)
	return strings.Count(string(b), "\n")
}

// What `why` and `status` do: read what the scheduler stored, never ask the remote.
func TestMissingToolsReadsStoredAnswersAndNeverAsksTheRemote(t *testing.T) {
	state := t.TempDir()
	t.Setenv("HEAVYQ_HISTORY", filepath.Join(state, "history.jsonl"))
	transport, counter := failingTransport(t)
	m := config.MachineConfig{Name: "box", Transport: []string{transport}, EnvPath: "/opt/x/bin"}
	now := time.Now()
	if err := toolCache().Save(m, map[string]remote.ToolAnswer{
		"node":    {Found: false, At: now},
		"go":      {Found: true, At: now},
		"expired": {Found: false, At: now.Add(-time.Hour)},
	}); err != nil {
		t.Fatal(err)
	}
	pc := newProbeCache(time.Second)
	if got := pc.missingTools(m, []string{"node", "go", "expired", "never-asked"}); !reflect.DeepEqual(got, []string{"node"}) {
		t.Fatalf("missing = %v: only a fresh 'no' counts; unknown and expired answers are not misses", got)
	}
	if n := countLines(counter); n != 0 {
		t.Fatalf("a reader asked the remote %d times", n)
	}
	other := m
	other.EnvPath = "/somewhere/else"
	if got := newProbeCache(time.Second).missingTools(other, []string{"node"}); len(got) != 0 {
		t.Fatalf("answers about another env_path are no answers: %v", got)
	}
}

func TestRefreshToolsLeavesAnUnaskableRemoteUnknownAndDoesNotHammerIt(t *testing.T) {
	t.Setenv("HEAVYQ_HISTORY", filepath.Join(t.TempDir(), "history.jsonl"))
	transport, counter := failingTransport(t)
	cfg := &config.Config{Local: config.MachineConfig{Name: config.LocalName},
		Remotes: []config.MachineConfig{{Name: "box", Transport: []string{transport}}}}
	pc := newProbeCache(time.Second)

	pc.refreshTools(cfg, []string{"box"}, []string{"node"})
	if n := countLines(counter); n != 0 {
		t.Fatalf("a remote whose metrics probe never answered is not asked about tools (%d calls)", n)
	}
	pc.entries["box"] = probeEntry{at: time.Now()} // reachable, as the metrics probe saw it
	pc.refreshTools(cfg, []string{"box"}, []string{"node"})
	pc.refreshTools(cfg, []string{"box"}, []string{"node"})
	if n := countLines(counter); n != 1 {
		t.Fatalf("one failed question, then quiet for probeFailTTL: %d calls", n)
	}
	if got := pc.missingTools(cfg.Remotes[0], []string{"node"}); len(got) != 0 {
		t.Fatalf("not being able to ask is not a miss: %v", got)
	}
	pc.refreshTools(cfg, []string{"local", "ghost"}, nil) // no tools, local, unknown names: nothing to do
}
