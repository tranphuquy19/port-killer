# Contributing

Thanks for your interest! port-killer is a small tool with a tight scope —
that's a feature, not a bug. Issues and PRs are very welcome.

## Reporting bugs / requesting features

Please open an [issue](../../issues/new/choose). For bug reports, include:

- OS + arch (`port-killer -version` prints both)
- What you ran and what you expected
- Output of `port-killer -i`, `all` (or the relevant lookup) if applicable

## Local development

You **don't** need a Go SDK installed — every build path goes through Docker.

```bash
git clone https://github.com/tranphuquy19/port-killer.git
cd port-killer
make build                 # ./bin/port-killer
make run                   # build + launch the web UI
make release               # cross-compile all 7 targets → ./dist/
```

If you do have Go locally and prefer the faster path, the project is plain
`go build .` — no `go generate`, no codegen, no module tweaks needed.

## Code guidelines

- **Stdlib only.** No new third-party Go dependencies. The project's whole
  appeal is "5 MB single static binary" — let's not pile on.
- **No new system requirements.** macOS uses tools that ship with macOS
  (`lsof`, `ps`); Windows uses tools that ship with Windows (`netstat`,
  `tasklist`, `wmic`). Don't ask users to install anything.
- **Build tags are load-bearing.** Anything OS-specific lives in a file with
  a `//go:build <os>` constraint at the top. The cross-platform contract is
  in `types.go` (the `ProcessInfo` shape) and the `KillPID` / `SignalName`
  functions.
- **Run `gofmt -s -w .` before committing.**
- **Comments explain *why*, not *what*.** If a comment restates what the
  code already says, delete it.
- **No new files at the repo root.** Keep frontend assets under `web/`,
  workflow files under `.github/`.

## Pull request checklist

Before opening a PR:

- [ ] `go vet ./...` is clean
- [ ] `make build` and `make release` both succeed
- [ ] If you touched lookup logic for one OS, you've at least *thought
      about* the other two and noted any caveats in the PR description
- [ ] You haven't introduced a new dependency

The CI workflow runs vet, builds the host binary, smoke-tests the API, and
cross-builds for all 7 release targets. PRs that don't pass CI won't be
merged.

## Cross-platform notes

Each platform has its own port-lookup file:

| File | Mechanism |
|---|---|
| `ports_linux.go` | Reads `/proc/net/*` and walks `/proc/<pid>/fd` |
| `ports_darwin.go` | Shells out to `lsof` and `ps` |
| `ports_windows.go` | Shells out to `netstat`, `tasklist`, `wmic` |

If `wmic` disappears in newer Windows versions, the right replacement is
PowerShell's `Get-CimInstance Win32_Process`. PRs welcome.

## License

By contributing, you agree that your contributions will be licensed under
the [MIT License](LICENSE).
