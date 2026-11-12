package cli

import (
	"strings"
	"testing"

	"github.com/LysCongThanh/heavyq/internal/pools"
)

func TestParseRetargetArgs(t *testing.T) {
	for _, tc := range []struct {
		args        []string
		ref, target string
		err         string // part of the error; "" = accepted
	}{
		{[]string{"4242", "--remote", "box"}, "4242", "box", ""},
		{[]string{"--remote", "box,local", "4242"}, "4242", "box,local", ""},
		{[]string{"--remote=auto", "4242"}, "4242", "auto", ""},
		{[]string{"4242"}, "", "", "both needed"},
		{[]string{"--remote", "box"}, "", "", "both needed"},
		{[]string{"4242", "--remote"}, "", "", "needs a value"},
		{[]string{"4242", "--remote="}, "", "", "needs a value"},
		{[]string{"4242", "--remote", "box", "--remote", "local"}, "", "", "twice"},
		{[]string{"4242", "7", "--remote", "box"}, "", "", "one ticket at a time"},
		{[]string{"4242", "--remot", "box"}, "", "", "unknown flag"},
		{nil, "", "", "both needed"},
	} {
		ref, target, err := parseRetargetArgs(tc.args)
		if tc.err == "" {
			if err != nil || ref != tc.ref || target != tc.target {
				t.Errorf("%v: got %q %q %v, want %q %q", tc.args, ref, target, err, tc.ref, tc.target)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.err) {
			t.Errorf("%v: got %v, want an error containing %q", tc.args, err, tc.err)
		}
	}
}

// A ticket records a commit to ship only when the run could be shipped: a --needs run holds pool values of this
// machine and a --need-gh run uses its login, whatever commit was named.
func TestShipLabel(t *testing.T) {
	shippable := &placement{repo: "/work/app", sha: "0123456789abcdef0123"}
	for _, tc := range []struct {
		name string
		pl   *placement
		o    runOptions
		want string
	}{
		{"a resolved repository and commit", shippable, runOptions{}, "app@0123456789ab"},
		{"nothing resolved: runs in place", &placement{}, runOptions{}, ""},
		{"no commit", &placement{repo: "/work/app"}, runOptions{}, ""},
		{"--needs", shippable, runOptions{Needs: []pools.Need{{Pool: "pg", N: 1}}}, ""},
		{"--need-gh", shippable, runOptions{NeedGH: true}, ""},
	} {
		if got := shipLabel(tc.pl, &tc.o); got != tc.want {
			t.Errorf("%s: shipLabel = %q, want %q", tc.name, got, tc.want)
		}
	}
}
