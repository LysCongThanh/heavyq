package cli

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

// These tests drive `heavyq retarget`: a waiting ticket changes the machines it may run on without being
// cancelled and resubmitted. The remote is the `sh -c` one of remoteConfig (box: one heavy slot), local has one
// heavy slot too, so a job holding a slot makes the next ticket wait.

func pidOf(p *proc) string { return strconv.Itoa(p.cmd.Process.Pid) }

// holdSlot starts a job that keeps the heavy slot of machine until the file "go" appears.
func (h *rig) holdSlot(machine string) *proc {
	h.t.Helper()
	p := h.start("5", "--remote", machine, "--lane", "hold-"+machine, "--", "sh", "-c", h.gateFile("go"))
	h.running(len(h.snapshot().Running) + 1)
	return p
}

// A ticket waiting for a busy box moves to local, where there is a free slot, and runs there.
func TestE2ERetargetMovesAWaitingTicketToAnotherMachine(t *testing.T) {
	h := newRig(t, "")
	h.setConfig(remoteConfig(h, ""))
	gitRepo(t, h)
	hold := h.holdSlot("box")
	mover := h.start("3", "--remote", "box", "--lane", "mover", "--", "sh", "-c", "cat marker.txt")
	h.waiting(1)
	if w := h.snapshot().Waiting[0]; w.Target != "box" || len(w.Candidates) != 1 || w.Candidates[0] != "box" ||
		!strings.HasPrefix(w.Ship, "app@") {
		t.Fatalf("before: target %q candidates %v ship %q (a remote ticket records the commit it ships)", w.Target, w.Candidates, w.Ship)
	}

	rc, out := h.run("retarget", pidOf(mover), "--remote", "local")
	if rc != 0 || !strings.Contains(out, "local") {
		t.Fatalf("retarget rc=%d\n%s", rc, out)
	}
	if rc := mover.wait(t, 30*time.Second); rc != 0 || !strings.Contains(mover.out.String(), "from-commit") {
		t.Fatalf("mover rc=%d\n%s", rc, mover.out)
	}
	if got := h.machineOfLane("mover"); got != "local" {
		t.Fatalf("the ticket ran on %q, want local (box was busy the whole time)", got)
	}
	h.touch("go")
	hold.wait(t, 30*time.Second)
}

// A ticket that recorded an exact commit may move to a remote, and ships that commit, not the work tree.
func TestE2ERetargetShipsTheRecordedCommitToARemote(t *testing.T) {
	h := newRig(t, "")
	h.setConfig(remoteConfig(h, ""))
	repo := gitRepo(t, h)
	sha := gitOutput(t, h, repo, "rev-parse", "HEAD")
	hold := h.holdSlot("local")
	mover := h.start("3", "--remote", "local", "--ref", sha, "--lane", "mover", "--", "sh", "-c", "cat marker.txt")
	h.waiting(1)
	h.edit(repo, "dirty\n") // an uncommitted edit must not travel

	if rc, out := h.run("retarget", pidOf(mover), "--remote", "box"); rc != 0 {
		t.Fatalf("retarget rc=%d\n%s", rc, out)
	}
	if rc := mover.wait(t, 30*time.Second); rc != 0 || !strings.Contains(mover.out.String(), "from-commit") ||
		strings.Contains(mover.out.String(), "dirty") {
		t.Fatalf("mover rc=%d\n%s", rc, mover.out)
	}
	if got := h.machineOfLane("mover"); got != "box" {
		t.Fatalf("the ticket ran on %q, want box", got)
	}
	h.touch("go")
	hold.wait(t, 30*time.Second)
}

// Every refusal is exit 2, says why, and leaves the ticket exactly where it was.
func TestE2ERetargetRefusals(t *testing.T) {
	h := newRig(t, "")
	h.setConfig(remoteConfig(h, ""))
	gitRepo(t, h)
	hold := h.holdSlot("local")
	// Submitted to run in place: no commit is recorded, so it can never be shipped.
	pinned := h.start("3", "--remote", "local", "--lane", "pinned", "--", "sh", "-c", "echo ran-in-place")
	h.waiting(1)
	pid := pidOf(pinned)
	if w := h.snapshot().Waiting[0]; w.Ship != "" {
		t.Fatalf("a ticket submitted to run in place records no commit to ship: %q", w.Ship)
	}

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"unknown machine", []string{pid, "--remote", "ghost"}, "ghost"},
		{"bad list", []string{pid, "--remote", "auto,box"}, "cannot be in a list"},
		{"no commit recorded", []string{pid, "--remote", "box"}, "no commit"},
		{"a list with a remote", []string{pid, "--remote", "local,box"}, "resubmit"},
		{"already running", []string{pidOf(hold), "--remote", "box"}, "already running"},
		{"no such ticket", []string{"999999", "--remote", "box"}, "no ticket"},
		{"no machine given", []string{pid, "--remote"}, "needs a value"},
		{"no --remote", []string{pid}, "usage: heavyq retarget"},
		{"two tickets", []string{pid, "123", "--remote", "local"}, "usage: heavyq retarget"},
	} {
		rc, out := h.run(append([]string{"retarget"}, tc.args...)...)
		if rc != ExitUsage || !strings.Contains(out, tc.want) {
			t.Errorf("%s: rc=%d, want %d and %q\n%s", tc.name, rc, ExitUsage, tc.want, out)
		}
	}
	if w := h.snapshot().Waiting; len(w) != 1 || w[0].Target != "local" {
		t.Fatalf("a refused retarget must not move the ticket: %+v", w)
	}

	h.touch("go")
	hold.wait(t, 30*time.Second)
	if rc := pinned.wait(t, 30*time.Second); rc != 0 || !strings.Contains(pinned.out.String(), "ran-in-place") {
		t.Fatalf("pinned rc=%d\n%s", rc, pinned.out)
	}
	if got := h.machineOfLane("pinned"); got != "local" {
		t.Fatalf("the refused ticket ran on %q, want local", got)
	}
	// It finished: there is nothing left to move.
	if rc, out := h.run("retarget", pid, "--remote", "local"); rc != ExitUsage || !strings.Contains(out, "no ticket") {
		t.Fatalf("finished ticket: rc=%d\n%s", rc, out)
	}
}

