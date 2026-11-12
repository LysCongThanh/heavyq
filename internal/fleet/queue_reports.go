package fleet

import (
	"sort"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/history"
	"github.com/LysCongThanh/heavyq/internal/queue"
)

// HeavyqInput is heavyq's own queue: the ledger records of the window (the
// caller reads them with a bounded tail) and the live queue directory.
type HeavyqInput struct {
	Runs     []history.Record
	Snapshot queue.Snapshot
}

// maxLongest is how many of the longest waits a queue lists.
const maxLongest = 5

// heavyqQueue builds the report of heavyq's own queue.
func heavyqQueue(in Input, since time.Time) Queue {
	q := Queue{Name: config.ForeignQueueName, Kind: "heavyq", ByMachine: []MachineStats{}}
	var runs []Run
	for _, r := range in.Heavyq.Runs {
		switch r.Result {
		case history.OutcomeGaveUp, history.OutcomeCancelled, history.OutcomeInterrupted:
			continue // never ran, or stopped on request: not a result
		}
		if r.End.Before(since) {
			continue
		}
		runs = append(runs, Run{End: r.End, Machine: r.Machine, Lane: r.Lane, Prio: r.Prio, Light: r.Light, WaitS: r.WaitSecs, RunS: r.RunSecs, Exit: r.Exit})
	}
	q.Stats = Summarize(runs, HeavyqInfra, in.Window)
	q.ByMachine = byMachine(runs, HeavyqInfra, in.Window)
	for _, t := range in.Heavyq.Snapshot.Running {
		q.Running = append(q.Running, Live{Lane: t.Lane, Prio: t.Prio, Machine: t.Machine, Slot: t.Slot, AgeS: age(in.Now, t.ClaimedAt)})
	}
	for _, t := range in.Heavyq.Snapshot.Waiting {
		q.Waiting = append(q.Waiting, Live{Lane: t.Lane, Prio: t.Prio, AgeS: age(in.Now, t.Since)})
	}
	finishLive(&q)
	return q
}

// foreignQueue reads a foreign queue: its history over the window and its live
// tickets. What cannot be read is said in Error and the rest is still shown.
func foreignQueue(in Input, f config.ForeignConfig, since time.Time) (Queue, []Ticket) {
	q := Queue{Name: f.Name, Kind: "foreign", ByMachine: []MachineStats{}}
	runs, err := ReadHistory(f.History, f.Columns, since)
	if err != nil {
		q.Error = "history: " + err.Error()
	}
	q.Stats = Summarize(runs, f.InfraExits, in.Window)
	q.ByMachine = byMachine(runs, f.InfraExits, in.Window)
	var live []Ticket
	if f.TicketsDir != "" {
		var terr error
		live, q.Stale, terr = ReadTickets(f.TicketsDir, in.alive())
		if terr != nil && q.Error == "" {
			q.Error = "tickets: " + terr.Error()
		}
	}
	for _, t := range live {
		l := Live{Lane: t.Lane, Prio: t.Prio, AgeS: age(in.Now, t.Since)}
		if t.Running {
			q.Running = append(q.Running, l)
		} else {
			q.Waiting = append(q.Waiting, l)
		}
	}
	finishLive(&q)
	return q, live
}

func age(now, since time.Time) float64 {
	if since.IsZero() || since.After(now) {
		return 0
	}
	return now.Sub(since).Seconds()
}

// finishLive makes the live lists non-nil, orders what is running by age and
// picks the longest waits.
func finishLive(q *Queue) {
	if q.Running == nil {
		q.Running = []Live{}
	}
	if q.Waiting == nil {
		q.Waiting = []Live{}
	}
	sort.SliceStable(q.Running, func(i, j int) bool { return q.Running[i].AgeS > q.Running[j].AgeS })
	longest := append([]Live{}, q.Waiting...)
	sort.SliceStable(longest, func(i, j int) bool { return longest[i].AgeS > longest[j].AgeS })
	q.LongestWaits = longest[:min(len(longest), maxLongest)]
}
