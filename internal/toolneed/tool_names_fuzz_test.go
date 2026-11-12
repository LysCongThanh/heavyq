package toolneed

import (
	"reflect"
	"strings"
	"testing"
)

// The tool names reach a script that runs on another machine, from a flag, a gate in heavyq.toml and the command
// line itself. Whatever the input, what comes out must be a plain command name, and nothing may panic.

func checkNames(t *testing.T, what string, names []string) {
	t.Helper()
	if len(names) > MaxTools {
		t.Fatalf("%s: %d names, above the limit", what, len(names))
	}
	seen := map[string]bool{}
	for _, n := range names {
		if !ValidName(n) {
			t.Fatalf("%s: %q is not a plain command name", what, n)
		}
		if seen[n] {
			t.Fatalf("%s: %q twice", what, n)
		}
		seen[n] = true
	}
}

func FuzzParseList(f *testing.F) {
	for _, s := range []string{"", "go", "go,node", "a,,b", "a/b", "x;y", "$(id)", "-x", "a b", strings.Repeat("a,", 20), "ünï", "a\x00b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, spec string) {
		got, err := ParseList(spec)
		if err != nil {
			return
		}
		checkNames(t, "ParseList", got)
		again, err := ParseList(strings.Join(got, ","))
		if err != nil || !reflect.DeepEqual(again, got) {
			t.Fatalf("what ParseList accepted does not round-trip: %q -> %v -> %v, %v", spec, got, again, err)
		}
	})
}

func FuzzFromScript(f *testing.F) {
	for _, s := range []string{"", "npm test", "cd web && npm test", "A=1 B=2 go test", "env X=1 sh -c 'a b'", "if x; then y; fi", "$(id)", "a\x00b",
		"bash -c \"bash -c 'x'\"", "cd a && cd b && cd c && go", "x() { y; }; x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, script string) {
		got := FromScript(script)
		checkNames(t, "FromScript", got)
		if !reflect.DeepEqual(got, FromScript(script)) {
			t.Fatalf("FromScript(%q) is not deterministic", script)
		}
	})
}

func FuzzFromArgv(f *testing.F) {
	for _, s := range []string{"", "go\x00test", "env\x00A=1\x00sh\x00-c\x00npm test", "bash\x00-o\x00pipefail\x00-c\x00go vet", "./x", "sh\x00-c", "env\x00env\x00env\x00env\x00env\x00go"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, joined string) {
		checkNames(t, "FromArgv", FromArgv(strings.Split(joined, "\x00")))
	})
}
