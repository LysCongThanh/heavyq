package cli

import (
	"fmt"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/pools"
)

// reloadConfig makes a waiting ticket schedule with the config file as it is
// now, not as it was when the ticket was queued. An operator who adds a slot
// or raises a limit while tickets wait sees them start on their next poll, and
// status and why, which are fresh processes reading the same file, describe
// the decision the waiter actually makes (the ticket publishes the identity of
// its config so they can tell when it does not).
//
// A file that does not load, or that no longer fits the ticket (a machine it
// was queued for is gone, a pool it needs is gone or too small), changes
// nothing: the last good config stays, and the problem is reported once.
func (r *run) reloadConfig() {
	cfg, err := r.cfgWatch.Next()
	if err != nil {
		r.noteConfig(fmt.Sprintf("%v; keeping the last good config", err))
		return
	}
	if cfg == nil {
		return
	}
	set, why := r.fitsTicket(cfg)
	if why != "" {
		r.noteConfig(fmt.Sprintf("config %s changed but %s; keeping the last good config", cfg.Path, why))
		return
	}
	r.cfg, r.poolSet, r.cfgNote = cfg, set, ""
	r.probes.setTimeout(cfg.Queue.ProbeTimeout.Duration)
	r.me.Config, r.republish = cfg.Identity(), true
	if !r.out.mode.Terse() { // agent output is a budget: queued, running, digest
		fmt.Fprintf(r.stderr, "heavyq: config %s changed; this ticket schedules with it now\n", cfg.Path)
	}
}

// fitsTicket checks that cfg can still serve the ticket as it was queued and
// returns the pool set the run's needs refer to under cfg (nil without needs).
func (r *run) fitsTicket(cfg *config.Config) (*pools.Set, string) {
	for _, m := range r.me.Candidates {
		if _, ok := cfg.Machine(m); !ok {
			return nil, fmt.Sprintf("has no machine %q, which this ticket was queued for", m)
		}
	}
	if len(r.opts.Needs) == 0 {
		return nil, ""
	}
	set, err := poolSetFor(cfg, r.poolRepoDir())
	if err != nil {
		return nil, err.Error()
	}
	if err := set.Validate(r.opts.Needs); err != nil {
		return nil, "--needs: " + err.Error()
	}
	return set, ""
}

// noteConfig reports a config problem once (the same problem every poll is
// one problem). In agent mode it is not printed: status and why show that the
// ticket schedules with another config than theirs.
func (r *run) noteConfig(msg string) {
	if msg == r.cfgNote {
		return
	}
	r.cfgNote = msg
	if !r.out.mode.Terse() {
		fmt.Fprintln(r.stderr, "heavyq: warning:", msg)
	}
}
