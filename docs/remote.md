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
heavyq 3 --remote auto --needs-tool envsubst -- bash ci/api.sh               # only remotes where envsubst resolves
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

## Placement by tools: `--needs-tool`

A free slot is not enough: a remote that has no `node` (or no `envsubst`, or no GNU `sed`) turns a run red for an
environment reason, not a code reason. Before a run is placed, heavyq asks each remote candidate whether the run's
tools resolve there, **on the PATH a job gets**: the ssh PATH, the login shell's PATH on a Mac, and `env_path` first
(the question goes to the same script that runs the job, so the two cannot disagree). A remote that lacks one is
passed over, with the reason in `why` and `status`.

The tools of a run are:

- **its command word**, always: `npx tsc` needs `npx`. heavyq reads it through the obvious wrappers: `env [NAME=value ...]
  cmd`, `sh -c 'cmd ...'`, `bash -c 'cmd ...'` (with `-e`, `-o pipefail`, `-lc`), a leading `NAME=value` and a leading
  `cd dir &&`. A gate command (`run = ["cd web && npm test"]`) is read the same way. Anything else (a path such as
  `./gradlew`, quoting, a subshell, `bash ci.sh`) is not guessed at: nothing is added.
- **what you declare**: `--needs-tool envsubst,initdb` (repeatable), or `needs_tools = ["envsubst", "initdb"]` on a
  `[[gate]]` ([gates](gates.md)). This is the way to name the tools a script file uses: `bash ci/api.sh` shows
  heavyq only `bash`. A name is a plain command name (letters, digits and `. _ + -`, at most 64 characters, no path, no
  shell syntax); anything else is refused (exit 2), as are more than 16 tools. These are not the pools of `--needs`
  ([pools](pools.md)), which are values of this machine and keep a run local; tools never do.

```bash
heavyq 3 --remote buildbox,spare -- npx tsc --noEmit                      # npx is read from the command
heavyq 3 --remote auto --needs-tool envsubst,initdb -- bash ci/api.sh    # tools used inside the script
```

How it behaves:

- **One question per remote, then cached.** The answer for each (remote, tool) is kept in the state directory
  (`remote-tools/<remote>.json`, beside the ledger) for 10 minutes when the tool was found and 1 minute when it was not,
  so every run, `why` and `status` share it. Changing the remote's `env_path` or transport asks again at once. Local
  runs are never probed.
- **Only the scheduler asks.** The run that waits for a slot does the asking (outside the queue lock, in parallel,
  after the remote's metrics probe has answered). `why`, `status`, the dashboard and the Claude Code hook only read the
  stored answer: they never touch the network. A remote that cannot be asked is not skipped; not knowing is not a miss.
- **Skipped, and said so.** `heavyq why <lane>` shows `box: lacks envsubst, initdb on its PATH (see remote.env_path)`
  for a waiting ticket, and `status --json` carries it in `waiting[].reasons`. The anti-starvation bypass never
  applies to it: waiting longer does not install a tool.
- **Nowhere to go fails fast.** With a single `--remote X` (or a list of remotes only, or `auto` when this machine is
  not eligible) where every candidate lacks a tool, the run exits 2 **before anything is pushed**, naming the missing
  tools, the remote and its `remote.env_path`: `remote box lacks envsubst (remote.env_path is not set): put the
  directory that has them in remote.env_path, or run elsewhere (--remote local)`. Where this machine is a candidate the
  run is placed here instead.
- **Exit 127 on a remote** gets one more line, naming the remote and its `env_path`: `exit 127: command not found on
  box: its PATH is the ssh PATH plus remote.env_path (not set); set it, or declare the tools with --needs-tool so
  placement avoids this remote`. In agent mode it is the digest's `next:` line.
- **`heavyq doctor`** lists, per remote, which of `go`, `node`, `npx`, `pnpm`, `python3`, `cargo`, `docker` and the
  `needs_tools` of this repository's `heavyq.toml` resolve there (`remote box: found: go, python3; missing: node, ...`).
  It asks every remote afresh, so run it when a placement surprises you; it does not change doctor's exit code.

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
characters are refused when the config loads. Whether a tool resolves on that PATH is what placement asks before it
chooses the remote: see [placement by tools](#placement-by-tools---needs-tool).

macOS ships bash 3.2, which runs the job script and the `cache_hook`: avoid bash 4 features (`mapfile`,
associative arrays) and GNU-only flags (`cp -al`, `mv -T`, `sha256sum`) in hooks. Requirements: `git` and Perl
(both present on a stock Mac; `git` comes with the Xcode command line tools).
