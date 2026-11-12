# Fleet: observe every machine and every queue

`heavyq fleet` is the read-only observation layer for a fleet of machines, including the work that runs
through **another queue** heavyq does not schedule. It does not place runs, take slots or write to anything
but the markdown file you ask for. There is no daemon: you run it, or cron or a systemd timer does.

```
heavyq fleet                       # text, fits a terminal (a compact digest when a coding agent calls it)
heavyq fleet --since 6h            # the statistics window (default 24h, at least 1m)
heavyq fleet --json                # the report as JSON, schema/fleet.schema.json
heavyq fleet --agent               # a digest under 4 KB
heavyq fleet --md /srv/reports/fleet.md   # markdown for other agents, written atomically
heavyq fleet --timeout 15s         # per-machine probe timeout (default 15s)
```

Exit codes: `0` a report was made (an unreachable machine or an unreadable queue is part of the report, not a
failure), `2` usage or config error (including a markdown file that cannot be written). Nothing here is on a hook
path: the hook, `why` and `gate status` never call it.

## What it shows

**Per machine** (the local one, every `[[remote]]`, every `observe_only` one), probed in parallel with one
connection each:

- cores, `load1`, `load1 / cores`, free RAM and total RAM, Linux pressure (`/proc/pressure`, "some" avg10) when there is one;
- the **OVERLOAD** flag and why (the rule below);
- the **top consumers**: the busiest processes by CPU and the largest by memory, with command name, threads,
  %CPU, RSS and the redacted command line, each **attributed to a queue ticket** (queue and lane) when the process
  tree or the working directory allows, else "outside" every queue; plus the CPU and RSS of the listed
  processes that belong to no queue;
- **busy slots by owner**: heavyq's own slots and the slot lock files of each foreign queue;
- a **suggested cap on workers per slot** with the arithmetic shown.

**Per queue** (heavyq's own, named `heavyq`, and each `[[foreign]]`), over the window, overall and per machine:
runs, run-hours, wait p50/p90/p95, run p50, runs per hour, and the red rate split into **infrastructure** and **code**;
and live: the running and waiting tickets and the longest waits now, with lane names.

## Machines heavyq only watches

```toml
[[remote]]
name = "builder"
ssh = "builder"
observe_only = true
```

An `observe_only` remote needs only `ssh` (or `transport`). It has no slots, no `work_dir` and no `git_url`; heavyq
never places a run there (`--remote builder` is refused as an unknown remote, `auto` never considers it) and it is
absent from `status`. It is probed for load, RAM and top processes only. A fleet of N machines can be watched
without giving heavyq a slot on any of them.

## Foreign queues

```toml
[[foreign]]
name = "batch"
history = "/var/lib/batch/history.tsv"
tickets_dir = "/var/lib/batch/queue"
infra_exits = [75]
slot_dir = "/var/lib/batch/slots/{machine}"
```

| Key | Meaning |
|---|---|
| `name` | label in reports; unique, a safe name, not `heavyq` |
| `history` | absolute path; one line per finished run, on the machine you run `heavyq fleet` on |
| `format`, `columns` | `"tsv"` (tab separated, no header) and the column names in order. Default `end_epoch, machine, lane, prio, light, wait_s, run_s, exit`. `_` skips a column. An unknown name is refused; `end_epoch`, `run_s` and `exit` are required |
| `tickets_dir` | live tickets: files named `<prio>-<20-digit unix nanoseconds>-<pid>-<lane>`, with a `.run` suffix while running. A ticket whose pid is not alive is stale: counted, not listed |
| `infra_exits` | exit codes (1-255) that mean infrastructure for this queue, on top of the built-in ones |
| `slot_dir` | the directory of the queue's slot lock files (`*.lock`) **on a machine**; `{machine}` is replaced by the machine's name. A held lock is a busy slot; a name starting with `l` and a digit, or containing `light`, is a light slot |

Everything is read, never written. A line that does not parse is skipped; a history or tickets directory that
cannot be read shows as an error on the queue, and the rest of the report is still made. The history is read
**backwards from its end and stops at the first line older than the window** (with an hour of slack for lines that
arrive out of order), so the cost follows the window, not the size of the file, and never exceeds 64 MiB. The
ticket age of a foreign running ticket is its age since it was queued: the name does not say when it started.

Foreign slot locks are found without taking them: on Linux the probe looks the lock file's inode up in
`/proc/locks`. macOS has no `/proc/locks`, so there the lock is tried for an instant, as heavyq does for its own.

## Infrastructure or code

A red run (non-zero exit) is **infrastructure** when its exit is `255` (the ssh connection dropped), `137`
(killed: the out-of-memory killer or an operator), `127` (command not found: the machine lacks the tool), one of
the queue's `infra_exits`, or, for heavyq's own queue, `76` or `77` ([exit codes](exit-codes.md)). Every other
non-zero exit is **code**. Runs that never ran (gave up, cancelled, interrupted) are not results and are left out.

## The overload rule

A machine is **OVERLOAD** when any of these holds, and the report lists which:

| Part | Trips when |
|---|---|
| load | `load1 / cores >= 1.5` |
| RAM | free RAM is under 8% of total RAM (when the total is unknown: under 1024 MB) |
| pressure | Linux memory pressure (some, avg10) is `>= 25` |

A machine whose load and RAM could not be read is never overloaded: unknown is not a verdict. A machine that
does not answer within `--timeout` is **unreachable**, with the reason, and never holds the report up.

## The suggested worker cap

`workers per slot = max(1, cores / heavy slots)`, where the heavy slots are heavyq's own heavy slots on that
machine plus the foreign heavy slot lock files found by `slot_dir`. `18 cores / 6 heavy slots = 3 workers per
slot`: give a test runner `--maxWorkers=3`, `make -j3`, `GOMAXPROCS=3`. Without any known slot the cap is all the
cores and the reason says so (give a `[[foreign]]` a `slot_dir` to count its slots). It is a suggestion; heavyq
does not enforce it.

## Attribution

A process is attributed to a ticket by its **process tree** (the process, or an ancestor, is the owner of a heavyq
ticket or of a foreign ticket on this machine, by pid), else by its **working directory** (a path element equal to a
lane name, or a lane name followed or preceded by a dash; lane names under 3 characters never match). Tree wins.
On a remote only the working directory is available. Command lines go through the same redaction as everywhere
else in heavyq and are cut to 120 characters.

CPU is measured over one second from two `/proc/<pid>/stat` samples on Linux, so a probe takes a little over a
second; on macOS it is `ps`'s figure (CPU time over the process's lifetime) and threads are not shown.

