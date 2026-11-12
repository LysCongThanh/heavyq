package fleet

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
)

func tsvLine(end int64, machine, lane string, prio, light int, wait, run float64, exit int) string {
	return fmt.Sprintf("%d\t%s\t%s\t%d\t%d\t%v\t%v\t%d\n", end, machine, lane, prio, light, wait, run, exit)
}

func TestParseHistoryLineDefaultLayout(t *testing.T) {
	r, ok := ParseHistoryLine("1794274471\tbox\tapp-wt-fix\t3\t1\t12\t146\t1", config.DefaultForeignColumns)
	if !ok {
		t.Fatal("a line of the documented layout was refused")
	}
	if r.End.Unix() != 1794274471 || r.Machine != "box" || r.Lane != "app-wt-fix" || r.Prio != 3 || !r.Light ||
		r.WaitS != 12 || r.RunS != 146 || r.Exit != 1 {
		t.Fatalf("parsed = %+v", r)
	}
}

func TestParseHistoryLineRefusesWhatItCannotTrust(t *testing.T) {
	cols := config.DefaultForeignColumns
	for name, line := range map[string]string{
		"too few columns":   "1794274471\tbox\tlane\t3\t1\t0\t5",
		"extra column":      "1794274471\tbox\tlane\t3\t1\t0\t5\t0\textra",
		"bad epoch":         "yesterday\tbox\tlane\t3\t1\t0\t5\t0",
		"bad exit":          "1794274471\tbox\tlane\t3\t1\t0\t5\tx",
		"negative run":      "1794274471\tbox\tlane\t3\t1\t0\t-5\t0",
		"nan run":           "1794274471\tbox\tlane\t3\t1\t0\tNaN\t0",
		"empty":             "",
		"epoch in the 1900": "1\tbox\tlane\t3\t1\t0\t5\t0",
	} {
		if _, ok := ParseHistoryLine(line, cols); ok {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestParseHistoryLineCustomColumns(t *testing.T) {
	r, ok := ParseHistoryLine("1794274471\tignored\tlane-a\t42\t7", []string{"end_epoch", "_", "lane", "run_s", "exit"})
	if !ok || r.Lane != "lane-a" || r.RunS != 42 || r.Exit != 7 || r.Machine != "" {
		t.Fatalf("parsed = %+v ok=%v", r, ok)
	}
}

// A real file on disk, bigger than the read chunk, with the window starting in
// the middle: only the newer lines come back, in file order, and a torn or
// garbage line is skipped without failing the read.
func TestReadHistoryIsBoundedByTheWindow(t *testing.T) {
	old := tailChunk
	tailChunk = 97 // chunk edges fall inside lines
	t.Cleanup(func() { tailChunk = old })

	now := time.Unix(1_800_000_000, 0)
	var b strings.Builder
	for i := 0; i < 400; i++ { // one run every 10 min, ~66 h
		end := now.Add(-time.Duration(400-i) * 10 * time.Minute).Unix()
		b.WriteString(tsvLine(end, "box", fmt.Sprintf("lane-%d", i), 3, 0, 5, 60, i%2))
		if i == 350 {
			b.WriteString("not a history line\n")
		}
	}
	b.WriteString("1799999999\tbox\ttorn") // no newline: a write in flight
	path := filepath.Join(t.TempDir(), "history.tsv")
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	runs, err := ReadHistory(path, config.DefaultForeignColumns, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 144 { // 24 h of 10-minute runs
		t.Fatalf("got %d runs, want 144", len(runs))
	}
	if runs[0].Lane != "lane-256" || runs[len(runs)-1].Lane != "lane-399" {
		t.Fatalf("first %q last %q: not in file order", runs[0].Lane, runs[len(runs)-1].Lane)
	}
	for _, r := range runs {
		if r.End.Before(now.Add(-24 * time.Hour)) {
			t.Fatalf("a run outside the window came back: %+v", r)
		}
	}
}

func TestReadHistoryMissingFileIsAnError(t *testing.T) {
	if _, err := ReadHistory(filepath.Join(t.TempDir(), "nope.tsv"), config.DefaultForeignColumns, time.Now().Add(-time.Hour)); err == nil {
		t.Fatal("a history that cannot be read must be reported, not shown as an idle queue")
	}
}
