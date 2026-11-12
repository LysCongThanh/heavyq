package toolneed

import (
	"regexp"
	"strings"
)

// What a command needs, as far as it can be read without running it. Only what is obvious is read: the command
// word itself, through the wrappers `env ...`, `sh -c '...'` and `bash -c '...'` and a leading `cd DIR &&`. A
// script file (`bash ci.sh`) hides its tools: declare those with --needs-tool. On any doubt nothing is returned,
// because a tool placement guesses wrong skips a machine that could have run the command.

var (
	// assignRe is a leading NAME=value of a shell command, with an unquoted, plain value.
	assignRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=[A-Za-z0-9_./:@%+,=-]*$`)
	// dirRe is the directory of a `cd DIR &&` prefix.
	dirRe = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
	// letterFlagRe is a short shell option cluster such as -c, -e, -lc.
	letterFlagRe = regexp.MustCompile(`^[-+][A-Za-z]+$`)
)

// shells that take `-c SCRIPT`. sh and bash are never reported when they only run a file: the remote job script
// is bash itself and needs sh, so every remote has them.
var shells = map[string]bool{"sh": true, "bash": true, "dash": true, "zsh": true, "ksh": true}

// reserved words open a compound command: the first word is syntax, not a program.
var reserved = map[string]bool{
	"if": true, "then": true, "else": true, "elif": true, "fi": true, "for": true, "while": true, "until": true,
	"do": true, "done": true, "case": true, "esac": true, "function": true, "select": true, "time": true, "coproc": true,
}

// maxWrapperDepth bounds `env env sh -c 'env ...'`.
const maxWrapperDepth = 4

// FromArgv returns the tools the command argv needs: its command word, after `env` and `sh -c`/`bash -c`
// wrappers. A path (./x, /usr/bin/x, node_modules/.bin/x) is not a PATH lookup and yields nothing.
func FromArgv(argv []string) []string {
	for depth := 0; depth < maxWrapperDepth && len(argv) > 0; depth++ {
		name := argv[0]
		switch {
		case !ValidName(name) || reserved[name]:
			return nil
		case name == "env":
			if argv = skipEnv(argv[1:]); argv == nil {
				return nil
			}
		case shells[name]:
			script, ok := shellScript(argv[1:])
			if ok {
				return FromScript(script)
			}
			if name == "sh" || name == "bash" {
				return nil
			}
			return []string{name}
		default:
			return []string{name}
		}
	}
	return nil
}

// FromScript returns the tool of a shell script (the argument of `sh -c`): the first command word, after
// NAME=value assignments and `cd DIR &&` prefixes. Anything with quoting or other syntax at that point yields
// nothing, because the words are split on blanks only.
func FromScript(script string) []string {
	words := strings.Fields(script)
	i := 0
	for i < len(words) {
		switch {
		case assignRe.MatchString(words[i]):
			i++
		case words[i] == "cd" && i+2 < len(words) && dirRe.MatchString(words[i+1]) && words[i+2] == "&&":
			i += 3
		default:
			return FromArgv(words[i:])
		}
	}
	return nil
}

// skipEnv drops the options and NAME=value words of `env`, returning the command that follows (nil: none, or an
// option this does not know).
func skipEnv(args []string) []string {
	for i, a := range args {
		switch {
		case a == "-i" || a == "-":
		case assignRe.MatchString(a):
		case strings.HasPrefix(a, "-"):
			return nil
		default:
			return args[i:]
		}
	}
	return nil
}

// shellScript finds the SCRIPT of `sh [-e] [-o name] -c SCRIPT ...`. false means the shell was given something
// else (a file, or an option this does not know).
func shellScript(args []string) (string, bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-o" || a == "+o":
			i++ // the option name
		case letterFlagRe.MatchString(a):
			if strings.Contains(a, "c") {
				if i+1 < len(args) {
					return args[i+1], true
				}
				return "", false
			}
		default:
			return "", false
		}
	}
	return "", false
}
