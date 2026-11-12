package fleet

import "github.com/LysCongThanh/heavyq/internal/remote"

// The fleet probe is ONE script, run through the machine's transport (ssh for a
// remote, `sh -c` for this machine), so a machine costs one connection. It
// first runs remote.ProbeScript unchanged (load, free RAM, cores, heavyq slot
// locks; macOS included), then prints what only the fleet report needs:
//
//	fleet-mem <total_mb>                    Linux: MemTotal
//	fleet-psi <cpu> <memory> <io>           Linux pressure (some, avg10); "-" where unavailable
//	fleet-dir <TAB> path                    a foreign slot dir (of the ":"-separated list), then
//	fleet-slot <TAB> name <TAB> 0|1         one per *.lock file in it
//	fleet-proc <TAB> pid <TAB> ancestors <TAB> cpu% <TAB> threads <TAB> rss_kb <TAB> comm <TAB> cwd <TAB> cmdline
//
// Everything is read-only. Foreign slot locks are looked up in /proc/locks by
// inode, so no lock of another queue is ever taken (macOS has no /proc/locks and
// tries the lock for an instant, as heavyq does for its own). CPU is measured
// over one second from two /proc/*/stat samples (Linux) and is ps(1)'s figure
// elsewhere. Args: <work_dir> <foreign slot dirs, ":"-separated, or -> <top N> <pids always listed, ","-separated, or -> <slot names...>.
const fleetScriptTail = `
export LC_ALL=C
OS=$(uname -s 2>/dev/null)
if [ "$OS" = Linux ]; then
t=$(awk '/^MemTotal:/ {printf "%d", $2/1024}' /proc/meminfo 2>/dev/null)
echo "fleet-mem ${t:--}"
psi() { awk '/^some/ {for (i=2;i<=NF;i++) if ($i ~ /^avg10=/) {sub("avg10=","",$i); print $i}}' "/proc/pressure/$1" 2>/dev/null; }
pc=$(psi cpu); pm=$(psi memory); pi=$(psi io)
echo "fleet-psi ${pc:--} ${pm:--} ${pi:--}"
fi
if [ "$F" != "-" ]; then
IFS=: read -ra dirs <<< "$F"
for d in "${dirs[@]}"; do
[ -d "$d" ] || continue
printf 'fleet-dir\t%s\n' "$d"
for f in "$d"/*.lock; do
[ -e "$f" ] || continue
n=${f##*/}; n=${n%.lock}; busy=0
if [ -r /proc/locks ]; then
ino=$(stat -c %i "$f" 2>/dev/null)
awk -v i="$ino" '$2=="FLOCK" {split($6,a,":"); if (a[3]==i) f=1} END {exit f?0:1}' /proc/locks 2>/dev/null && busy=1
elif command -v perl >/dev/null 2>&1; then
perl -MFcntl=:flock -e 'open(F,"<",$ARGV[0]) or exit 2; exit(flock(F,LOCK_EX|LOCK_NB)?0:1)' "$f" 2>/dev/null
[ $? -eq 1 ] && busy=1
fi
printf 'fleet-slot\t%s\t%s\n' "$n" "$busy"
done
done
fi
if [ "$OS" = Linux ] && [ -r /proc/self/stat ]; then
pg=$(getconf PAGESIZE 2>/dev/null || echo 4096)
a=$(cat /proc/[0-9]*/stat 2>/dev/null); sleep 1; b=$(cat /proc/[0-9]*/stat 2>/dev/null)
tbl=$(printf '%s\n--\n%s\n' "$a" "$b" | awk -v pg="$pg" -v n="$N" -v want="$WATCH" "$LINUX_AWK")
else
tbl=$(ps -Ao pid=,ppid=,pcpu=,rss=,comm= 2>/dev/null | awk -v n="$N" -v want="$WATCH" "$PS_AWK")
fi
echo "$tbl" | while read -r pid anc cpu thr rss comm; do
[ -n "$pid" ] || continue
cwd=""
if [ -r "/proc/$pid/cmdline" ]; then
cwd=$(readlink "/proc/$pid/cwd" 2>/dev/null)
cmd=$(tr '\0\t\n' '   ' < "/proc/$pid/cmdline" 2>/dev/null)
else
cmd=$(ps -o command= -p "$pid" 2>/dev/null | tr '\t\n' '  ')
fi
cmd=${cmd:0:240}
[ "$anc" = "-" ] && anc=""
printf 'fleet-proc\t%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$pid" "$anc" "$cpu" "$thr" "$rss" "$comm" "$cwd" "$cmd"
done
exit 0
`

