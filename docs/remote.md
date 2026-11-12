# Spare machines

Add a remote in `~/.config/heavyq/config.toml`:

```toml
[[remote]]
name = "buildbox"     # used in --remote buildbox and in status
ssh = "buildbox"      # an alias from ~/.ssh/config (key auth; ControlMaster recommended)
heavy_slots = 2
light_slots = 2
cache_hook = '''
# optional: restore node_modules from a cache keyed by the lockfile
[ -f package-lock.json ] || exit 0
key=$(sha256sum package-lock.json | cut -c1-16); c="$HEAVYQ_CACHE_DIR/nm-$key"
if [ -d "$c" ]; then cp -al "$c" node_modules; exit; fi
npm ci --no-audit --no-fund && { cp -al node_modules "$c.$$" && mv -T "$c.$$" "$c" || rm -rf "$c.$$"; } 2>/dev/null; true
'''
```

Then:

```bash
heavyq 3 --remote buildbox -- npm test        # always there
heavyq 3 --remote auto -- npm test            # best score; you vouch the command is self-contained
heavyq 3 -- npm test                          # best score only if the repo is clean and paths stay inside it
heavyq 3 --remote local -- npm test           # never leave this machine
heavyq 3 --remote fast,local,buildbox -- npm test   # the first of these with room, in this order
heavyq item done login-api --run --remote auto   # a proof placed like any other run; or set [proof] remote once
heavyq 3 --needs-ram -- npm run e2e           # place by free RAM only
heavyq 3 --remote buildbox --base-ref origin/main -- npm run lint:changed   # recreate origin/main there
heavyq 3 --remote buildbox --with ../shared-lib@v2.1.0 -- npm test          # sibling repo pinned to a commit
```

What a remote run sees, and what it doesn't:

- **Only committed code.** The exact SHA of `--ref` is pushed with `git push` (it doesn't need to be on
  GitHub). Uncommitted edits and ignored files (`.env.test`, `dist/`) stay behind.
- **Environment variables don't travel.** `FOO=1 heavyq ... -- npm test` sets `FOO` only locally. Put them
  inside the command: `heavyq 3 -- env FOO=1 npm test`.
- **The same subdirectory.** If you run from `repo/packages/web`, the command runs in `packages/web` of the
  remote worktree.
- **Clean teardown.** The remote side holds a lifeline on stdin. If heavyq dies, even by SIGKILL, or the
  connection drops, the remote stops the command's process group and removes the worktree. Exit 255 means
  the connection was lost.

## An ordered list of machines

