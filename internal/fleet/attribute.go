package fleet

import (
	"sort"
	"strings"
)

// Owner is a queue ticket, by queue and lane (and, for a ticket whose process
// runs on this machine, its pid).
type Owner struct {
	Queue string
	Lane  string
}

// minLaneLen is the shortest lane name a working directory may be matched to:
// a 2-letter lane would match half the file system.
const minLaneLen = 3

// Attribute sets Queue and Lane on the processes that belong to a queue
// ticket. First by the process tree: a process whose own pid or an ancestor is
// the pid of a ticket's owner (owners, only valid for processes of the machine
// heavyq runs on). Then by working directory: a path element that is a lane
// name, or a lane name followed or preceded by a dash ("app-wt-fix" matches
// "app-wt-fix-v2"). What neither finds stays outside every queue.
func Attribute(procs []Proc, owners map[int]Owner, lanes []Owner) {
	byLen := append([]Owner(nil), lanes...)
	sort.SliceStable(byLen, func(i, j int) bool { return len(byLen[i].Lane) > len(byLen[j].Lane) })
	for i := range procs {
		p := &procs[i]
		if o, ok := treeOwner(p, owners); ok {
			p.Queue, p.Lane = o.Queue, o.Lane
			continue
		}
		if o, ok := cwdOwner(p.CWD, byLen); ok {
			p.Queue, p.Lane = o.Queue, o.Lane
		}
	}
}

func treeOwner(p *Proc, owners map[int]Owner) (Owner, bool) {
	if o, ok := owners[p.PID]; ok {
		return o, true
	}
	for _, a := range p.Ancestors {
		if o, ok := owners[a]; ok {
			return o, true
		}
	}
	return Owner{}, false
}

// cwdOwner tries the deepest path element first and the longest lane first.
func cwdOwner(cwd string, lanes []Owner) (Owner, bool) {
	els := strings.Split(strings.Trim(cwd, "/"), "/")
	for i := len(els) - 1; i >= 0; i-- {
		for _, l := range lanes {
			if len(l.Lane) < minLaneLen {
				continue
			}
			if els[i] == l.Lane || strings.HasPrefix(els[i], l.Lane+"-") || strings.HasSuffix(els[i], "-"+l.Lane) {
				return l, true
			}
		}
	}
	return Owner{}, false
}
