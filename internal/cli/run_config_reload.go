package cli

import (
	"fmt"
	"os"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
)

// A ticket that waits follows the config file as it is now. `status` and `why`
// are fresh processes that read the file on every call, so a waiter that kept
// the config of its submit time would be promised a start (a slot the operator
// added, a raised load limit) that it cannot make, and every ticket behind it
// would wait for it. The waiter looks at the file on each poll and swaps in a
// new config only when it parses and validates; a broken edit leaves the last
// good config in force and is reported once. Turn order is not touched.

// fileSig is what the cheap change check compares: modification time and size
// (an editor's rename-over changes the time, a rewrite in place the time or
// the size). exists is false for a file that is not there.
type fileSig struct {
	mod    time.Time
	size   int64
	exists bool
}

func sigOf(path string) fileSig {
	fi, err := os.Stat(path)
	if err != nil {
		return fileSig{}
	}
	return fileSig{mod: fi.ModTime(), size: fi.Size(), exists: true}
}

func (a fileSig) same(b fileSig) bool {
	return a.exists == b.exists && a.size == b.size && a.mod.Equal(b.mod)
}

// configWatch notices edits of the config file a run was started with.
type configWatch struct {
	path string
	seen fileSig // the state of the file the last time it was read (or found gone)
}

// newConfigWatch watches the file cfg came from; a run on defaults watches the
// default path, where a config may appear. Nothing to watch gives nil.
func newConfigWatch(cfg *config.Config) *configWatch {
	path := cfg.Path
	if path == "" {
		path = config.DefaultPath()
	}
	if path == "" {
		return nil
	}
	return &configWatch{path: path, seen: sigOf(path)}
}

// poll returns the config the file holds now when it changed since the last
// poll (nil, nil when it did not). A file that is gone or does not load is an
// error: the caller keeps what it has. Each state of the file is looked at
// once, so a broken edit is one error, not one per poll.
func (w *configWatch) poll() (*config.Config, error) {
	now := sigOf(w.path)
	if now.same(w.seen) {
		return nil, nil
	}
	w.seen = now
	if !now.exists {
		return nil, fmt.Errorf("config %s is gone", w.path)
	}
	return config.Load(w.path, true)
}

// reloadConfig applies an edit of the config file made while the ticket waits.
// Cache settings stay as submitted: they are part of what identifies this run.
func (r *run) reloadConfig() {
	if r.watch == nil {
		return
	}
	next, err := r.watch.poll()
	if err == nil && next != nil {
		next.Cache = r.cfg.Cache
		err = r.adoptPools(next)
	}
	switch {
	case err != nil:
		fmt.Fprintf(r.stderr, "heavyq: config change ignored, waiting on the last good config: %v\n", err)
	case next != nil:
		r.cfg = next
		r.probes.setTimeout(next.Queue.ProbeTimeout.Duration)
		if !r.out.mode.Terse() {
			fmt.Fprintf(r.stderr, "heavyq: config %s changed; the waiting ticket uses it from now on\n", next.Path)
		}
	}
}

// adoptPools re-resolves the pools of the ticket's --needs against next. A
// config that no longer satisfies them is refused as a whole: the ticket
// would wait on values that do not exist.
func (r *run) adoptPools(next *config.Config) error {
	if r.poolSet == nil {
		return nil
	}
	set, err := poolSetFor(next, r.needsDir())
	if err == nil {
		err = set.Validate(r.opts.Needs)
	}
	if err != nil {
		return fmt.Errorf("--needs: %w", err)
	}
	r.poolSet = set
	return nil
}

// needsDir is the directory whose heavyq.toml adds to the user's pools.
func (r *run) needsDir() string {
	if r.opts.Repo != "" {
		return r.opts.Repo
	}
	return r.pl.wd
}