`--remote a,b,c` (also `HEAVYQ_REMOTE`, `[proof] remote`, and a gate's `remote`) names the machines a run may
use, in the order you prefer them. The run goes to the **first** machine of the list that has a free slot and
passes its RAM/load gate; a machine short of RAM, over its load limit or with every slot taken is passed over
(`status` says why, and "later in the --remote order" for a machine that had room but came later). Unlike
`auto`, the order is yours, not the placement score.

```toml
[proof]
remote = "mac,local,linuxi"   # the fast spare first, this machine while it has room, then the other spare
```

- Each entry is `local` or a configured `[[remote]]`, at least two, none twice. `auto`, empty entries and
  spaces are refused (exit 2 for `--remote`; a config error for the files).
- A list that names `local` acts like `auto` where this machine matters: with uncommitted changes a proof
  runs here, and `--needs`, `need_gh` and `--need-gh` narrow it to this machine. When a `--with` sibling or
  `--ref` makes this machine ineligible, the rest of the list is used.
- A list of remotes only acts like a named remote: the run never happens here, a proof of uncommitted code
  is refused, and the run exits 76 after `remote_down_max` if every remote in it is down.
- The anti-starvation bypass (`force_after`) applies only to a ticket with one candidate machine, so a list
  never pushes a run onto a machine over its load limit: it waits for whichever has room.

## Moving a waiting ticket: `heavyq retarget`

A ticket that waits for a busy machine does not have to be cancelled and submitted again to run somewhere
else. `heavyq retarget <ticket|pid> --remote WHERE` (the pid is the one `heavyq status` shows) changes the
machines it may use; `WHERE` is any value `--remote` takes: `local`, `auto`, a `[[remote]]` or an ordered list
`a,b`. The ticket keeps its place in the queue, picks the request up on its next poll (like `heavyq reprio`),
plans with the new machines and says so on its own stderr.

```bash
heavyq status                              # lane api waits for box, which is busy: pid 48213
heavyq retarget 48213 --remote spare,local # the spare first, this machine while it has room
```

Every refusal exits 2, says why and leaves the ticket where it was:

- **An unknown machine or a malformed list** (`ghost`, `auto,box`, `box,box`): the same checks as `--remote`.
- **A running or finished ticket.** Only a waiting ticket moves. Cancel a running one and submit it again.
- **No commit to ship.** A remote run is an exact committed tree, and a ticket records that commit
  (`repo@sha`, never the work tree) only when it could be shipped. One submitted to run in place (`--remote
  local` on `HEAD`, uncommitted changes, `--needs`, `--need-gh`) has none, so it is never moved to a remote, not
  even to a list that names one; the message gives the command to submit it again from a clean repository.
  Moving it to `local` is fine. A ticket that did record a commit ships that exact commit wherever it goes, so
  an edit made since does not travel.
- **A machine this work tree cannot serve.** The command only knows the ticket; the ticket's own process also
  knows its work tree. If the ticket pinned `--ref` or `--with` siblings and the checked-out code moved past
  them, `local` is not usable: the waiter prints `retarget to local refused: ...` and keeps its machines.

A **paused** machine follows the usual pause rules: queueing for it is allowed, nothing starts there. The
command prints a note and the ticket waits (a list passes the paused machine over) until `heavyq resume`.
`heavyq dash --control` offers the same as `POST /api/v1/tickets/{id}/retarget` ([dashboard.md](dashboard.md)).

## Sibling repositories: `--with`

A command that reads `../shared-schema` or `../core-lib` needs those repositories next to the main one. Declare
them, and every machine the run may go to gets them there:

```bash
heavyq 3 --with shared-schema --with core-lib@v2.1.0 -- make contract-test
heavyq 3 --repo ~/work/app --with ~/work/tools/linters@main -- make lint   # a path: its directory name is used
```

`REPO[@REF]` is a directory name next to the main repository (`--repo`, default the git root of the current
directory) or a path containing `/`. `REF` is a commit or branch; without it, `HEAD` as it is when you enqueue.
The ref is resolved to a commit **at enqueue**, so a run is pinned however long it waits. Anything wrong stops
the run with exit 2 before it is queued: the directory is missing or is not the root of a git repository, the ref
is unknown, the name has characters outside `A-Za-z0-9._-` (or is `.`/`..`, or starts with `.`/`-`), it is the main
repository, or two `--with` land on the same name.

- **Remote:** each sibling's commit is pushed the same way the main repository's is, and checked out as a directory
  next to the main worktree with the same name, so `../shared-schema` resolves. Both are removed with the worktree.
- **Local:** the command runs in place, so this machine is eligible only when every sibling lives at
  `../<name>` (next to the main repository), has `HEAD` equal to the pinned commit and a clean work tree, and
  `--ref`, if given, is the main repository's `HEAD`. It is checked again when the ticket gets a slot, because
  siblings change while a ticket waits. When local is not eligible, `--remote local` exits 2 naming the sibling
  that is off; `--remote auto` and default placement use the remotes only (one stderr line says why).
- **Identity:** each sibling's name and full commit are part of the run id, so the cache and `gate status` never
  take a result for one sibling commit as a result for another. `--cache` works with `--with`. A local result is
  not stored (and records no tree) if a sibling changed while the command ran.
- **Placement:** with `--with`, `../<name>` in the command does not by itself keep default placement local; any other
  path outside the repository still does.
- `heavyq status` shows `with: name@sha12` under the ticket, `heavyq history -v` under the run, and the ledger
  and `status --json` carry it as `with`.

## The GitHub CLI: `--need-gh`

A command that calls `gh` with your login works only on the machine that has it. `--need-gh` keeps the run on this
machine: the same as `--remote local`, and combined with `--remote <name>` it is a usage error (exit 2; `--remote
auto` just narrows to local). List repositories whose commands always need it in the user config:

```toml
[run]
need_gh_repos = ["app", "billing-api"]   # repository directory names
```

A run in one of them behaves as if `--need-gh` were given and prints one stderr line saying why. A `[[gate]]` can
say `need_gh = true` (see [gates](gates.md)).

Remote requirements: `bash`, `git`, `base64`, `awk`, and either Linux with `flock` and `setsid` (util-linux) or
macOS (below). Nothing is installed. Everything lives under `work_dir` (default `~/.heavyq`).

## A spare Mac as a remote

A stock Mac works as a remote with nothing installed: no `flock`, no `setsid`, no Homebrew. The remote script
notices what is missing and uses Perl, which ships with macOS, instead. Linux remotes run exactly the code
they always did.

```toml
[[remote]]
name = "mac"
ssh = "mac"                              # an alias from ~/.ssh/config
heavy_slots = 2
env_path = "~/.local/go-sdk/bin"         # where the toolchain lives, if the login shell does not put it on PATH
```

```bash
heavyq status                            # probes the Mac: cores, load, available RAM, busy slots
heavyq 4 --remote mac -- go test ./...
```

How each Linux-only piece is replaced:

| Needed | Linux | macOS |
| --- | --- | --- |
| Slot lock | `flock -w 5` | Perl `flock()`: the same `flock(2)` on the same lock file, so a held slot looks busy to the probe and to the next job exactly as on Linux, and the kernel drops it when the job dies. A mkdir lock with a pid file would need stale-lock recovery; this does not. |
| Own process group | `setsid` | Perl `POSIX::setsid()` then `exec bash -c`: same pid, so the whole group is still stopped on teardown. |
| Teardown on lost connection | stdin lifeline | unchanged: EOF on stdin stops the group and removes the worktree. |
| Probe metrics | `/proc/meminfo`, `/proc/loadavg` | `sysctl` and `vm_stat`, parsed by the same code and formulas as the local macOS sampler (available = free + inactive + purgeable + speculative pages, capped at installed RAM). |

**PATH.** A non-interactive `ssh` command gets a bare PATH (`/usr/bin:/bin:/usr/sbin:/sbin`), so user-local
toolchains are not found. On macOS the job script asks your login shell (`zsh -l`, or `bash -l` if that is your
shell) for its PATH, so whatever `~/.zprofile` and `~/.bash_profile` set is visible to the command (a profile
that hangs is cut off after 10 s). `~/.zshrc` is not read by a login shell that is not interactive, so for
anything set only there use `env_path`: colon-separated directories put first on the command's PATH, with a
leading `~/` meaning the remote home. It works on Linux remotes too. Quotes, `$`, backticks and control
characters are refused when the config loads.

macOS ships bash 3.2, which runs the job script and the `cache_hook`: avoid bash 4 features (`mapfile`,
associative arrays) and GNU-only flags (`cp -al`, `mv -T`, `sha256sum`) in hooks. Requirements: `git` and Perl
(both present on a stock Mac; `git` comes with the Xcode command line tools).
