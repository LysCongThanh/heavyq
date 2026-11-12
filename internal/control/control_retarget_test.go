package control

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRetargetRequestIsTakenOnceAndTheNewestWins(t *testing.T) {
	m := Mailbox{Dir: filepath.Join(t.TempDir(), "ctl")}
	if _, ok := m.TakeRetarget(tk); ok {
		t.Fatal("no request yet")
	}
	for _, target := range []string{"box", "spare,local", "auto"} {
		if err := m.RequestRetarget(tk, target); err != nil {
			t.Fatalf("%q: %v", target, err)
		}
	}
	// Filed under the ticket without its priority digit: it reaches a ticket that was re-prioritised.
	if got, ok := m.TakeRetarget("7" + tk[1:]); !ok || got != "auto" {
		t.Fatalf("TakeRetarget = %q %v, want the newest request, auto", got, ok)
	}
	if _, ok := m.TakeRetarget(tk); ok {
		t.Fatal("a retarget request is consumed once")
	}
}

func TestRetargetForgetClearsIt(t *testing.T) {
	m := Mailbox{Dir: t.TempDir()}
	if err := m.RequestRetarget(tk, "box"); err != nil {
		t.Fatal(err)
	}
	m.Forget(tk)
	if _, ok := m.TakeRetarget(tk); ok {
		t.Fatal("Forget must clear the retarget request")
	}
}

func TestRetargetRefusesWhatCouldEscapeOrConfuse(t *testing.T) {
	m := Mailbox{Dir: t.TempDir()}
	for _, bad := range []string{"", "../x", "a b", "box;rm", "-box", "box\nlocal", "a/b", ",box"} {
		if err := m.RequestRetarget(tk, bad); !errors.Is(err, ErrBadTarget) {
			t.Errorf("target %q: %v, want ErrBadTarget", bad, err)
		}
	}
	if err := m.RequestRetarget("../x", "box"); !errors.Is(err, ErrBadName) {
		t.Errorf("a bad ticket name: %v, want ErrBadName", err)
	}
	if ents, _ := os.ReadDir(m.Dir); len(ents) != 0 {
		t.Fatalf("a refused request left files behind: %v", ents)
	}
	// A file somebody else dropped with a bad body is consumed and ignored.
	if err := os.WriteFile(filepath.Join(m.Dir, tk[2:]+".retarget"), []byte("a b"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, ok := m.TakeRetarget(tk); ok {
		t.Fatalf("accepted %q", got)
	}
	if ents, _ := os.ReadDir(m.Dir); len(ents) != 0 {
		t.Fatalf("a bad file must be removed: %v", ents)
	}
}
