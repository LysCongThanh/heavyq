package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Placement by tools (#148): a run goes only where its tools resolve on the PATH a job gets there. The two fake
// remotes are reached through `sh -c` like the others, but through a transport script that counts the tool probes,
// so the tests can tell a cached answer from a new probe. "box" has no env_path; "box2" has an env_path directory
// that holds the sentinel tool, so the very same command runs on one and is "command not found" on the other.

const sentinelTool = "hq-sentinel-tool"

// toolDir is a directory with one executable per name, to be a remote's env_path.
func toolDir(t *testing.T, names ...string) string {
	t.Helper()
	dir := realTempDir(t)
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\necho "+n+" ok\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// toolRemotesConfig is baseConfig plus box (no env_path) and box2 (env_path = envPath2).
func toolRemotesConfig(h *rig, envPath2 string) string {
	counter := filepath.Join(h.root, "tool-probes")
	transport := filepath.Join(h.root, "count-transport.sh")
	script := "#!/bin/sh\ncase \"$1\" in *\"' heavyq --tools\"*) echo probe >> " + counter + " ;; esac\nexec sh -c \"$1\"\n"
	if err := os.WriteFile(transport, []byte(script), 0o755); err != nil {
		h.t.Fatal(err)
	}
	remoteTable := func(name, extra string) string {
		work := filepath.Join(h.root, name+"-work")
		return "[[remote]]\nname = \"" + name + "\"\ntransport = [\"" + transport + "\"]\nwork_dir = \"" + work +
			"\"\ngit_url = \"" + filepath.Join(work, "git") + "\"\nheavy_slots = 1\n" + extra
	}
	return baseConfig + remoteTable("box", "") + remoteTable("box2", "env_path = \""+envPath2+"\"\n")
}

// commitFile adds a file to the repo and commits it.
func commitFile(t *testing.T, h *rig, repo, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, h, repo, "add", ".")
	gitIn(t, h, repo, "commit", "-q", "-m", "add "+name)
}

func TestE2ENeedsToolPlacesTheRunWhereTheToolResolves(t *testing.T) {
	h := newRig(t, "")
	h.setConfig(toolRemotesConfig(h, toolDir(t, sentinelTool)))
	repo := gitRepo(t, h)
	commitFile(t, h, repo, "needs.sh", sentinelTool+"\n") // the tool is used inside a script: argv[0] is just bash

	for _, c := range []struct {
		lane string
		args []string
		want string
	}{
		{"argv0", []string{"--", sentinelTool}, "box2"},
		{"shell", []string{"--", "sh", "-c", sentinelTool + " && echo done"}, "box2"},
		{"declared", []string{"--needs-tool", sentinelTool, "--", "bash", "needs.sh"}, "box2"},
		// Without the declaration the script is invisible to placement: the first remote of the list takes it.
		{"undeclared", []string{"--", "bash", "needs.sh"}, "box"},
	} {
		args := append([]string{"3", "--remote", "box,box2", "--lane", c.lane}, c.args...)
		rc, out := h.run(args...)
		wantRC := 0
		if c.want == "box" {
			wantRC = 127
		}
		if rc != wantRC || h.machineOfLane(c.lane) != c.want {
			t.Fatalf("%s: rc=%d (want %d), ran on %q (want %s)\n%s", c.lane, rc, wantRC, h.machineOfLane(c.lane), c.want, out)
		}
	}
}

func TestE2ENeedsToolWhyAndStatusNameTheRemoteThatLacksIt(t *testing.T) {
	h := newRig(t, "")
	h.setConfig(toolRemotesConfig(h, toolDir(t, sentinelTool)))
	gitRepo(t, h)
	hold := h.start("3", "--remote", "local", "--lane", "hold", "--", "sh", "-c", h.gateFile("go"))
	h.running(1)
	waiter := h.start("3", "--remote", "box,local", "--needs-tool", sentinelTool, "--lane", "waiter", "--", "true")
	h.waiting(1)
	probes := h.lines("tool-probes")
	if probes == 0 {
		t.Fatal("the waiting run never probed the remote for its tool")
	}

	rc, out := h.run("why", "waiter")
	if rc != 0 || !strings.Contains(out, "box:") || !strings.Contains(out, "lacks "+sentinelTool) || !strings.Contains(out, "env_path") {
		t.Fatalf("why waiter must name the remote, the tool and env_path: rc=%d\n%s", rc, out)
	}
	if got := h.statusJSON().Waiting[0].Reasons["box"]; !strings.Contains(got, "lacks "+sentinelTool) {
		t.Fatalf("status --json reason for box = %q", got)
	}
	if rc, out := h.run("status"); rc != 0 || !strings.Contains(out, "lacks "+sentinelTool) {
		t.Fatalf("status must show the reason: rc=%d\n%s", rc, out)
	}
	if now := h.lines("tool-probes"); now != probes {
		t.Fatalf("why and status read the cached answer; they probed %d more times", now-probes)
	}

	h.touch("go")
	hold.wait(t, 20*time.Second)
	if rc := waiter.wait(t, 20*time.Second); rc != 0 || h.machineOfLane("waiter") != "local" {
		t.Fatalf("the run takes local once it is free: rc=%d on %q\n%s", rc, h.machineOfLane("waiter"), waiter.out)
	}
}

func TestE2ENeedsToolNamedRemoteFailsFastBeforeShippingCode(t *testing.T) {
	h := newRig(t, "")
	envPath := toolDir(t, sentinelTool)
	h.setConfig(toolRemotesConfig(h, envPath))
	gitRepo(t, h)
	for _, c := range []struct {
		name string
		args []string
		want []string
	}{
		{"box lacks it", []string{"--remote", "box", "--", sentinelTool}, []string{sentinelTool, "box", "remote.env_path", "not set"}},
		{"box2 lacks another", []string{"--remote", "box2", "--needs-tool", "hq-absent-tool,hq-absent-two", "--", "true"},
			[]string{"hq-absent-tool", "hq-absent-two", "box2", "remote.env_path", envPath}},
		{"every listed remote lacks it", []string{"--remote", "box,box2", "--needs-tool", "hq-absent-tool", "--", "true"},
			[]string{"hq-absent-tool", "box", "box2"}},
	} {
		rc, out := h.run(append([]string{"3", "--lane", "ff"}, c.args...)...)
		if rc != ExitUsage {
			t.Fatalf("%s: rc=%d, want %d\n%s", c.name, rc, ExitUsage, out)
		}
		for _, w := range c.want {
			if !strings.Contains(out, w) {
				t.Fatalf("%s: output must contain %q\n%s", c.name, w, out)
			}
		}
	}
	for _, w := range []string{"box-work", "box2-work"} { // nothing was shipped: not even a work dir
		if _, err := os.Stat(filepath.Join(h.root, w, "git")); err == nil {
			t.Fatalf("%s/git exists: code was pushed to a remote that cannot run the command", w)
		}
	}
	if got := h.history(); len(got) != 0 {
		t.Fatalf("nothing may run: %+v", got)
	}
}

func TestE2ENeedsToolAnswersAreCachedPerRemoteAndFollowTheConfig(t *testing.T) {
	h := newRig(t, "")
	envPath := toolDir(t, sentinelTool)
	h.setConfig(toolRemotesConfig(h, envPath))
	gitRepo(t, h)
	run := func(lane string) {
		t.Helper()
		if rc, out := h.run("3", "--remote", "box,box2", "--needs-tool", sentinelTool, "--lane", lane, "--", "true"); rc != 0 {
			t.Fatalf("%s: rc=%d\n%s", lane, rc, out)
		}
	}
	run("one")
	if n := h.lines("tool-probes"); n != 2 {
		t.Fatalf("first run probes each remote once, got %d probes", n)
	}
	for _, f := range []string{"box.json", "box2.json"} {
		if _, err := os.Stat(filepath.Join(h.root, "remote-tools", f)); err != nil {
			t.Fatalf("the answer is kept in the state dir: %v", err)
		}
	}
	run("two") // another process, inside the TTL: no probe
	if n := h.lines("tool-probes"); n != 2 {
		t.Fatalf("a cached answer must not be probed again, got %d probes", n)
	}
	// env_path is part of what the answer is about: changing it asks again, for that remote only.
	h.setConfig(toolRemotesConfig(h, toolDir(t, sentinelTool, "extra")))
	run("three")
	if n := h.lines("tool-probes"); n != 3 {
		t.Fatalf("a changed env_path must be probed again (one remote), got %d probes", n)
	}
}

func TestE2ERemoteExit127NamesTheRemoteAndEnvPath(t *testing.T) {
	h := newRig(t, "")
	h.setConfig(toolRemotesConfig(h, toolDir(t)))
	gitRepo(t, h)
	// The missing command is not the first word, so placement cannot see it: the run fails with 127.
	rc, out := h.run("3", "--remote", "box", "--lane", "nf", "--", "sh", "-c", "echo start; hq-nosuch-cmd")
	if rc != 127 || !regexp.MustCompile(`(?m)^heavyq: .*127.* on box.*env_path`).MatchString(out) {
		t.Fatalf("want one hint line naming box and env_path: rc=%d\n%s", rc, out)
	}
	agent := h.human()
	agent.env = append(agent.env, "CLAUDECODE=1")
	rc, out = agent.run("3", "--remote", "box", "--lane", "nf2", "--", "sh", "-c", "echo start; hq-nosuch-cmd")
	if d := digestOf(t, out); rc != 127 || !strings.Contains(d, "box") || !strings.Contains(d, "env_path") || len(d) > 4096 {
		t.Fatalf("the agent digest must carry the hint within its budget: rc=%d\n%s", rc, d)
	}
	// A local 127 keeps the old wording.
	if rc, out = h.run("3", "--remote", "local", "--lane", "nf3", "--", "hq-nosuch-cmd"); rc != 127 || strings.Contains(out, "env_path") {
		t.Fatalf("local 127 has no remote hint: rc=%d\n%s", rc, out)
	}
}

func TestE2EDoctorListsWhichToolsResolveOnEachRemote(t *testing.T) {
	h := newRig(t, "")
	h.setConfig(toolRemotesConfig(h, toolDir(t, sentinelTool)))
	repo := gitRepo(t, h)
	commitFile(t, h, repo, "heavyq.toml", "[[gate]]\nname = \"web\"\nrun = [\"true\"]\nneeds_tools = [\""+sentinelTool+"\"]\n")
	rc, out := h.run("doctor")
	if rc != 0 {
		t.Fatalf("doctor rc=%d\n%s", rc, out)
	}
	line := func(remote string) string {
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "remote "+remote+": ") {
				return l
			}
		}
		t.Fatalf("no tools line for %s in:\n%s", remote, out)
		return ""
	}
	for _, c := range []struct{ remote, found, missing string }{
		{"box", "", sentinelTool},
		{"box2", sentinelTool, ""},
	} {
		l := line(c.remote)
		found, missing, _ := strings.Cut(l, "missing:")
		if c.found != "" && !strings.Contains(found, c.found) || c.missing != "" && !strings.Contains(missing, c.missing) ||
			c.found == "" && strings.Contains(found, sentinelTool) || c.missing == "" && strings.Contains(missing, sentinelTool) {
			t.Fatalf("%s: wrong split between found and missing:\n%s", c.remote, l)
		}
		for _, common := range []string{"go", "node", "npx", "pnpm", "python3", "cargo", "docker"} {
			if !regexp.MustCompile(`\b` + common + `\b`).MatchString(l) {
				t.Fatalf("%s: the common tool %s is neither found nor missing:\n%s", c.remote, common, l)
			}
		}
	}
	if !strings.Contains(line("box"), "env_path") {
		t.Fatalf("each line says what env_path is:\n%s", out)
	}
}

