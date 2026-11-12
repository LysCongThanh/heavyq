package cli

// The command table entry of `heavyq fleet` and its dispatch; the handler is in fleet_command.go.
func init() {
	registerCommand(commandSpec{
		Name:   "fleet",
		Order:  85,
		Config: cfgLoaded,
		Run:    func(inv *invocation) int { return fleetCommand(inv.Cfg, inv.args(), inv.Stdout, inv.Stderr) },
		Summary: "observe every machine and queue, read-only: load, RAM, top processes, overload, " +
			"waits and red runs of heavyq and of foreign queues, with a suggested worker cap",
		Synopsis: []string{"heavyq [--config FILE] fleet [--since 24h] [--timeout 15s] [--json | --agent] [--md FILE]"},
		Flags: []flagSpec{
			jsonFlag("print the report as JSON (schema/fleet.schema.json)"),
			{Long: "agent", Help: "print a compact digest under 4 KB (the default when heavyq detects a coding agent)"},
			{Long: "md", Value: "FILE", Path: "file", Help: "write a markdown report to FILE atomically (temp file + rename); prints only its path unless --json or --agent is given"},
			{Long: "since", Value: "DUR", Help: "the window of the queue statistics (default 24h, at least 1m)"},
			{Long: "timeout", Value: "DUR", Help: "per-machine probe timeout (default 15s); a machine that does not answer is shown unreachable"},
		},
		Notes: "Read-only and daemonless: run it from cron or a systemd user timer to refresh a markdown report (docs/fleet.md).\n" +
			"Other queues are described by [[foreign]] tables of the config; machines heavyq only watches by\n" +
			"[[remote]] observe_only = true. OVERLOAD means load per core of 1.5 or more, free RAM under 8%, or memory pressure of 25 or more.",
		Docs: "fleet.md",
	})
}
