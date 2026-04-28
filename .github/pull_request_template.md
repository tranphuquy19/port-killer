<!--
Thanks for the PR! Keep it short — link to an issue if there is one,
otherwise describe what changes and why.
-->

## What & why

<!-- One or two sentences. -->

## Cross-platform impact

- [ ] Linux (`ports_linux.go`)
- [ ] macOS (`ports_darwin.go`)
- [ ] Windows (`ports_windows.go`)
- [ ] N/A — no platform-specific code touched

## Checklist

- [ ] `gofmt -s -w .` is clean
- [ ] `go vet ./...` passes
- [ ] `make build` succeeds
- [ ] No new third-party Go dependencies
- [ ] No new system tools required at runtime
