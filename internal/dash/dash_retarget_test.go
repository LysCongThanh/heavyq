package dash

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/LysCongThanh/heavyq/internal/control"
)

// retargetRefusal stands in for schedule.CheckRetarget (tested on its own): the same two kinds of refusal.
func retargetRefusal(id, target string) error {
	switch {
	case id == runningID:
		return errors.New("lane search is already running")
	case target == "ghost":
		return fmt.Errorf("%w: ghost is no machine", control.ErrBadTarget)
	case target == "pinned":
		return errors.New("no commit recorded")
	}
	return nil
}

func TestRetargetEndpoint(t *testing.T) {
	f := start(t, true)
	hdr := map[string]string{"Content-Type": "application/json"}
	for _, c := range []struct {
		id, body string
		want     int
		says     string
	}{
		{waitingID, `{"remote":"box,local"}`, 202, ""},
		{waitingID, `{"remote":"ghost"}`, 400, "ghost is no machine"},
		{waitingID, `{"remote":"pinned"}`, 409, "no commit recorded"},
		{waitingID, `{"remote":"has space"}`, 400, "bad target"}, // refused by the mailbox's shape check
		{waitingID, `nope`, 400, "remote"},
		{runningID, `{"remote":"local"}`, 409, "already running"},
		{"3-01762011288000000000-1-gone", `{"remote":"local"}`, 404, ""},
		{"..%2Fx", `{"remote":"local"}`, 400, ""},
	} {
		code, body := f.do("POST", "/api/v1/tickets/"+c.id+"/retarget", c.body, hdr)
		if code != c.want || !strings.Contains(body, c.says) {
			t.Errorf("retarget %s %s = %d %s, want %d containing %q", c.id, c.body, code, body, c.want, c.says)
		}
	}
	if got, ok := f.box.TakeRetarget(waitingID); !ok || got != "box,local" {
		t.Fatalf("the accepted request was not filed, or a refused one overwrote it: %q %v", got, ok)
	}
	if _, ok := f.box.TakeRetarget(runningID); ok {
		t.Fatal("a refused request was filed")
	}
}

func TestRetargetNeedsControlMode(t *testing.T) {
	f := start(t, false)
	if code, _ := f.do("POST", "/api/v1/tickets/"+waitingID+"/retarget", `{"remote":"local"}`, nil); code != 403 {
		t.Fatalf("retarget in read-only mode: %d", code)
	}
	if _, ok := f.box.TakeRetarget(waitingID); ok {
		t.Fatal("read-only server wrote a request")
	}
}
