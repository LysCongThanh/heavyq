package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/control"
	"github.com/LysCongThanh/heavyq/internal/schedule"
)

const retargetUsage = "usage: heavyq retarget <ticket|pid> --remote WHERE   (WHERE: local, auto, a machine, or a list a,b)"

// retargetCommand implements `heavyq retarget <ticket|pid> --remote WHERE`: a
// waiting ticket may use other machines from its next poll on, without being
// cancelled and submitted again. It keeps its place in the queue.
//
// Every refusal is exit 2 and leaves the ticket as it was: see
// schedule.CheckRetarget. The ticket's own process re-plans with the new list
// and refuses, on its stderr, what only it can judge (its work tree).
func retargetCommand(cfg *config.Config, args []string, w, stderr io.Writer) int {
	ref, target, err := parseRetargetArgs(args)
	if err != nil {
		fmt.Fprintln(stderr, "heavyq:", err)
		fmt.Fprintln(stderr, retargetUsage)
		return ExitUsage
	}
	t, err := findTicket(ref)
	if err != nil {
		fmt.Fprintln(stderr, "heavyq:", err)
		return ExitUsage
	}
	if err := schedule.CheckRetarget(cfg, t, target); err != nil {
		fmt.Fprintln(stderr, "heavyq:", err)
		return ExitUsage
	}
	if err := controlBox().RequestRetarget(t.Name, target); err != nil {
		fmt.Fprintln(stderr, "heavyq:", err)
		return 1
	}
	fmt.Fprintf(w, "lane %s (pid %d) moves from %s to %s on its next poll\n", t.Lane, t.Pid, t.Target, target)
	if note := retargetPauseNote(cfg, controlBox(), target); note != "" {
		fmt.Fprintln(w, note)
	}
	return 0
}

// parseRetargetArgs reads one ticket (id or pid) and --remote WHERE (or
// --remote=WHERE), in either order.
func parseRetargetArgs(args []string) (ref, target string, err error) {
	for i := 0; i < len(args); i++ {
		name, val, hasVal := strings.Cut(args[i], "=")
		switch {
		case name == "--remote":
			if target != "" {
				return "", "", fmt.Errorf("--remote given twice")
			}
			if hasVal {
				target = val
			} else if i+1 < len(args) {
				i++
				target = args[i]
			}
			if target == "" {
				return "", "", fmt.Errorf("--remote needs a value")
			}
		case strings.HasPrefix(args[i], "-"):
			return "", "", fmt.Errorf("unknown flag %q", args[i])
		case ref != "":
			return "", "", fmt.Errorf("one ticket at a time (got %q and %q)", ref, args[i])
		default:
			ref = args[i]
		}
	}
	if ref == "" || target == "" {
		return "", "", fmt.Errorf("a ticket and --remote are both needed")
	}
	return ref, target, nil
}

// retargetPauseNote says when the new target holds paused machines. A pause stops
// admissions only: the ticket may be queued for such a machine (as `--remote`
// allows) and waits there, or is passed over in a list, until `heavyq resume`.
func retargetPauseNote(cfg *config.Config, box control.Mailbox, target string) string {
	machines := (&placement{target: target}).machines(cfg)
	var paused []string
	for _, m := range machines {
		if box.Paused(m) {
			paused = append(paused, m)
		}
	}
	switch {
	case len(paused) == 0:
		return ""
	case len(paused) == len(machines):
		return fmt.Sprintf("note: %s paused, so nothing is admitted there: the ticket waits until `heavyq resume %s`",
			pausedNames(paused), paused[0])
	}
	return fmt.Sprintf("note: %s paused: the ticket is passed over there until `heavyq resume %s`", pausedNames(paused), paused[0])
}

func pausedNames(paused []string) string {
	if len(paused) == 1 {
		return paused[0] + " is"
	}
	return strings.Join(paused, ", ") + " are"
}
