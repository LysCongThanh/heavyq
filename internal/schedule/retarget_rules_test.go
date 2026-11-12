package schedule

import (
	"errors"
	"strings"
	"testing"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/control"
	"github.com/LysCongThanh/heavyq/internal/queue"
)

func TestCheckRetarget(t *testing.T) {
	cfg := &config.Config{
		Local:   config.MachineConfig{Name: config.LocalName},
		Remotes: []config.MachineConfig{{Name: "box"}, {Name: "spare"}},
	}
	shipping := &queue.Ticket{Lane: "api", Pid: 7, Prio: 3, Ship: "app@0123456789ab"}
	inPlace := &queue.Ticket{Lane: "api", Pid: 7, Prio: 3}
	running := &queue.Ticket{Lane: "api", Pid: 7, Prio: 3, Ship: "app@0123456789ab", Running: true}

	cases := []struct {
		name   string
		t      *queue.Ticket
		target string
		want   string // "" = allowed; else a part of the refusal
		bad    bool   // the refusal blames the target (control.ErrBadTarget)
	}{
		{"a shipping ticket may go to a remote", shipping, "box", "", false},
		{"or to a list", shipping, "spare,local,box", "", false},
		{"or to auto", shipping, "auto", "", false},
		{"or to local", shipping, "local", "", false},
		{"an in-place ticket may stay local", inPlace, "local", "", false},
		{"an in-place ticket has no commit for a remote", inPlace, "box", "no commit recorded", false},
		{"nor for a list that names one", inPlace, "local,box", "heavyq 3 --remote local,box -- <command>", false},
		{"nor for auto", inPlace, "auto", "resubmit", false},
		{"a running ticket does not move", running, "box", "already running", false},
		{"unknown machine", shipping, "ghost", "ghost", true},
		{"unknown machine in a list", shipping, "box,ghost", "ghost", true},
		{"auto cannot be listed", shipping, "auto,box", "cannot be in a list", true},
		{"a machine twice", shipping, "box,box", "listed twice", true},
		{"no value", shipping, "", "needs a value", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := CheckRetarget(cfg, c.t, c.target)
			if c.want == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want a refusal containing %q", err, c.want)
			}
			if errors.Is(err, control.ErrBadTarget) != c.bad {
				t.Fatalf("errors.Is(ErrBadTarget) = %v, want %v: %v", !c.bad, c.bad, err)
			}
		})
	}
}
