package fleet

import (
	"bytes"
	"errors"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

// tailChunk is how much of a history is read per step backwards (a variable
// so tests make chunk edges fall inside lines).
var tailChunk int64 = 64 * 1024

const (
	// maxHistoryBytes caps what one report reads of a history, whatever the window.
	maxHistoryBytes = 64 << 20
	// maxHistoryLine drops a line longer than this: it is not a history line.
	maxHistoryLine = 4096
	// clockSkew is how far out of order the lines of a history may be (several
	// machines append when their runs end); the backward read goes on this long
	// past the window before it stops.
	clockSkew = time.Hour
	// minEpoch rejects a timestamp that cannot be a real end time (2001-09-09).
	minEpoch = 1_000_000_000
)

// ParseHistoryLine reads one line of a TSV history whose columns are cols
// (config.ForeignColumns names, "_" skips one). ok is false for a line that
// does not have exactly those columns or whose numbers do not parse: such a
// line is skipped, never guessed at.
func ParseHistoryLine(line string, cols []string) (Run, bool) {
	line = strings.TrimRight(line, "\r\n")
	f := strings.Split(line, "\t")
	if len(f) != len(cols) {
		return Run{}, false
	}
	var r Run
	var haveEnd, haveRun, haveExit bool
	for i, col := range cols {
		v := strings.TrimSpace(f[i])
		var err error
		switch col {
		case "end_epoch":
			var n int64
			if n, err = strconv.ParseInt(v, 10, 64); err == nil && n >= minEpoch {
				r.End, haveEnd = time.Unix(n, 0), true
			} else {
				return Run{}, false
			}
		case "machine":
			r.Machine = v
		case "lane":
			r.Lane = v
		case "prio":
			r.Prio, err = strconv.Atoi(v)
		case "light":
			r.Light = v == "1" || v == "true"
		case "wait_s":
			r.WaitS, err = seconds(v)
		case "run_s":
			r.RunS, err = seconds(v)
			haveRun = err == nil
		case "exit":
			r.Exit, err = strconv.Atoi(v)
			haveExit = err == nil
		}
		if err != nil {
			return Run{}, false
		}
	}
	return r, haveEnd && haveRun && haveExit
}

func seconds(v string) (float64, error) {
	f, err := strconv.ParseFloat(v, 64)
	if err == nil && (math.IsNaN(f) || math.IsInf(f, 0) || f < 0) {
		return 0, errors.New("not a duration")
	}
	return f, err
}

// ReadHistory returns the runs of a TSV history that ended at or after since,
// oldest first. It reads the file backwards from its end and stops at the
// first line older than the window (plus clockSkew), so its cost follows the
// window, not the size of the history, and never exceeds maxHistoryBytes.
// Unparseable lines are skipped; a missing or unreadable file is an error.
func ReadHistory(path string, cols []string, since time.Time) ([]Run, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var rev []Run
	err = eachLineBackwards(f, st.Size(), func(line []byte) bool {
		r, ok := ParseHistoryLine(string(line), cols)
		if !ok {
			return true
		}
		if r.End.Before(since.Add(-clockSkew)) {
			return false
		}
		if !r.End.Before(since) {
			rev = append(rev, r)
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev, nil
}

// eachLineBackwards calls fn for the lines of f, newest (last) first, until fn
// returns false, the start of the file, or maxHistoryBytes were read. A last
// line without a line ending is a write in flight: it is passed on like any
// other and the parser decides.
func eachLineBackwards(f io.ReaderAt, size int64, fn func(line []byte) bool) error {
	var carry []byte // the start of a line whose beginning is in an earlier chunk
	pos := size
	var read int64
	for pos > 0 && read < maxHistoryBytes {
		n := min(tailChunk, pos)
		pos -= n
		buf := make([]byte, n, int(n)+len(carry))
		if _, err := f.ReadAt(buf, pos); err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		read += n
		buf = append(buf, carry...)
		for {
			i := bytes.LastIndexByte(buf, '\n')
			if i < 0 {
				break
			}
			if line := buf[i+1:]; len(line) > 0 && len(line) <= maxHistoryLine && !fn(line) {
				return nil
			}
			buf = buf[:i]
		}
		if len(buf) > maxHistoryLine*2 {
			buf = nil // a line that long is garbage; stop it growing without bound
		}
		carry = append([]byte(nil), buf...)
	}
	if pos == 0 && len(carry) > 0 && len(carry) <= maxHistoryLine {
		fn(carry)
	}
	return nil
}
