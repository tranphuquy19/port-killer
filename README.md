# port-killer

[![CI](https://github.com/tranphuquy19/port-killer/actions/workflows/ci.yml/badge.svg)](https://github.com/tranphuquy19/port-killer/actions/workflows/ci.yml)
[![Release](https://github.com/tranphuquy19/port-killer/actions/workflows/release.yml/badge.svg)](https://github.com/tranphuquy19/port-killer/actions/workflows/release.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Lightweight desktop tool to find — and kill — the process holding a port.
Single static binary, ~5.3–5.7 MB, no runtime dependencies. Build environment
runs in Docker so nothing (Go, libs, sysdeps) is installed on your host.

| OS | Architectures | Data source |
|---|---|---|
| Linux | amd64, arm64, arm/v7 | `/proc/net/*` + `/proc/<pid>/fd` (no helper tools) |
| macOS | amd64, arm64 | `lsof` + `ps` (ship with macOS) |
| Windows | amd64, arm64 | `netstat -ano` + `tasklist` + `wmic` |

![dashboard](image.png)

## Features

- **Web dashboard** — stat cards (sockets / listening / established / yours),
  quick chips for common dev ports (3000, 5173, 4200, 8000, 8080, 5432, 6379,
  27017, …), instant text filter, flat & process-grouped views, color-coded
  state pills, and a tech-stack badge (JS / PY / GO / PG / RD / WB …) auto-detected
  from the process name.
- **Interactive console** (`-i`) — REPL with colored output (`text/tabwriter`,
  ANSI), built-in `top` / `info` / `kill` / `force` commands.
- **Per-process detail** — PID, command, full cmdline, exe, **cwd**, user, age
  (process start time), bound address, protocol, TCP state.
- **Kill** with SIGTERM (Kill) or SIGKILL (Force), confirmation dialog in the
  web UI.
- **No daemon, no install** — single binary, runs as the current user.

## Build (Docker only — nothing installed on host)

```bash
make build                    # host-native binary → ./bin/port-killer
make release                  # build all 7 targets → ./dist/<os>-<arch>/
make dist VERSION=v0.1.0      # release + tar.gz / zip per target
```

The Dockerfile takes `TARGETOS` / `TARGETARCH` / `TARGETVARIANT` build-args
and passes them to `go build`. With `CGO_ENABLED=0` every binary is fully
static — no libc, no runtime, no SDK on the host.

Manual one-off cross-build:

```bash
DOCKER_BUILDKIT=1 docker build \
  --build-arg TARGETOS=darwin \
  --build-arg TARGETARCH=arm64 \
  --target export --output ./out .
```

## Run

```bash
./bin/port-killer                        # web UI on http://127.0.0.1:7777
./bin/port-killer --bind 0.0.0.0:9000    # expose on LAN
./bin/port-killer -open=false            # don't auto-open browser
./bin/port-killer -i                     # interactive console
sudo ./bin/port-killer -i                # see/kill processes from other users
```

| Flag | Default | Notes |
|---|---|---|
| `--bind`, `-addr` | `127.0.0.1:7777` | listen address (`host:port`) |
| `-i`, `--interactive` | off | run REPL instead of web UI |
| `-open` | `true` | auto-open browser (web mode only) |
| `-version` | — | print version |

## Web UI

Quick chips jump to a port. The filter box narrows visible rows by command,
cwd, cmdline, user, or PID without re-querying. The **Grouped** view collapses
all sockets owned by the same PID into one card — handy for browsers and
language servers that bind dozens of ephemeral ports.

Keyboard: `/` focuses the filter, `r` refreshes.

## Interactive console

```text
┌──────────────────────────────────────────┐
│   port-killer · interactive mode         │
└──────────────────────────────────────────┘
type 'help' for commands · 'q' to quit

› 3000
PID    USER   COMMAND  PORT  PROTO  STATE   AGE     CWD
17984  chris  node     3000  tcp    LISTEN  2m 14s  /home/chris/Documents/...

› top 5
RANK  PID    USER   COMMAND  PORTS
#1    9569   chris  brave    5353, 33116, 34196, ...
#2    39309  chris  node     3001, 36968, ...

› kill 17984
✓ sent SIGTERM to pid 17984
```

| Command | Action |
|---|---|
| `<port>` | list processes bound to port (e.g. `3000`) |
| `all` | every visible socket |
| `top [N]` | top N processes by number of bound ports |
| `info <pid>` | full detail for one process |
| `kill <pid>` | SIGTERM |
| `kill -9 <pid>` / `force <pid>` | SIGKILL |
| `clear` | clear the screen |
| `help` / `?` | show help |
| `q` / `quit` / `exit` | exit |

ANSI colors are auto-disabled when stdout isn't a TTY, or when `NO_COLOR` is set.

## Permissions

The kernel only lets you map a socket → PID via `/proc/<pid>/fd` for processes
you own. As an unprivileged user you'll see sockets owned by other users with
PID `—` and the Kill button disabled. Run with `sudo` to see and kill anything.

## How it works

- **Linux** — reads `/proc/net/{tcp,tcp6,udp,udp6}` and walks `/proc/*/fd/*`
  for `socket:[<inode>]` symlinks. No `lsof` / `ss` needed. Process metadata
  comes from `/proc/<pid>/{cmdline,exe,cwd,stat,comm}`; age is `starttime`
  from `stat` plus `btime` from `/proc/stat`. Kill is `syscall.Kill`.
- **macOS** — shells out to `lsof -nP -iTCP -iUDP +c0` for sockets, then
  `ps -o lstart=,command=…` and a second `lsof -d cwd,txt` for enrichment.
  Kill is `syscall.Kill`.
- **Windows** — `netstat -ano` for socket→PID, `tasklist /FO CSV /NH /V` for
  command + user, `wmic process … /format:list` for cmdline/exe/started time.
  `wmic` is being phased out in newer Windows; if it's missing the
  cmdline/exe columns will simply be blank. Kill is `taskkill.exe /PID <pid>
  [/F]` — `Force` adds `/F`.
- Web UI assets are embedded via `go:embed`; same dashboard on every OS.

## Install

Pre-built static binaries are attached to every [GitHub
Release](https://github.com/tranphuquy19/port-killer/releases). Pick the
right archive for your OS/arch, extract, and run:

```bash
# Linux x86_64 example
curl -sL https://github.com/tranphuquy19/port-killer/releases/latest/download/port-killer-linux-amd64.tar.gz \
  | tar -xz
./port-killer-linux-amd64/port-killer
```

Verify integrity with `sha256sum -c SHA256SUMS.txt` (also attached to each
release).

## Contributing

PRs and issues welcome — see [CONTRIBUTING.md](CONTRIBUTING.md). The repo's
guarantee is "single static binary, stdlib only, no extra system tools at
runtime"; please respect that when proposing changes.

## Project layout

```
port-killer/
├── Dockerfile, Makefile, go.mod      # build env (Docker-only)
├── main.go                           # flags + HTTP server
├── interactive.go                    # REPL (stdlib only)
├── types.go                          # ProcessInfo (cross-platform)
├── ports_linux.go                    # /proc-based lookup
├── ports_darwin.go                   # lsof + ps
├── ports_windows.go                  # netstat + tasklist + wmic
├── kill_unix.go                      # syscall.Kill (linux/darwin)
├── kill_windows.go                   # taskkill.exe wrapper
└── web/{index.html,style.css,app.js} # embedded dashboard
```
