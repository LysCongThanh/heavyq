// Package fleet observes every machine and every queue, read-only: the load,
// RAM and top processes of each machine (probed in parallel, over ssh for a
// remote), heavyq's own ledger and the history, live tickets and slot locks of
// foreign queues, folded into one Report that renders as text, JSON, markdown
// or a small agent digest. It never schedules and never writes to a queue.
package fleet

import "time"

// Schema is the version of the JSON report (docs/fleet.md, schema/fleet.schema.json).
const Schema = 1

// Report is everything `heavyq fleet` knows at one instant.
type Report struct {
	// Schema is the version of this format.
	Schema int `json:"schema"`
	// GeneratedAt is when the report was taken.
	GeneratedAt time.Time `json:"generated_at"`
	// Window is the period the per-queue statistics cover.
	Window Window `json:"window"`
	// Machines are the local machine, every [[remote]] (observe_only or not).
	Machines []Machine `json:"machines"`
	// Queues are heavyq's own queue (named "heavyq") and every [[foreign]] one.
	Queues []Queue `json:"queues"`
}

// Window is the period of the statistics.
type Window struct {
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
	Seconds int       `json:"seconds"`
}

// Machine is one machine as probed.
type Machine struct {
	Name string `json:"name"`
	// Role is "local", "remote" (heavyq may run there) or "observe_only".
	Role      string `json:"role"`
	Reachable bool   `json:"reachable"`
	// Error says why an unreachable machine is (ssh failed, timed out, ...).
	Error string `json:"error,omitempty"`

	Cores     int     `json:"cores"`
	Load1     float64 `json:"load1"`
	LoadRatio float64 `json:"load_ratio"` // load1 / cores
	FreeMB    int     `json:"free_mb"`
	TotalMB   int     `json:"total_mb,omitempty"`
	// Pressure is the Linux pressure stall information (avg10, "some"); nil when the machine has none.
	Pressure *Pressure `json:"pressure,omitempty"`
	// Overload is true when the documented rule (docs/fleet.md) trips; the reasons say which part.
	Overload        bool     `json:"overload"`
	OverloadReasons []string `json:"overload_reasons,omitempty"`
	// Top are the largest consumers by CPU or memory, command lines redacted.
	Top []Proc `json:"top"`
	// OutsideCPUPct and OutsideRSSMB add up the Top processes that belong to no queue ticket.
	OutsideCPUPct float64 `json:"outside_cpu_pct"`
	OutsideRSSMB  int     `json:"outside_rss_mb"`
	Slots         Slots   `json:"slots"`
	// Cap is the suggested number of workers per heavy slot; nil when the machine is unreachable.
	Cap *Cap `json:"cap,omitempty"`
}

// Pressure is /proc/pressure avg10 of the "some" line, in percent.
type Pressure struct {
	CPU    float64 `json:"cpu"`
	Memory float64 `json:"memory"`
	IO     float64 `json:"io"`
}

// Slots counts the slots of a machine and who holds the busy ones.
type Slots struct {
	// Heavy and Light are heavyq's own slots (0 on an observe_only machine).
	Heavy int `json:"heavy"`
	Light int `json:"light"`
	// ForeignHeavy and ForeignLight are the lock files of the foreign queues' slot_dir.
	ForeignHeavy int `json:"foreign_heavy"`
	ForeignLight int `json:"foreign_light"`
	// BusyBy counts the held slots by owner: "heavyq" or the name of a foreign queue.
	BusyBy map[string]int `json:"busy_by"`
}

// Cap is a suggested cap on the workers one slot's command should start
// (test runners, compilers: --maxWorkers, -j, GOMAXPROCS).
type Cap struct {
	Workers int    `json:"workers"`
	Reason  string `json:"reason"`
}

// Proc is one process of a machine's top list.
type Proc struct {
	PID       int     `json:"pid"`
	Ancestors []int   `json:"-"`
	Comm      string  `json:"comm"`
	Cmd       string  `json:"cmd,omitempty"` // redacted, cut
	Threads   int     `json:"threads"`
	CPUPct    float64 `json:"cpu_pct"`
	RSSMB     int     `json:"rss_mb"`
	CWD       string  `json:"-"`
	Queue     string  `json:"queue,omitempty"` // the queue whose ticket owns it; "" = outside every queue
	Lane      string  `json:"lane,omitempty"`
}

// Queue is one queue: its statistics over the window and its live tickets.
type Queue struct {
	Name string `json:"name"`
	// Kind is "heavyq" or "foreign".
	Kind string `json:"kind"`
	// Error says what could not be read (the other fields are then partial).
	Error string `json:"error,omitempty"`
	Stats Stats  `json:"stats"`
	// ByMachine are the same statistics per machine, busiest first.
	ByMachine []MachineStats `json:"by_machine"`
	Running   []Live         `json:"running"`
	Waiting   []Live         `json:"waiting"`
	// LongestWaits are the waiting tickets that have waited longest, longest first (at most 5).
	LongestWaits []Live `json:"longest_waits"`
	// Stale counts live-ticket files whose process is gone (not shown above).
	Stale int `json:"stale,omitempty"`
}

// MachineStats is Stats of one machine of a queue.
type MachineStats struct {
	Machine string `json:"machine"`
	Stats   Stats  `json:"stats"`
}

// Stats summarises the finished runs of a window.
type Stats struct {
	Runs     int     `json:"runs"`
	RunHours float64 `json:"run_hours"`
	WaitP50S float64 `json:"wait_p50_s"`
	WaitP90S float64 `json:"wait_p90_s"`
	WaitP95S float64 `json:"wait_p95_s"`
	RunP50S  float64 `json:"run_p50_s"`
	// PerHour is runs per hour of the window.
	PerHour float64 `json:"per_hour"`
	// Red are the runs that exited non-zero; Infra of them blame infrastructure
	// (ssh drop 255, killed 137, not found 127, the queue's infra_exits), Code the rest.
	Red       int     `json:"red"`
	Infra     int     `json:"infra"`
	Code      int     `json:"code"`
	RedRate   float64 `json:"red_rate"`
	InfraRate float64 `json:"infra_rate"`
	CodeRate  float64 `json:"code_rate"`
}

// Live is a running or waiting ticket.
type Live struct {
	Lane string `json:"lane"`
	Prio int    `json:"prio"`
	// Machine and Slot are known for a heavyq ticket that runs; "" for a foreign one.
	Machine string `json:"machine,omitempty"`
	Slot    string `json:"slot,omitempty"`
	// AgeS is how long it has run (running) or waited (waiting).
	AgeS float64 `json:"age_s"`
}
