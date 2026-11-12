package cli

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/schedule"
)

// shipLabel is what the ticket records of the commit a remote run would ship,
// "repo@sha12", or "" when the run is pinned to this machine: --needs holds
// pool values here and --need-gh uses this machine's login, so neither can be
// shipped whatever commit was named. A run with no resolved repository and
// commit (--remote local on HEAD, an unclean tree) has nothing to ship either.
func shipLabel(pl *placement, o *runOptions) string {
	if pl.repo == "" || pl.sha == "" || len(o.Needs) > 0 || o.NeedGH {
		return ""
	}
	return fmt.Sprintf("%s@%.12s", filepath.Base(pl.repo), pl.sha)
}

// takeRetarget applies an operator's `heavyq retarget` to this waiting ticket
// and reports whether its machines changed. The request is consumed either
// way. A target this ticket cannot honour (see replan) is refused with a
// warning and the old machines stay: never guess and run elsewhere.
func (r *run) takeRetarget() bool {
	target, ok := controlBox().TakeRetarget(r.me.Name)
	if !ok || target == r.me.Target {
		return false
	}
	unlock, err := r.q.Mutex()
	if err != nil {
		fmt.Fprintf(r.stderr, "heavyq: warning: retarget to %s refused: %v\n", target, err)
		return false
	}
	defer unlock()
	np, err := r.replan(target)
	if err == nil {
		old := *r.me
		r.me.Target, r.me.Candidates, r.me.HeadSince = target, np.candidates, time.Time{}
		if err = r.q.Rewrite(r.me); err != nil {
			*r.me = old
		}
	}
	if err != nil {
		fmt.Fprintf(r.stderr, "heavyq: warning: retarget to %s refused: %v\n", target, err)
		return false
	}
	*r.pl = *np
	r.note("retargeted to %s by an operator", target)
	return true
}

// replan is the placement of this ticket for target: the same repository and
// commit, new machines. The ticket's own rules are the ones a submit applies
// (the shared CheckRetarget, then whether this work tree can serve local).
func (r *run) replan(target string) (*placement, error) {
	if err := schedule.CheckRetarget(r.cfg, r.me, target); err != nil {
		return nil, err
	}
	np := *r.pl
	np.target, np.defaultMode = target, false // an explicit target ships the recorded commit
	np.refreshLocal()
	if target == config.LocalName && np.localWhy != "" {
		return nil, fmt.Errorf("cannot run locally: %s", np.localWhy)
	}
	if np.candidates = np.machines(r.cfg); len(np.candidates) == 0 {
		return nil, fmt.Errorf("no machine is left in %q (local is not eligible: %s)", target, np.localWhy)
	}
	return &np, nil
}
