package cli

import (
	"regexp"
	"strings"
	"testing"
)

// The other surfaces of placement by tools (#148): the exit 127 hint, `heavyq doctor`, fail-closed names, and the
// gate key needs_tools. The rig and the fake remotes are those of e2e_needs_tool_placement_test.go.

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
			if l = strings.TrimSpace(l); strings.HasPrefix(l, "remote "+remote+": ") {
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
