package remote

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ProbeTools asks the real job script (remote_job.sh, --tools mode) through the sh -c transport, so the PATH it
// answers on is built by the very code a job uses.

const absentTool = "hq-surely-absent-tool"

// toolsIn writes an executable per name into a new directory and returns it.
func toolsIn(t *testing.T, names ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestProbeToolsAnswersOnTheJobPath(t *testing.T) {
	m := fakeRemote(t)
	dir := toolsIn(t, "hq-in-env-path")
	if err := os.WriteFile(filepath.Join(dir, "hq-not-executable"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "hq-a-directory"), 0o755); err != nil {
		t.Fatal(err)
	}
	tools := []string{"sh", "hq-in-env-path", "hq-not-executable", "hq-a-directory", absentTool}

	got, err := ProbeTools(m, tools, 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	for tool, want := range map[string]bool{"sh": true, "hq-in-env-path": false, "hq-not-executable": false, "hq-a-directory": false, absentTool: false} {
		if got[tool] != want {
			t.Errorf("without env_path: %s = %v, want %v", tool, got[tool], want)
		}
	}

	m.EnvPath = dir
	if got, err = ProbeTools(m, tools, 20*time.Second); err != nil || !got["hq-in-env-path"] || got["hq-not-executable"] || got["hq-a-directory"] || got[absentTool] {
		t.Fatalf("with env_path: %v, %v (a file that is not executable, a directory and an absent name are not tools)", got, err)
	}
}

func TestProbeToolsExpandsHomeInEnvPathLikeAJob(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, "tools", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "hq-home-tool"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	m := fakeRemote(t)
	m.EnvPath = "~/tools/bin"
	if got, err := ProbeTools(m, []string{"hq-home-tool"}, 20*time.Second); err != nil || !got["hq-home-tool"] {
		t.Fatalf("~/ is the remote home: %v, %v", got, err)
	}
}

func TestProbeToolsSeesTheLoginShellPathOnDarwinLikeAJob(t *testing.T) {
	darwinStubs(t) // uname says Darwin: the script asks the login shell for its PATH, as the job does
	home := t.TempDir()
	bin := toolsIn(t, "hq-login-tool")
	if err := os.WriteFile(filepath.Join(home, ".bash_profile"), []byte("echo profile noise\nexport PATH="+bin+":$PATH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	got, err := ProbeTools(fakeRemote(t), []string{"hq-login-tool", absentTool}, 20*time.Second)
	if err != nil || !got["hq-login-tool"] || got[absentTool] {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestProbeToolsTakesNoSlotAndTouchesNothingOnTheRemote(t *testing.T) {
	m := fakeRemote(t)
	if _, err := ProbeTools(m, []string{"sh"}, 20*time.Second); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(m.WorkDir); err == nil {
		t.Fatalf("%s exists: a probe must not create the work dir", m.WorkDir)
	}
}

func TestProbeToolsRefusesUnsafeNamesBeforeAndOnTheRemote(t *testing.T) {
	m := fakeRemote(t)
	for _, bad := range []string{"a/b", "x;touch " + filepath.Join(t.TempDir(), "pwned"), "$(id)", "-x", "", "a b"} {
		if _, err := ProbeTools(m, []string{"sh", bad}, 20*time.Second); err == nil {
			t.Errorf("ProbeTools(%q) must fail without asking", bad)
		}
	}
	// The script checks again, whoever called it: a name it does not accept is "bad", and parsing refuses the answer.
	out, err := exec.Command("bash", "-c", jobScript, "heavyq", "--tools", "a;b", "sh").Output()
	if err != nil || !strings.Contains(string(out), "heavyq-tool a;b bad") || !strings.Contains(string(out), "heavyq-tool sh yes") {
		t.Fatalf("script output %q, %v", out, err)
	}
	if _, err := parseToolProbe(string(out), []string{"a;b", "sh"}); err == nil {
		t.Fatal("a refused name must be an error, not 'missing'")
	}
}

func TestProbeToolsErrorsWhenTheRemoteCannotBeAsked(t *testing.T) {
	m := fakeRemote(t)
	m.Transport = []string{"false"}
	if _, err := ProbeTools(m, []string{"sh"}, 20*time.Second); err == nil {
		t.Fatal("an unreachable remote is an error, never 'missing'")
	}
	if got, err := ProbeTools(fakeRemote(t), nil, time.Second); err != nil || len(got) != 0 {
		t.Fatalf("no tools, no question: %v, %v", got, err)
	}
}

func TestParseToolProbeIgnoresNoiseAndNeedsEveryAnswer(t *testing.T) {
	got, err := parseToolProbe("motd\nheavyq-tool go yes\nwarning: x\nheavyq-tool npx no\n", []string{"go", "npx"})
	if err != nil || !got["go"] || got["npx"] || len(got) != 2 {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := parseToolProbe("heavyq-tool go yes\n", []string{"go", "npx"}); err == nil {
		t.Fatal("a missing answer is an error")
	}
	if _, err := parseToolProbe("heavyq-tool go maybe\n", []string{"go"}); err == nil {
		t.Fatal("an unknown verdict is an error")
	}
}
