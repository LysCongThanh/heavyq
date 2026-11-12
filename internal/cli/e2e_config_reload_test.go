package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// reloadConfig is a config with the given legacy lock files as the heavy slots
// and the given load ratio; the resource gate is on.
func reloadConfig(ratio string, locks ...string) string {
	quoted := make([]string, len(locks))
	for i, l := range locks {
		quoted[i] = `"` + l + `"`
	}
	return "[queue]\npoll = \"50ms\"\n[local]\nlegacy_lock_files = [" + strings.Join(quoted, ", ") + "]\n" +
		"light_slots = 1\njob_mb = 1\nlight_mb = 1\nmax_load_ratio = " + ratio + "\n"
}

// A ticket that waits while the operator edits config.toml schedules with the
// edited file from its next poll on: a second heavy slot and a higher load
// limit let it start although the first slot is still held. A file that does
// not load is reported once and changes nothing. Then the queue behind it moves.
func TestE2EWaitingTicketPicksUpEditedConfig(t *testing.T) {
	dir := realTempDir(t)
	first, second := filepath.Join(dir, "slot-a.lock"), filepath.Join(dir, "slot-b.lock")
	h := newRig(t, reloadConfig("0.75", first))
	h.fakeMetrics(busyReading) // load 9 on 8 cores: over 0.75 x 8, under 1.875 x 8
	holder := newExternal(t, h, "flock", first, "sh", "-c", h.gateFile("go"))
	h.until("flock(1) holds the first slot", func() bool { return isLocked(first) })

	waiter := h.start("1", "--lane", "edited", "--max-wait", "15s", "--", "true")
	h.waiting(1)
	h.setConfig(reloadConfig("-1", first, second)) // max_load_ratio out of range: does not load
	time.Sleep(400 * time.Millisecond)             // several polls
	if s := h.snapshot(); len(s.Waiting) != 1 || len(s.Running) != 0 {
		t.Fatalf("a config that does not load must change nothing: %+v\n%s", s, waiter.out)
	}
	h.setConfig(reloadConfig("1.875", first, second))
	if rc := waiter.wait(t, 30*time.Second); rc != 0 || !strings.Contains(waiter.out.String(), "local/slot-b") {
		t.Fatalf("the waiting ticket must start on the slot the edit added: rc=%d\n%s", rc, waiter.out)
	}
	if n := strings.Count(waiter.out.String(), "keeping the last good config"); n != 1 {
		t.Fatalf("the config that does not load must be reported once, got %d:\n%s", n, waiter.out)
	}
	if rc, out := h.run("1", "--lane", "probe", "--max-wait", "15s", "--", "true"); rc != 0 {
		t.Fatalf("a later ticket must not wait behind a stale head: rc=%d\n%s", rc, out)
	}
	h.touch("go")
	holder.wait(t, 20*time.Second)
}

// status and why decide with their own config. When the waiting ticket's
// heavyq schedules with another one, they must not promise that it "starts on
// the next poll": it cannot.
func TestE2EWhyNeverPromisesAStartTheWaiterCannotMake(t *testing.T) {
	h := newRig(t, baseConfig) // 1 heavy slot
	wider := filepath.Join(h.root, "two-slots.toml")
	if err := os.WriteFile(wider, []byte(strings.Replace(baseConfig, "heavy_slots = 1", "heavy_slots = 2", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	hold := h.start("4", "--lane", "holder", "--", "sh", "-c", h.gateFile("go"))
	h.running(1)
	waiter := h.start("3", "--lane", "narrow", "--", "true")
	h.waiting(1)

	rc, out := h.run("--config", wider, "why", "narrow")
	if rc != 0 || strings.Contains(out, "starts on the next poll") || !strings.Contains(out, "local: free under this config") {
		t.Fatalf("why narrow (rc=%d) must say the waiter schedules with another config:\n%s", rc, out)
	}
	rc, out = h.run("--config", wider, "why")
	if rc != 0 || strings.Contains(out, "starts on the next poll") {
		t.Fatalf("the story (rc=%d) must not promise a start:\n%s", rc, out)
	}
	rc, out = h.run("--config", wider, "status")
	if rc != 0 || strings.Contains(out, "on its next poll") || strings.Contains(out, "starts on the next poll") {
		t.Fatalf("status (rc=%d) must not promise a start:\n%s", rc, out)
	}
	if rc, out := h.run("why", "narrow"); rc != 0 || !strings.Contains(out, "local: all heavy slots busy") {
		t.Fatalf("with the waiter's own config the reason is the busy slot (rc=%d):\n%s", rc, out)
	}
	if s := h.snapshot(); len(s.Waiting) != 1 {
		t.Fatalf("the waiter must still wait: %+v", s)
	}
	h.touch("go")
	for _, p := range []*proc{hold, waiter} {
		if rc := p.wait(t, 30*time.Second); rc != 0 {
			t.Fatalf("rc=%d\n%s", rc, p.out)
		}
	}
}
