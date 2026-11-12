package config

import (
	"regexp"
	"strings"
	"time"
)

func setDur(d *Duration, def time.Duration) {
	if d.Duration <= 0 {
		d.Duration = def
	}
}

var (
	// BaseRefPattern is the shape of a --base-ref ("remote/branch"); ".." is refused on top of it.
	BaseRefPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._/-]+$`)
	// SSHAliasPattern is a remote's ssh value: a plain host alias, options belong in ~/.ssh/config.
	SSHAliasPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._@-]*$`)
)

func validBaseRef(s string) bool {
	return BaseRefPattern.MatchString(s) && !strings.Contains(s, "..")
}

// ValidBaseRef reports whether s is an acceptable --base-ref value.
func ValidBaseRef(s string) bool { return validBaseRef(s) }
