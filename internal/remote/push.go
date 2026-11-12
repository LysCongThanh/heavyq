package remote

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
)

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ensureBareScript creates <work>/git/<name>.git if missing. Args: work name.
const ensureBareScript = `W="$1"; N="$2"
case "$W" in /*) ;; *) W="$HOME/$W" ;; esac
mkdir -p "$W/git" || exit 1
[ -d "$W/git/$N.git" ] || git init -q --bare "$W/git/$N.git" || exit 1
touch "$W/git/$N.git/heavyq-used"
`

// Push makes commit sha of the local repo at repoPath available in the bare
// repo <name>.git on machine m, under refs/heavyq/<ref>. Only that commit and
// its history are sent; uncommitted and ignored files never leave the machine.
func Push(m config.MachineConfig, repoPath, name, sha, ref string, timeout time.Duration) error {
	return PushContext(context.Background(), m, repoPath, name, sha, ref, timeout)
}

// PushContext is Push that stops when ctx ends: the ensure step and git push
// (with its ssh) run in a session of their own and are killed with it.
//
// Two runs that ship the same new commit to one remote at once race on its
// ref: receive-pack creates refs/heavyq/<ref> against the value the push saw
// advertised (none), so the slower push is refused with "reference already
// exists" although the commit is there. One more attempt finds the ref in
// place and has nothing to send; it also covers two runs creating the bare
// repo at the same moment.
func PushContext(ctx context.Context, m config.MachineConfig, repoPath, name, sha, ref string, timeout time.Duration) error {
	if !config.SafeName.MatchString(name) || !fullSHA.MatchString(sha) {
		return fmt.Errorf("unsafe repo name %q or sha %q", name, sha)
	}
	err := shipOnce(ctx, m, repoPath, name, sha, ref, timeout)
	if err == nil || ctx.Err() != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return err
	case <-time.After(shipRetryPause):
	}
	return shipOnce(ctx, m, repoPath, name, sha, ref, timeout)
}
