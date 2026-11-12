**A ticket that waits now follows edits of the config file.** A waiting `heavyq` kept the config it was started
with, while `status` and `why` read the file afresh, so after you added a heavy slot or raised `max_load_ratio` they
said "starts on the next poll" for a ticket that could not start, and every later ticket queued behind it. The
waiter now checks the file on each poll (modification time and size) and picks up a changed one. A file that does
not parse or validate, or that is gone, is ignored: the waiter keeps the last good config and reports it once.
Turn order is unchanged. See [Editing the config while tickets wait](docs/configuration.md#editing-the-config-while-tickets-wait).
