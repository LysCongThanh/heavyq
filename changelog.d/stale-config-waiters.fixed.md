**A waiting ticket follows an edited config, and `status`/`why` no longer promise a start it cannot make.** A
waiting ticket read `config.toml` once when it was queued, so a slot added or a limit raised while it waited never
reached it: `status` and `why`, which read the file afresh, showed the slot free and said the ticket "starts on the
next poll", while it kept waiting for the slot it started with, and every later ticket waited behind it. Waiting
tickets now reread the file on every poll and schedule with it as soon as it changes. A file that does not load, is
gone, or drops a machine or pool the ticket needs is reported once and the last good config stays. Each ticket
publishes the config it schedules with, and when that is not the config `status` reads, `status`, `why`, `top` and
the dashboard say so (`free under this config; its heavyq waits with another one`) instead of promising a start. See
[configuration](docs/configuration.md#editing-the-config-while-tickets-wait).
