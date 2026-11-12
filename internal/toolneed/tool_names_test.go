package toolneed

import (
	"reflect"
	"strings"
	"testing"
)

func TestValidNameAcceptsPlainCommandNamesOnly(t *testing.T) {
	for _, ok := range []string{"go", "node", "python3", "g++", "pg_ctl", "initdb", "docker-compose", "7z", "tool.sh", "A1"} {
		if !ValidName(ok) {
			t.Errorf("%q must be a valid tool name", ok)
		}
	}
	for _, bad := range []string{"", "-x", "--help", ".hidden", "a/b", "/usr/bin/go", "../go", "a b", "a;b", "a|b", "a&b", "$(id)", "`id`",
		"a\nb", "a\x00b", "x*", "x?", "a'b", `a"b`, "a=b", "~", "ünï", strings.Repeat("x", 65)} {
		if ValidName(bad) {
			t.Errorf("%q must be refused", bad)
		}
	}
	if !ValidName(strings.Repeat("x", 64)) {
		t.Error("64 characters is the limit, not beyond it")
	}
}

func TestParseListSplitsDedupesAndRefuses(t *testing.T) {
	got, err := ParseList("go,node,go")
	if err != nil || !reflect.DeepEqual(got, []string{"go", "node"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	for _, bad := range []string{"", ",", "a,,b", "a,", ",a", "a/b", "a,b c", "a;rm"} {
		if _, err := ParseList(bad); err == nil {
			t.Errorf("ParseList(%q) must fail", bad)
		}
	}
	many := make([]string, MaxTools+1)
	for i := range many {
		many[i] = "t" + strings.Repeat("x", i)
	}
	if _, err := CheckList(many); err == nil || !strings.Contains(err.Error(), "at most") {
		t.Fatalf("more than %d tools: %v", MaxTools, err)
	}
	if got, err := CheckList(many[:MaxTools]); err != nil || len(got) != MaxTools {
		t.Fatalf("exactly %d tools: %v, %v", MaxTools, got, err)
	}
}

func TestMergeKeepsBaseFirstDedupesAndStopsAtTheLimit(t *testing.T) {
	if got := Merge([]string{"a", "b"}, "b", "c"); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Fatalf("got %v", got)
	}
	base := make([]string, MaxTools)
	for i := range base {
		base[i] = "t" + strings.Repeat("x", i)
	}
	if got := Merge(base, "extra"); len(got) != MaxTools || got[MaxTools-1] != base[MaxTools-1] {
		t.Fatalf("a full list stays as it is: %v", got)
	}
	in := []string{"a"}
	Merge(in, "b")
	if len(in) != 1 {
		t.Fatal("Merge must not change its input")
	}
}
