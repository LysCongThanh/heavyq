// Package toolneed names the commands a run needs on the machine it is placed on ("tools"), so the scheduler can
// ask a remote whether they resolve before it sends code there (docs/remote.md, "Placement by tools").
//
// A tool is a plain command name looked up on PATH. Names come from `--needs-tool`, a gate's `needs_tools`, and
// from the command itself (FromArgv). They end up as arguments of a script run on another machine, so they are
// held to a strict shape: letters, digits and `._+-`, never starting with a dash, no path, no shell syntax.
package toolneed

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	// MaxTools bounds the tools of one run, so a command line sent to a remote stays small.
	MaxTools = 16
	// maxNameLen bounds one name; real commands are far shorter.
	maxNameLen = 64
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)

// ValidName reports whether s is a plain command name: nothing that is a path, an option or shell syntax.
func ValidName(s string) bool { return len(s) <= maxNameLen && nameRe.MatchString(s) }

// ParseList reads a comma-separated list of tool names ("go,node"). An empty element, an unsafe name or more than
// MaxTools names is an error; a name given twice counts once.
func ParseList(spec string) ([]string, error) {
	return CheckList(strings.Split(spec, ","))
}

// CheckList validates names the same way (a TOML array) and returns them without repeats, in order.
func CheckList(names []string) ([]string, error) {
	var out []string
	for _, n := range names {
		switch {
		case n == "":
			return nil, fmt.Errorf("empty tool name")
		case !ValidName(n):
			return nil, fmt.Errorf("tool %q must be a plain command name (letters, digits and . _ + -, at most %d characters, not starting with '-'): no path, no shell syntax", n, maxNameLen)
		}
		out = appendUnique(out, n)
	}
	if len(out) > MaxTools {
		return nil, fmt.Errorf("%d tools: at most %d", len(out), MaxTools)
	}
	return out, nil
}

// Merge adds extra (already valid names, for example from FromArgv) to base without repeats, keeping base first
// and stopping at MaxTools.
func Merge(base []string, extra ...string) []string {
	out := append([]string(nil), base...)
	for _, n := range extra {
		if len(out) >= MaxTools {
			break
		}
		out = appendUnique(out, n)
	}
	return out
}

func appendUnique(list []string, n string) []string {
	for _, have := range list {
		if have == n {
			return list
		}
	}
	return append(list, n)
}
