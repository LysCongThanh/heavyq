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
heavyq 3 --tools envsubst,psql -- bash scripts/e2e.sh   # only on a machine where both resolve (see below)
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

## Placed where its tools are: `--tools`

A free slot is not enough: a remote whose PATH lacks `npx`, `envsubst` or `initdb` turns a run red for a reason that
has nothing to do with the code. Before a ticket is queued, heavyq asks each candidate remote whether the commands
the run needs resolve on the PATH a job gets there (the job script's own PATH code: the login shell's PATH on macOS,
then `env_path` first), and leaves out a remote that lacks one.

```bash
heavyq 3 --remote auto -- npx vitest run                  # npx is checked on every candidate remote
heavyq 3 --tools envsubst,initdb -- bash scripts/e2e.sh   # argv[0] is bash: name what the script calls
```

- **What is checked.** The command's argv[0], seen through `env` (`-i`, `NAME=VALUE`), `nice`/`nohup`/`time`/`exec`
  without options, a shell's `-c` script (its first command after leading assignments, read only up to the first
  quote, `$`, separator or redirect) and the wrapper `heavyq gate run` adds: `sh -c 'cd web && pnpm test'` checks
  `sh` and `cd`, not `pnpm`. A path (`./gradlew`, `/opt/x/bin/x`) is not checked. Name everything else in `--tools
  a,b` (repeatable) or in a gate's `tools = [...]` ([gates](gates.md)). Tool names are plain command names
  (`[A-Za-z0-9_][A-Za-z0-9._+-]{0,63}`, at most 32): a path, a space or shell syntax is exit 2.
- **Skipped, and said so.** A remote that lacks a tool is not a candidate of the ticket. `heavyq why <lane>` and
  `heavyq status` say `box: lacks envsubst (see its env_path)`, `status --json` has it in the ticket's `reasons`, and a
  person also gets one stderr line when the run is queued. `why`, `status` and the hook never probe: the reason is
  stored on the ticket.
- **Refused before shipping.** When no machine is left (`--remote box`, a list, or `auto` while this machine is not
  eligible), the run exits 2 before anything is pushed, naming each remote, the tools it lacks and its `env_path`.
  An agent gets that as the usual digest (`heavyq: NOT RUN ...`, the remotes and tools in the first lines, `next:`).
- **Cached.** Answers are kept per remote in `remote-tools/<remote>.json` in the state directory (beside the ledger):
  "found" for an hour, "missing" for two minutes; a changed `env_path` or transport starts over. Before refusing a run
  on a cached "missing", heavyq asks that remote again. A probe also asks about `go`, `node`, `npx`, `pnpm`,
  `python3`, `cargo` and `docker`, so most later runs need no probe. Only remotes the metrics probe reached are asked;
  a remote that cannot be asked keeps its place (unknown is not missing). A tool counts as found when it is a shell
  builtin or an executable file on that PATH, not when a file of that name is there without the execute bit.
- **Not known in advance.** A tool the `cache_hook` installs, or one in a relative `env_path` directory (resolved in
  the job's worktree, which a probe does not have: a tool missing there counts as unknown).
- **`heavyq doctor`** asks every remote now and lists which of those common tools, and of the tools the gates of the
  current repository's `heavyq.toml` declare, resolve there (`box: go, node | missing: pnpm`). Its answers refresh
  the cache.
- **Exit 127 on a remote** (the shell's "command not found") ends with one line naming the remote and its `env_path`
  (for an agent, the digest's `next:` line), and drops what was cached about that remote, so the next run asks again.

This machine is not checked: a local run uses your own PATH, where a missing command is the usual exit 127.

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
