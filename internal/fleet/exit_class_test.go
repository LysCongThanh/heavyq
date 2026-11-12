package fleet

import "testing"

func TestClassifySeparatesInfrastructureFromCode(t *testing.T) {
	for _, c := range []struct {
		exit  int
		extra []int
		want  Class
	}{
		{0, nil, ClassOK},
		{1, nil, ClassCode},
		{2, nil, ClassCode},
		{255, nil, ClassInfra},      // ssh dropped
		{137, nil, ClassInfra},      // killed (OOM or operator)
		{127, nil, ClassInfra},      // command not found: the machine lacks the tool
		{75, nil, ClassCode},        // not infra unless the adapter says so
		{75, []int{75}, ClassInfra}, // the foreign queue's own infrastructure code
		{0, []int{0}, ClassOK},      // success is never red, whatever the list says
		{3, []int{75, 76}, ClassCode},
	} {
		if got := Classify(c.exit, c.extra); got != c.want {
			t.Errorf("Classify(%d, %v) = %v, want %v", c.exit, c.extra, got, c.want)
		}
	}
}