// awkTop picks the n busiest processes by CPU and the n largest by RSS from the
// arrays cm (comm), cpu, rss, thr and ppid, and prints "pid ancestors cpu
// threads rss_kb comm" for each, ancestors being a comma list (at most 12) or "-".
const awkTop = `
function emit(p,   a, chain, i) {
  a = ppid[p] + 0; chain = ""
  for (i = 0; i < 12 && a > 0; i++) { chain = chain (chain == "" ? "" : ",") a; a = (a in ppid) ? ppid[a] + 0 : 0 }
  printf "%s %s %.1f %d %d %s\n", p, (chain == "" ? "-" : chain), cpu[p], thr[p], rss[p], cm[p]
}
END {
  for (k = 0; k < 2; k++) {
    for (r = 0; r < n; r++) {
      best = ""; bv = 0
      for (p in cm) { if (p in used) continue; v = (k == 0 ? cpu[p] : rss[p]); if (v > bv) { bv = v; best = p } }
      if (best == "") break
      used[best] = 1; emit(best)
    }
  }
  nw = split(want, ws, ",")
  for (i = 1; i <= nw; i++) if ((ws[i] in cm) && !(ws[i] in used)) { used[ws[i]] = 1; emit(ws[i]) }
}
`

// awkLinux reads two samples of every /proc/<pid>/stat separated by a "--"
// line. The command name sits between the first "(" and the last ")"; after it
// field 3 (state) is f[1], so ppid is f[2], utime f[12], stime f[13], threads
// f[18] and the resident set (pages) f[22]. USER_HZ is 100, so ticks gained in
// one second are percent of a CPU.
const awkLinux = `
/^--$/ { pass = 2; next }
BEGIN { pass = 1 }
{
  if (!match($0, /\)[^)]*$/)) next
  q = RSTART; s = index($0, "("); pid = substr($0, 1, s - 2) + 0
  if (split(substr($0, q + 2), f, " ") < 22) next
  tk = f[12] + f[13]
  if (pass == 1) { t1[pid] = tk; next }
  ppid[pid] = f[2]; thr[pid] = f[18]; rss[pid] = f[22] * pg / 1024; cm[pid] = substr($0, s + 1, q - s - 1)
  cpu[pid] = (pid in t1) ? tk - t1[pid] : 0
}
` + awkTop

// awkPS reads `ps -Ao pid=,ppid=,pcpu=,rss=,comm=` (macOS, or Linux without /proc).
const awkPS = `
{
  p = $1; ppid[p] = $2; cpu[p] = $3 + 0; rss[p] = $4 + 0; thr[p] = 0
  c = $5; for (i = 6; i <= NF; i++) c = c " " $i
  cm[p] = c
}
` + awkTop

// fleetScript is what ProbeMachine runs: the heavyq probe, then the fleet tail.
func fleetScript() string {
	return `P=` + remote.ShellQuote(remote.ProbeScript) +
		"\nLINUX_AWK=" + remote.ShellQuote(awkLinux) +
		"\nPS_AWK=" + remote.ShellQuote(awkPS) +
		"\nW=\"$1\"; F=\"$2\"; N=\"$3\"; WATCH=\"$4\"; shift 4\n" +
		`bash -c "$P" heavyq "$W" "$@"` + "\n" + fleetScriptTail
}
