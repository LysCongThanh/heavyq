**A run is placed only where its tools exist.** Before `--remote auto`, a list or a named remote gets a run, heavyq asks
each remote candidate whether the run's tools resolve on the PATH a job gets there (the ssh PATH, a Mac's login-shell
PATH, and `remote.env_path` first): the command word (through `env`, `sh -c`, `bash -c`, a leading `cd dir &&`) and
whatever you declare with the new `--needs-tool tool[,tool]` or `needs_tools = [...]` on a `[[gate]]` (for the tools a
script file uses, such as `envsubst` or `initdb`). A remote that lacks one is skipped, with the reason in `why` and
`status`; with a single `--remote X` (or when every candidate lacks one) the run exits 2 before any code is pushed,
naming the missing tools and the remote's `env_path`. Answers are cached per remote in the state directory (10 minutes
found, 1 minute missing, reset when `env_path` changes), asked only by the run's scheduler: `why`, `status` and the hook
never touch the network. `heavyq doctor` lists which of go, node, npx, pnpm, python3, cargo and docker (and the
declared tools) resolve on each remote, and a run that exits 127 on a remote now prints one line naming the remote and
its `env_path`. See [docs/remote.md](docs/remote.md#placement-by-tools---needs-tool). Closes #148.
