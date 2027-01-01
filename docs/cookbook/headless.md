---
kind: cookbook
topic: headless testing
audience: contributors, agents
---

# Keep tests off the desktop

**Run all development and verification headlessly.** Foreign binaries can launch GUIs or trigger Linux `binfmt_misc` Wine handlers; a temporary `$HOME` alone still exposes the desktop session.

## Normal tests

`scripts/headless.sh` clears X11/Wayland/desktop vars, sets dummy SDL drivers, and isolates runtime dir and Wine prefix (Make test targets and `zig-smoke.sh` use it automatically):

```sh
scripts/headless.sh go test ./...
```

## Resource limits

On Linux with a systemd user session, the wrapper confines commands to a dedicated scope (defaults: 25% host RAM, 1 GiB swap, 4,000 PIDs/threads). Exceeding memory kills only that scope; exiting kills all remaining processes, including detached ones.

**Never run a process-spawning test binary outside this wrapper** (prevents runaway OOMs). Override per command with `GUST_HEADLESS_MEMORY` or `GUST_HEADLESS_TASKS`:

```sh
GUST_HEADLESS_MEMORY=4G scripts/headless.sh go test ./internal/fleet
```

Without a systemd user session, the command runs without cgroup limits.

## Cross-compilation

Compile foreign targets without executing them and inspect via `file` (never run `zig run`, `zig build run`, or Windows artifacts; use `--test-no-exec` for test binaries; no Wine needed):

```sh
out=$(mktemp -d)
scripts/headless.sh bin/gust --local zig build-exe examples/zig/src/north.zig -target x86_64-windows-gnu -femit-bin="$out/north.exe"
file "$out/north.exe"
```

## When a compositor is essential

Use Gamescope's explicit **headless** backend via the wrapper (never retries visibly if unavailable):

```sh
scripts/headless.sh --gamescope true
```

If a graphical check cannot run headlessly, stop and report the gap without attaching to the desktop. These constraints apply to Gust's checks only, not user applications.
