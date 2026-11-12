package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A ticket that waits must follow the config file as it is now, not as it was
// when the ticket was submitted: `status` and `why` are fresh processes that
// read the file again, so a waiter that did not would be promised a start it
// cannot make, and every later ticket would queue behind it.

// editConfig replaces the rig's config file the way an editor does (write a
// sibling, rename over it), so the file is never seen half written.
func (h *rig) editConfig(content string) {
	h.t.Helper()
	path := filepath.Join(h.root, "config.toml")
	tmp := path + ".new"
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		h.t.Fatal(err)
	}
}

// slotConfig is a config with the given legacy lock files as the heavy slots.
func slotConfig(files ...string) string {
	quoted := make([]string, len(files))
	for i, f := range files {
		quoted[i] = `"` + f + `"`
	}
	return baseConfig + "legacy_lock_files = [" + strings.Join(quoted, ", ") + "]\n"
}

func TestWaiterPicksUpASlotAddedToTheConfig(t *testing.T) {
	h := newRig(t, "")
	a, b := filepath.Join(h.root, "slot-a.lock"), filepath.Join(h.root, "slot-b.lock")
	h.editConfig(slotConfig(a))
	hold := h.start("4", "--lane", "holder", "--", "sh", "-c", h.gateFile("go"))
	h.running(1)
	waiter := h.start("1", "--lane", "waiter", "--", "true")
	h.waiting(1)

	h.editConfig(slotConfig(a, b)) // a second heavy slot, free: nothing blocks the waiter now
	if rc := waiter.wait(t, 8*time.Second); rc != 0 {
		t.Fatalf("waiter rc=%d; output:\n%s", rc, waiter.out)
	}
	if got := len(h.snapshot().Running); got != 1 {
		t.Fatalf("the holder must still run beside the finished waiter: %d running", got)
	}
	h.touch("go")
	hold.wait(t, 30*time.Second)
}

func TestWaiterPicksUpARaisedLoadLimit(t *testing.T) {
	const gated = "[queue]\npoll = \"50ms\"\nforce_after = \"1h\"\n[local]\nheavy_slots = 2\nlight_slots = 1\njob_mb = 1\nlight_mb = 1\n"
	h := newRig(t, gated+"max_load_ratio = 0.5\n")
	h.fakeMetrics(busyReading) // load 9 on 8 cores: over 0.5 x 8 = 4, under 1.875 x 8 = 15
	// An idle machine always admits, so something must run: the waiter has a free slot but is held by the load.
	hold := h.start("4", "--lane", "holder", "--", "sh", "-c", h.gateFile("go"))
	h.running(1)
	waiter := h.start("1", "--lane", "waiter", "--", "true")
	h.waiting(1)
	h.until("the waiter to be blocked by the load limit", func() bool {
		_, out := h.run("why", "waiter")
		return strings.Contains(out, "load")
	})

	h.editConfig(gated + "max_load_ratio = 1.875\n")
	if rc := waiter.wait(t, 8*time.Second); rc != 0 {
		t.Fatalf("waiter rc=%d; output:\n%s", rc, waiter.out)
	}
	h.touch("go")
	hold.wait(t, 30*time.Second)
}

func TestWaiterKeepsTheLastGoodConfigAndReportsABrokenEditOnce(t *testing.T) {
	h := newRig(t, "")
	a, b := filepath.Join(h.root, "slot-a.lock"), filepath.Join(h.root, "slot-b.lock")
	h.editConfig(slotConfig(a))
	hold := h.start("4", "--lane", "holder", "--", "sh", "-c", h.gateFile("go"))
	h.running(1)
	waiter := h.start("1", "--lane", "waiter", "--", "true")
	h.waiting(1)

	h.editConfig("[local\nheavy_slots = \n") // does not parse
	h.until("the broken edit to be reported", func() bool { return strings.Contains(waiter.out.String(), "last good config") })
	time.Sleep(500 * time.Millisecond) // ten polls: still once
	if n := strings.Count(waiter.out.String(), "last good config"); n != 1 {
		t.Fatalf("the broken edit was reported %d times, want once:\n%s", n, waiter.out)
	}
	h.editConfig(slotConfig(a, b))
	if rc := waiter.wait(t, 8*time.Second); rc != 0 {
		t.Fatalf("waiter rc=%d; output:\n%s", rc, waiter.out)
	}
	h.touch("go")
	hold.wait(t, 30*time.Second)
}
