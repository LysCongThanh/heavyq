package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/LysCongThanh/heavyq/internal/config"
	"github.com/LysCongThanh/heavyq/internal/history"
	"github.com/LysCongThanh/heavyq/internal/ledgerindex"
	"github.com/LysCongThanh/heavyq/internal/redact"
	"github.com/LysCongThanh/heavyq/internal/remote"
	"github.com/LysCongThanh/heavyq/internal/runident"
)

// execute runs the command on the claimed machine and records history.
func (r *run) execute(c *claim) int {
	waited := time.Since(r.t0)
	co := r.checkoutFor(c.machine) // the code the command is about to see
	r.announceAdmitted(c, waited, co)
	if !r.out.mode.Terse() { // an agent reads it in the digest (digestRan), not as a line of its own
		warnShellPipe(r.stderr, r.opts.Argv)
	}
	runStart := time.Now()
	var rc int
	if c.machine == config.LocalName {
		r.base, r.baseFixed = runident.BaseSHA(r.localDir(), r.opts.BaseRef), true // what the command sees now
		rc = r.runLocal(c)
		co = r.settled(co)
	} else {
		rc = r.runRemote(c)
	}
	runSecs := time.Since(runStart).Seconds()
	rc = r.judgeSuspect(rc)
	remoteNoRun := c.machine != config.LocalName && (rc == ExitRemoteSetup || rc == ExitConnLost)
	ran := !r.interrupted && !r.cancelled && rc != 126 && rc != 127 && !remoteNoRun && r.suspect == ""
	r.cacheFinish(c.machine, rc, ran, runSecs, co)
	rec := history.Record{End: time.Now(), Machine: c.machine, Lane: r.me.Lane, Prio: r.me.Prio, Light: r.me.Light,
		WaitSecs: waited.Seconds(), RunSecs: runSecs, Exit: rc, Cmd: r.me.Cmd, Forced: c.forced,
		CPUSecs: r.cpuSecs, MaxRSSMB: r.maxRSSMB}
	r.tag(&rec, co)
	c.stampAdmission(&rec)
	switch {
	case r.cancelled:
		rec.Result = history.OutcomeCancelled
	case r.interrupted:
		rec.Result = history.OutcomeInterrupted
	case r.suspect != "":
		rec.Result = history.OutcomeSuspect // exit 0 (127 under --strict), but the shell lost a command: no proof
	case (rc == ExitRemoteSetup && c.machine != config.LocalName) || rc == 126 || rc == 127:
		rec.Result = history.OutcomeGaveUp // the command never started (a local 77 is the command's own)
	case rc == ExitConnLost && c.machine != config.LocalName:
		// The connection dropped and the remote stopped the command: it did not
		// run to its end, so it proves nothing either way (remote_job.sh remaps
		// a command's own 255, so this 255 is always the transport's).
		rec.Result = history.OutcomeInterrupted
	}
	if r.cache != nil {
		rec.Cache, rec.CacheNote = r.cache.status, r.cache.note
	}
	if err := ledgerindex.Append(history.DefaultPath(), rec); err != nil {
		fmt.Fprintln(r.stderr, "heavyq: warning: history not written:", err)
	}
	r.digestRan(rc, c.machine, co, time.Since(runStart), waited)
	return rc
}

// localDir is where a local command runs: the caller's cwd, unless --repo
// points elsewhere and the cwd is outside it (see runDir).
func (r *run) localDir() string { return runDir(r.pl.wd, r.opts.Repo) }

func (r *run) runRemote(c *claim) int {
	m, _ := r.cfg.Machine(c.machine)
	name := filepath.Base(r.pl.repo)
	timeout := r.cfg.Queue.ProbeTimeout.Duration * 6
	if err := remote.Push(m, r.pl.repo, name, r.pl.sha, r.pl.sha[:12], timeout); err != nil {
		r.setupError(err)
		return ExitRemoteSetup
	}
	baseRef := ""
	r.base, r.baseFixed = "", true // the job gets no base unless it is pushed: then the run has none
	if r.opts.BaseRef != "" && r.pl.baseSHA != "" {
		if err := remote.Push(m, r.pl.repo, name, r.pl.baseSHA, "base-"+r.pl.baseSHA[:12], timeout); err != nil {
			fmt.Fprintln(r.stderr, "heavyq: warning: base ref not pushed:", err)
		} else {
			baseRef, r.base = r.opts.BaseRef, r.pl.baseSHA
		}
	}
	for _, s := range r.pl.siblings {
		if err := remote.Push(m, s.Path, s.Name, s.SHA, s.SHA[:12], timeout); err != nil {
			r.setupError(err)
			return ExitRemoteSetup
		}
	}
	sibs := siblingIDs(r.pl.siblings)
	select {
	case s := <-r.sigs:
		r.interrupted = true // stopped before the job started: not a result of the command
		return signalExit(s)
	default:
	}
	if controlBox().CancelRequested(r.me.Name) { // the pushes take time: a cancel may have come meanwhile
		r.note("cancelled by an operator before the job started")
		r.cancelled = true
		return ExitCancelled
	}
	jobOut, jobErr := r.cmdStreams()
	set, unset := identityEnv(r.cfg.Cache.Env)
	job, err := remote.StartJob(remote.JobSpec{Machine: m, Repo: name, SHA: r.pl.sha, Lane: r.me.Lane, Slot: c.slot,
		Argv: r.opts.Argv, Subdir: r.pl.subdir, Siblings: sibs, BaseRef: baseRef, BaseSHA: r.pl.baseSHA,
		Env: set, Unset: unset, Quiet: r.out.mode.Terse(), Stdout: jobOut, Stderr: jobErr})
	if err != nil {
		r.setupError(err)
		return ExitRemoteSetup
	}
	rc := r.supervise(job.Signal, job.Wait)
	switch rc { // an agent reads these in the digest
	case remote.ExitSlotBusy, remote.ExitSetupFailed:
		r.note("remote setup on %s failed (job code %d); the command did not run", c.machine, rc)
		return ExitRemoteSetup
	case remote.ExitConnectionLost:
		r.note("connection to %s lost; the remote side stops the command", c.machine)
	case 127:
		r.remoteNotFound(c.machine)
	}
	return rc
}

// setupError says why a remote run could not be set up: git's whole message
// for a person, one bounded line for an agent (the digest says the rest).
func (r *run) setupError(err error) {
	msg := err.Error()
	if r.out.mode.Terse() {
		if msg = redact.OneLine(msg); len(msg) > 300 {
			msg = strings.ToValidUTF8(msg[:297], "") + "..."
		}
	}
	fmt.Fprintln(r.stderr, "heavyq:", msg)
}
