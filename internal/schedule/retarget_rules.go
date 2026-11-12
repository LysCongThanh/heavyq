package schedule

import (
	"fmt"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/control"
	"github.com/LysCongThanh/heavyq/internal/queue"
)

// targetError is a refusal that blames the target value, not the ticket
// (errors.Is(err, control.ErrBadTarget)); its text is the cause alone.
type targetError struct{ error }

func (targetError) Is(target error) bool { return target == control.ErrBadTarget }

// CheckRetarget says whether the ticket t may be moved to target, a --remote
// value (local, auto, a machine, or an ordered list a,b). It returns nil or a
// refusal that names the way out. It judges what the ticket records; the
// ticket's own process re-checks what only it knows (its work tree) when it
// picks the request up.
//
// The rules: only a waiting ticket moves; the target must name configured
// machines; and a target that may run the command anywhere but here needs a
// recorded commit to ship, because a remote run is an exact committed tree
// and a ticket submitted to run in place has none. Moving a ticket to a paused
// machine is allowed, as submitting to one is: it waits for `heavyq resume`.
func CheckRetarget(cfg *config.Config, t *queue.Ticket, target string) error {
	if t.Running {
		return fmt.Errorf("lane %s (pid %d) is already running; only a waiting ticket can be retargeted (cancel it and submit it again to run elsewhere)",
			t.Lane, t.Pid)
	}
	if target == "" {
		return targetError{fmt.Errorf("--remote needs a value: local, auto, a machine name or a list a,b")}
	}
	if err := cfg.CheckRemoteTarget(target); err != nil {
		return targetError{fmt.Errorf("--remote: %w", err)}
	}
	if target != config.LocalName && t.Ship == "" {
		return fmt.Errorf("lane %s (pid %d) has no commit recorded, so it cannot be shipped to %q: it was submitted to run in place on this machine "+
			"(--remote local, uncommitted changes, --needs or --need-gh); resubmit it from a clean repository with: heavyq %d --remote %s -- <command>",
			t.Lane, t.Pid, target, t.Prio, target)
	}
	return nil
}
