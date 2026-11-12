package fleet

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseTicketName(t *testing.T) {
	tk, ok := ParseTicketName("1-01794444784397522414-2309579-chot-cc-custom-fields.run")
	if !ok {
		t.Fatal("a running ticket was refused")
	}
	if tk.Prio != 1 || tk.PID != 2309579 || tk.Lane != "chot-cc-custom-fields" || !tk.Running ||
		tk.Since.UnixNano() != 1794444784397522414 {
		t.Fatalf("ticket = %+v", tk)
	}
	tk, ok = ParseTicketName("3-01794462415778739244-1812903-watchdog-canh-bao-ca-cu")
	if !ok || tk.Running || tk.Lane != "watchdog-canh-bao-ca-cu" || tk.Prio != 3 {
		t.Fatalf("waiting ticket = %+v ok=%v", tk, ok)
	}
	for _, bad := range []string{"", "history.tsv", "x-01794462415778739244-1-lane", "3-1794462415-1-lane", "3-01794462415778739244-x-lane", "3-01794462415778739244-5-", "0-01794462415778739244-5-lane"} {
		if _, ok := ParseTicketName(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestReadTicketsListsLiveAndCountsStale(t *testing.T) {
	dir := t.TempDir()
	mk := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mk("1-01794444784397522414-100-run-lane.run")
	mk("3-01794462415778739244-200-wait-lane")
	mk("3-01794462415778739245-300-dead-lane") // its process is gone
	mk("history.tsv")
	mk("notes.txt")
	if err := os.Mkdir(filepath.Join(dir, "slots"), 0o700); err != nil {
		t.Fatal(err)
	}
	live, stale, err := ReadTickets(dir, func(pid int) bool { return pid != 300 })
	if err != nil {
		t.Fatal(err)
	}
	if stale != 1 || len(live) != 2 {
		t.Fatalf("live %+v stale %d", live, stale)
	}
	if live[0].Lane != "run-lane" || !live[0].Running || live[1].Lane != "wait-lane" || live[1].Running {
		t.Fatalf("order or state wrong: %+v", live)
	}
	if live[0].Since.After(time.Now()) {
		t.Fatal("since is the nanosecond stamp of the name")
	}
}

func TestReadTicketsMissingDirIsAnError(t *testing.T) {
	if _, _, err := ReadTickets(filepath.Join(t.TempDir(), "gone"), func(int) bool { return true }); err == nil {
		t.Fatal("a tickets dir that cannot be read must be reported")
	}
}
