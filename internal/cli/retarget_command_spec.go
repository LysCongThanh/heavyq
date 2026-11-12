package cli

// The command table entry of `heavyq retarget` and its dispatch; the handler is retarget_command.go.
func init() {
	registerCommand(commandSpec{
		Name:     "retarget",
		Order:    105,
		Config:   cfgLoaded,
		Run:      func(inv *invocation) int { return retargetCommand(inv.Cfg, inv.args(), inv.Stdout, inv.Stderr) },
		Summary:  "change the machines a waiting ticket may run on",
		Synopsis: []string{"heavyq [--config FILE] retarget <ticket|pid> --remote WHERE"},
		Flags: []flagSpec{
			{Long: "remote", Value: "WHERE", Help: "local | auto | <remote name> | a,b (first that fits), as for a run"},
		},
		Notes: "The ticket keeps its place in the queue and re-plans on its next poll. Only a waiting ticket moves, and only to\n" +
			"a remote when it recorded a commit to ship; a ticket submitted to run in place must be submitted again.\n" +
			"A paused machine is accepted and admits nothing until `heavyq resume`. A refusal exits 2.",
		Docs: "queue.md",
	})
}
