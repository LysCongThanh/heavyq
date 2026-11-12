package toolneed

import (
	"reflect"
	"testing"
)

func TestFromArgvReadsTheCommandWordThroughObviousWrappers(t *testing.T) {
	for _, c := range []struct {
		name string
		argv []string
		want []string
	}{
		{"plain", []string{"npx", "tsc", "--noEmit"}, []string{"npx"}},
		{"env assignments", []string{"env", "CI=1", "FOO=bar", "go", "test"}, []string{"go"}},
		{"env -i", []string{"env", "-i", "node", "x.js"}, []string{"node"}},
		{"sh -c", []string{"sh", "-c", "npm test"}, []string{"npm"}},
		{"bash -c with assignment", []string{"bash", "-c", "CI=1 pnpm test"}, []string{"pnpm"}},
		{"bash -lc", []string{"bash", "-lc", "cargo build --release"}, []string{"cargo"}},
		{"bash -o pipefail -c", []string{"bash", "-o", "pipefail", "-c", "go vet ./..."}, []string{"go"}},
		{"sh -e -c", []string{"sh", "-e", "-c", "make all"}, []string{"make"}},
		{"cd prefix", []string{"sh", "-c", "cd web && npm test"}, []string{"npm"}},
		{"two cd prefixes", []string{"sh", "-c", "cd a && cd b/c && yarn build"}, []string{"yarn"}},
		{"first command only", []string{"sh", "-c", "echo start; hq-nosuch"}, []string{"echo"}},
		{"and list", []string{"sh", "-c", "npm ci && npm test"}, []string{"npm"}},
		{"env then shell", []string{"env", "A=1", "sh", "-c", "go test ./..."}, []string{"go"}},
		{"zsh script file", []string{"zsh", "run.zsh"}, []string{"zsh"}},
		{"dash -c", []string{"dash", "-c", "ls"}, []string{"ls"}},
	} {
		if got := FromArgv(c.argv); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: FromArgv(%q) = %v, want %v", c.name, c.argv, got, c.want)
		}
	}
}

func TestFromArgvSaysNothingOnDoubt(t *testing.T) {
	for _, c := range []struct {
		name string
		argv []string
	}{
		{"empty", nil},
		{"relative path", []string{"./gradlew", "test"}},
		{"nested path", []string{"node_modules/.bin/tsc"}},
		{"absolute path", []string{"/usr/bin/env", "go"}},
		{"bash script file", []string{"bash", "scripts/ci.sh"}},
		{"sh script file", []string{"sh", "ci.sh"}},
		{"sh without -c script", []string{"sh", "-c"}},
		{"env without command", []string{"env", "A=1"}},
		{"env with an option it does not know", []string{"env", "-u", "A", "go"}},
		{"quoted script word", []string{"sh", "-c", `"npm" test`}},
		{"subshell", []string{"sh", "-c", "(cd x && npm test)"}},
		{"command substitution", []string{"sh", "-c", "$(which node) x.js"}},
		{"variable command", []string{"sh", "-c", "$TOOL --version"}},
		{"quoted assignment", []string{"sh", "-c", `A="b c" npm test`}},
		{"function definition", []string{"sh", "-c", "f() { npm test; }; f"}},
		{"keyword", []string{"sh", "-c", "if true; then npm test; fi"}},
		{"cd without &&", []string{"sh", "-c", "cd; npm"}},
		{"redirect first", []string{"sh", "-c", ">out echo hi"}},
		{"shell option cluster without -c", []string{"bash", "-e"}},
		{"unsafe argv0", []string{"-rf"}},
		{"only assignments", []string{"sh", "-c", "A=1 B=2"}},
		{"reserved first word", []string{"time", "make"}},
	} {
		if got := FromArgv(c.argv); got != nil {
			t.Errorf("%s: FromArgv(%q) = %v, want nothing", c.name, c.argv, got)
		}
	}
}

func TestFromArgvBoundsWrapperNesting(t *testing.T) {
	if got := FromArgv([]string{"env", "env", "env", "env", "env", "go"}); got != nil {
		t.Fatalf("deeply nested wrappers are not followed: %v", got)
	}
}

func TestFromScriptReadsAGateCommandString(t *testing.T) {
	for script, want := range map[string][]string{
		"npm test":                         {"npm"},
		"cd web && npm run lint":           {"npm"},
		"hq-sentinel-tool && echo fine":    {"hq-sentinel-tool"},
		"go test ./... | tail -5":          {"go"},
		"bash scripts/ci.sh":               nil,
		"":                                 nil,
		"   ":                              nil,
		"FOO=1 BAR=2 python3 -m pytest -q": {"python3"},
	} {
		if got := FromScript(script); !reflect.DeepEqual(got, want) {
			t.Errorf("FromScript(%q) = %v, want %v", script, got, want)
		}
	}
}

func TestEveryImpliedToolIsAValidName(t *testing.T) {
	for _, argv := range [][]string{{"go", "test"}, {"sh", "-c", "npm test"}, {"env", "A=1", "node"}, {"zsh", "x"}} {
		for _, n := range FromArgv(argv) {
			if !ValidName(n) {
				t.Errorf("%q implied by %q is not a valid tool name", n, argv)
			}
		}
	}
}
