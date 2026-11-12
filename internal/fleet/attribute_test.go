package fleet

import "testing"

func TestAttributeByProcessTreeThenCwd(t *testing.T) {
	procs := []Proc{
		{PID: 10, Ancestors: []int{9, 500, 1}},                               // under heavyq ticket pid 500
		{PID: 11, Ancestors: []int{600, 1}},                                  // under a foreign ticket pid 600
		{PID: 12, Ancestors: []int{1}, CWD: "/work/wt/app-wt-fix-login/web"}, // no tree, cwd names a lane
		{PID: 13, Ancestors: []int{1}, CWD: "/home/dev"},                     // outside every queue
		{PID: 14, Ancestors: []int{1}},                                       // nothing known
		{PID: 15, Ancestors: []int{500}, CWD: "/work/wt/app-wt-fix-login"},   // tree wins over cwd
	}
	owners := map[int]Owner{500: {Queue: "heavyq", Lane: "api-tests"}, 600: {Queue: "batch", Lane: "web-e2e"}}
	lanes := []Owner{{Queue: "batch", Lane: "app-wt-fix-login"}, {Queue: "heavyq", Lane: "short"}}
	Attribute(procs, owners, lanes)
	want := []Owner{
		{"heavyq", "api-tests"}, {"batch", "web-e2e"}, {"batch", "app-wt-fix-login"}, {}, {}, {"heavyq", "api-tests"},
	}
	for i, p := range procs {
		if p.Queue != want[i].Queue || p.Lane != want[i].Lane {
			t.Errorf("pid %d: attributed to %s/%s, want %s/%s", p.PID, p.Queue, p.Lane, want[i].Queue, want[i].Lane)
		}
	}
}

func TestAttributeCwdNeedsAWholePathSegmentOfAUsefulLength(t *testing.T) {
	procs := []Proc{
		{PID: 1, CWD: "/tmp/api"},                  // segment equals the lane exactly
		{PID: 2, CWD: "/tmp/apiary/x"},             // a longer name that merely starts with it
		{PID: 3, CWD: "/work/wt/ab"},               // too short to mean anything
		{PID: 4, CWD: "/work/app-wt-fix-login-v2"}, // segment contains the lane name
	}
	lanes := []Owner{{Queue: "q", Lane: "api"}, {Queue: "q", Lane: "ab"}, {Queue: "q", Lane: "app-wt-fix-login"}}
	Attribute(procs, nil, lanes)
	got := []string{procs[0].Lane, procs[1].Lane, procs[2].Lane, procs[3].Lane}
	want := []string{"api", "", "", "app-wt-fix-login"}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("proc %d: lane %q, want %q", i+1, got[i], want[i])
		}
	}
}
