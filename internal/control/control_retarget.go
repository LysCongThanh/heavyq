package control

import (
	"errors"
	"os"
	"regexp"
	"strings"
)

// ErrBadTarget marks a refusal that blames the target value (a machine that is
// not configured, a malformed list), as opposed to the ticket. The dashboard
// answers 400 for it and 409 for a ticket that cannot move.
var ErrBadTarget = errors.New("bad target")

// targetRe is the shape of a --remote value: local, auto, a machine name or an
// ordered list "a,b". It is a shape check only; the machines are checked
// against the configuration by the caller, and again by the ticket's owner.
var targetRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.,-]{0,511}$`)

// RequestRetarget asks the owner of a waiting ticket to move to the machines
// of target (the value of --remote). A newer request replaces an older one.
func (m Mailbox) RequestRetarget(ticket, target string) error {
	if !ticketRe.MatchString(ticket) {
		return ErrBadName
	}
	if !targetRe.MatchString(target) {
		return ErrBadTarget
	}
	return m.put(key(ticket)+".retarget", target)
}

// TakeRetarget returns and consumes a pending retarget request for ticket.
func (m Mailbox) TakeRetarget(ticket string) (string, bool) {
	if !ticketRe.MatchString(ticket) {
		return "", false
	}
	name := m.path(key(ticket) + ".retarget")
	b, err := os.ReadFile(name)
	if err != nil {
		return "", false
	}
	_ = os.Remove(name)
	target := strings.TrimSpace(string(b))
	return target, targetRe.MatchString(target)
}
