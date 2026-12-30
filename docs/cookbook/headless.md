---
kind: cookbook
topic: headless testing
audience: contributors, agents
---

# Keep tests off the desktop

**Run all development and verification work headlessly.** A foreign executable can start a GUI even when its parent is a terminal command. On Linux, the kernel's binary format handlers can launch Wine automatically when a process tries to execute a Windows program. A temporary home directory alone still leaves the desktop connection available.

## Normal tests

Use the wrapper for ad hoc checks. It disconnects the X11, Wayland and desktop session variables, selects dummy SDL drivers and gives the command a private runtime directory and Wine prefix. Make's test targets and the Zig smoke script use the wrapper automatically.

```sh
scripts/headless.sh go test ./...
```

## Resource limits

On Linux with a systemd user session, the wrapper also confines the command to its own scope. The defaults are a quarter of the machine's memory, 1 GiB of swap and 4,000 processes and threads. If a command exceeds the memory limit, only that scope is killed. When the wrapper exits, it kills everything still running in the scope, including detached processes.

**Never run a test binary outside this wrapper if it can start processes.** A test once restarted its own executable without end and exhausted the machine's memory.

Set `GUST_HEADLESS_MEMORY` or `GUST_HEADLESS_TASKS` to change a limit for one command.

```sh
GUST_HEADLESS_MEMORY=4G scripts/headless.sh go test ./internal/fleet
```

Without a systemd user session, the wrapper runs the command without these limits.

## Cross-compilation

Compile foreign targets without running them. Inspect the files with a format reader. For example, use this check from the project root after building Gust.

```sh
out=$(mktemp -d)
scripts/headless.sh bin/gust --local zig build-exe examples/zig/src/north.zig -target x86_64-windows-gnu -femit-bin="$out/north.exe"
file "$out/north.exe"
```

Expect a PE executable. Never use `zig run`, `zig build run`, executing `zig test` or a direct launch of a Windows artifact for these checks. Use `--test-no-exec` for a test binary. No Wine session is needed to inspect output.

## When a compositor is essential

Use the explicit **headless** backend of Gamescope with the same wrapper. This example verifies that a nested command can start. The wrapper never retries with a visible backend if Gamescope is unavailable.

```sh
scripts/headless.sh --gamescope true
```

If a graphical test cannot run headlessly, stop that test and report what could not be verified. Do not attach to the owner's desktop. These constraints apply to our checks. Gust leaves the environment of the user's own local applications alone.