func TestE2ENeedsToolRefusesUnsafeNames(t *testing.T) {
	h := newRig(t, baseConfig)
	for _, bad := range []string{"a/b", "/usr/bin/go", "../x", "x;y", "a b", "$(id)", "-x", "", "a,,b", "a,", "x*", "`id`", "a\nb",
		strings.Repeat("x", 65)} {
		rc, out := h.run("3", "--needs-tool", bad, "--", "true")
		if rc != ExitUsage || !strings.Contains(out, "--needs-tool") {
			t.Errorf("--needs-tool %q: rc=%d, want %d with a message naming the flag\n%s", bad, rc, ExitUsage, out)
		}
	}
	many := strings.Join([]string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9", "b1", "b2", "b3", "b4", "b5", "b6", "b7", "b8"}, ",")
	if rc, out := h.run("3", "--needs-tool", many, "--", "true"); rc != ExitUsage || !strings.Contains(out, "at most") {
		t.Errorf("a list above the limit: rc=%d\n%s", rc, out)
	}
	// Plain names are fine, and a local run has nothing to probe.
	if rc, out := h.run("3", "--needs-tool", "sh,true", "--needs-tool", "env", "--", "true"); rc != 0 {
		t.Fatalf("valid tools on a local run: rc=%d\n%s", rc, out)
	}
	if got := h.history(); len(got) != 1 {
		t.Fatalf("only the valid run may be recorded: %+v", got)
	}
}

func TestE2EGateNeedsToolsPlaceEveryCommandWhereTheToolsResolve(t *testing.T) {
	h := newRig(t, "")
	h.setConfig(toolRemotesConfig(h, toolDir(t, sentinelTool)))
	repo := gitRepo(t, h)
	commitFile(t, h, repo, "needs.sh", sentinelTool+"\n")
	commitFile(t, h, repo, "heavyq.toml", `[[gate]]
name = "declared"
run = ["bash needs.sh"]
remote = "box,box2"
needs_tools = ["`+sentinelTool+`"]

[[gate]]
name = "implied"
run = ["`+sentinelTool+` && echo fine"]
remote = "box,box2"
`)
	for _, gate := range []string{"declared", "implied"} {
		if rc, out := h.run("gate", "run", gate); rc != 0 {
			t.Fatalf("gate run %s: rc=%d\n%s", gate, rc, out)
		}
		h.wantMachines(gate, "box2")
	}
}

func TestE2EGateRefusesUnsafeNeedsTools(t *testing.T) {
	h := newRig(t, baseConfig)
	repo := gitRepo(t, h)
	commitFile(t, h, repo, "heavyq.toml", "[[gate]]\nname = \"web\"\nrun = [\"true\"]\nneeds_tools = [\"a/b\"]\n")
	rc, out := h.run("gate", "run", "web")
	if rc != ExitUsage || !strings.Contains(out, "needs_tools") || !strings.Contains(out, `"a/b"`) || strings.Contains(out, "unknown key") {
		t.Fatalf("rc=%d, want %d naming needs_tools and the refused value\n%s", rc, ExitUsage, out)
	}
}
