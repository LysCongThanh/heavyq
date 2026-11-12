**`heavyq retarget <ticket|pid> --remote WHERE`.** Move a waiting ticket to other machines without cancelling and
submitting it again. `WHERE` is anything `--remote` takes (`local`, `auto`, a remote, an ordered list `a,b`); the
ticket keeps its place and re-plans on its next poll, like `reprio`. It fails closed with exit 2 and the reason:
an unknown machine or malformed list, a ticket that is already running or finished, and a ticket with no commit to
ship (submitted to run in place: `--remote local`, uncommitted changes, `--needs`, `--need-gh`), which never
moves to a remote because a remote run is an exact committed tree; tickets now record the `repo@sha` they would
ship. A ticket whose pinned `--ref` or `--with` siblings no longer match the work tree refuses `local` itself and
keeps its machines. A paused machine is accepted with a note and admits nothing until `heavyq resume`. The
dashboard API has `POST /api/v1/tickets/{id}/retarget` under `--control`. See
[docs/remote.md](docs/remote.md#moving-a-waiting-ticket-heavyq-retarget).