## Formats

- **text**: one line per machine (reasons and the top four processes beneath) and a block per queue; lines stay
  under 120 columns.
- **`--json`**: the report, `schema/fleet.schema.json` (schema 1; fields may be added within it). Top-level keys:
  `schema`, `generated_at`, `window` (`since`, `until`, `seconds`), `machines`, `queues`. A machine has `name`, `role`
  (`local`, `remote`, `observe_only`), `reachable`, `error`, `cores`, `load1`, `load_ratio`, `free_mb`, `total_mb`,
  `pressure`, `overload`, `overload_reasons`, `top` (`pid`, `comm`, `cmd`, `threads`, `cpu_pct`, `rss_mb`, `queue`,
  `lane`), `outside_cpu_pct`, `outside_rss_mb`, `slots` (`heavy`, `light`, `foreign_heavy`, `foreign_light`,
  `busy_by`), `cap` (`workers`, `reason`). A queue has `name`, `kind`, `error`, `stats` (`runs`, `run_hours`,
  `wait_p50_s`, `wait_p90_s`, `wait_p95_s`, `run_p50_s`, `per_hour`, `red`, `infra`, `code`, the three rates),
  `by_machine`, `running`, `waiting`, `longest_waits` and `stale`.
- **`--md FILE`**: a markdown report with a `Generated at` timestamp and the data window, a table per machine and per
  queue. It is written to a temporary file in the same directory and renamed over `FILE`, so a reader never sees half
  of it. Alone it prints one line (its path), so it is quiet under cron.
- **`--agent`**: a digest under 4 KB (the budget of [agent mode](agent-mode.md)): the overloaded machines first, then
  the unreachable ones, one block per queue, the calm machines in one line; lines are dropped from the end when
  the budget is reached, and the last line says how many. Also what a bare `heavyq fleet` prints when heavyq detects
  a coding agent.

## Every ten minutes: cron or a systemd timer

There is nothing to run in the background. Refresh a report other agents read:

```
# crontab -e
*/10 * * * *  heavyq fleet --since 24h --md /srv/reports/fleet.md
```

or a systemd user timer (`~/.config/systemd/user/heavyq-fleet.service` and `.timer`; replace the paths):

```ini
# heavyq-fleet.service
[Unit]
Description=Refresh the heavyq fleet report

[Service]
Type=oneshot
ExecStart=/usr/local/bin/heavyq fleet --since 24h --md %h/reports/fleet.md
```

```ini
# heavyq-fleet.timer
[Unit]
Description=Refresh the heavyq fleet report every 10 minutes

[Timer]
OnBootSec=2min
OnUnitActiveSec=10min

[Install]
WantedBy=timers.target
```

`systemctl --user enable --now heavyq-fleet.timer`. A run with unreachable machines still writes the report and
exits 0, so one dead machine never stops the refresh.