// A paused machine admits nothing new, but a ticket may still be queued for it (as with --remote): it waits
// there until the machine is resumed.
func TestE2ERetargetToAPausedMachineWaitsForResume(t *testing.T) {
	h := newRig(t, "")
	h.setConfig(remoteConfig(h, ""))
	repo := gitRepo(t, h)
	sha := gitOutput(t, h, repo, "rev-parse", "HEAD")
	hold := h.holdSlot("local")
	mover := h.start("3", "--remote", "local", "--ref", sha, "--lane", "mover", "--", "true")
	h.waiting(1)
	if rc, out := h.run("pause", "box"); rc != 0 {
		t.Fatalf("pause rc=%d\n%s", rc, out)
	}

	rc, out := h.run("retarget", pidOf(mover), "--remote", "box")
	if rc != 0 || !strings.Contains(out, "paused") || !strings.Contains(out, "heavyq resume box") {
		t.Fatalf("retarget rc=%d, want 0 and a note about the pause\n%s", rc, out)
	}
	h.until("the ticket moved to box", func() bool {
		w := h.snapshot().Waiting
		return len(w) == 1 && w[0].Target == "box"
	})
	time.Sleep(400 * time.Millisecond) // several polls: a paused machine admits nothing
	if len(h.snapshot().Waiting) != 1 || len(h.history()) != 0 {
		t.Fatalf("the ticket ran on a paused machine: %+v", h.history())
	}
	if rc, out := h.run("resume", "box"); rc != 0 {
		t.Fatalf("resume rc=%d\n%s", rc, out)
	}
	if rc := mover.wait(t, 30*time.Second); rc != 0 {
		t.Fatalf("mover rc=%d\n%s", rc, mover.out)
	}
	if got := h.machineOfLane("mover"); got != "box" {
		t.Fatalf("the ticket ran on %q, want box", got)
	}
	h.touch("go")
	hold.wait(t, 30*time.Second)
}

// The command only knows the ticket; the waiter knows its code. When the work tree moved past the commit the
// ticket pinned, local is not a machine it can use: the waiter says so and keeps its machines.
func TestE2ERetargetTheWaiterRefusesWhatItCannotHonour(t *testing.T) {
	h := newRig(t, "")
	h.setConfig(remoteConfig(h, ""))
	repo := gitRepo(t, h)
	pinnedSHA := gitOutput(t, h, repo, "rev-parse", "HEAD")
	h.edit(repo, "second\n")
	gitIn(t, h, repo, "commit", "-q", "-am", "second")
	hold := h.holdSlot("box")
	mover := h.start("3", "--remote", "box", "--ref", pinnedSHA, "--lane", "mover", "--", "sh", "-c", "cat marker.txt")
	h.waiting(1)

	if rc, out := h.run("retarget", pidOf(mover), "--remote", "local"); rc != 0 {
		t.Fatalf("the command cannot know: rc=%d\n%s", rc, out)
	}
	h.until("the waiter's refusal", func() bool { return strings.Contains(mover.out.String(), "retarget to local refused") })
	if w := h.snapshot().Waiting; len(w) != 1 || w[0].Target != "box" {
		t.Fatalf("the ticket must keep its machines: %+v", w)
	}
	h.touch("go")
	hold.wait(t, 30*time.Second)
	if rc := mover.wait(t, 30*time.Second); rc != 0 || !strings.Contains(mover.out.String(), "from-commit") {
		t.Fatalf("mover rc=%d\n%s", rc, mover.out)
	}
	if got := h.machineOfLane("mover"); got != "box" {
		t.Fatalf("the ticket ran on %q, want box", got)
	}
}
