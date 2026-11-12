package fleet

import (
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Ticket is one live ticket of a foreign queue, read from the name of its
// file: "<prio>-<20-digit unix nanoseconds>-<pid>-<lane>", with the suffix
// ".run" while it runs.
type Ticket struct {
	Prio    int
	Since   time.Time
	PID     int
	Lane    string
	Running bool
}

var foreignTicketName = regexp.MustCompile(`^([1-9])-([0-9]{20})-([0-9]+)-([A-Za-z0-9_.-]+?)(\.run)?$`)

// ParseTicketName reads a ticket file name; ok is false for any other file.
func ParseTicketName(name string) (Ticket, bool) {
	m := foreignTicketName.FindStringSubmatch(name)
	if m == nil {
		return Ticket{}, false
	}
	prio, _ := strconv.Atoi(m[1])
	ns, err := strconv.ParseInt(m[2], 10, 64)
	pid, err2 := strconv.Atoi(m[3])
	if err != nil || err2 != nil || pid < 1 {
		return Ticket{}, false
	}
	return Ticket{Prio: prio, Since: time.Unix(0, ns), PID: pid, Lane: m[4], Running: m[5] != ""}, true
}

// ReadTickets lists the live tickets of a tickets directory in file-name order
// (priority, then arrival). A ticket whose process is not alive is stale (the
// queue prunes those; heavyq never touches the directory): it is counted, not
// listed. A directory that cannot be read is an error.
func ReadTickets(dir string, alive func(pid int) bool) (live []Ticket, stale int, err error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, err
	}
	names := make([]string, 0, len(ents))
	for _, e := range ents {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	running := map[string]bool{}
	for _, n := range names {
		if strings.HasSuffix(n, ".run") {
			running[strings.TrimSuffix(n, ".run")] = true
		}
	}
	for _, n := range names {
		t, ok := ParseTicketName(n)
		if !ok || (!t.Running && running[n]) { // a claim in flight: the .run file is the ticket
			continue
		}
		if !alive(t.PID) {
			stale++
			continue
		}
		live = append(live, t)
	}
	return live, stale, nil
}

// pidAlive is the liveness check of a ticket owner on this machine.
func pidAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || err == syscall.EPERM
}
