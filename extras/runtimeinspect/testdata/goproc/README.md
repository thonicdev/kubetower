# /proc fixtures for the Go process view

`read.txt` is what `goProcReadScript` printed for a running Go server with no pprof (the sample program of
`../gobuild/README.md`, built with Go 1.25), with three edits:

- `exe`, `comm` and `PPid` are replaced, so no path of the machine it ran on is kept;
- the `net` lines of other processes on that machine are removed, and two are added for sockets of other inodes
  (`10.0.2.1:8080` to `10.0.2.2:50000`, and a `tcp6` listener on port 80), to show they are left out;
- the process's own listener on `127.0.0.1` is kept as it was.
