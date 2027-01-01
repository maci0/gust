---
kind: cookbook
topic: supporting a new Zig version
audience: contributors, agents
---

# Support a new Zig version

New Zig versions pass through uncached until verified against Gust's protocol assumptions:

| Release kind | Required work |
| --- | --- |
| Patch (e.g., 0.17.2) | Checksum, tests, docs (version regex already accepts it) |
| Minor (e.g., 0.18.0) | Full checklist below |
| Dev build | None (stays uncached) |

## 1. Read what changed

Review [Zig release notes](https://ziglang.org/download/) for build runner, `--listen` protocol, CLI flags, package dirs, `zig env`, and output naming changes; record in a [research note](../templates/research.md).

## 2. Get the compiler

Download the official Linux x86-64 archive, verify SHA-256 against [Zig's download index](https://ziglang.org/download/index.json), and install side-by-side (e.g., `zig18`).

## 3. Update the code

| Area | Location |
| --- | --- |
| Accepted versions & build runner | `versionPattern`, `Runner` in [tool.go](../../internal/zig/tool.go) |
| Compiler messages | [protocol.go](../../internal/zig/protocol.go) |
| Options & action planning | [plan.go](../../internal/zig/plan.go) |
| Host CPU query | [native.zig](../../internal/zig/native.zig) |
| Worker archive checksum | `pinned` in [toolchain.go](../../internal/worker/toolchain.go) |
| Worker reply paths | `checkReply` in [wire.go](../../internal/worker/wire.go) |
| Version test flags | [fleetcheck](../../scripts/fleetcheck/main.go) |

Unknown messages or flags must pass through, never guess. Upgrading the compiler that builds Gust's shim is a separate commit updating [build.sh](../../scripts/build.sh), CI, and release checks together.

## 4. Test it

Run [in the background](../../AGENTS.md#background-work) for the new version (`zig18`) and every already-supported version:

```sh
scripts/headless.sh env GUST_TEST_ZIG=zig18 go test -race -count=1 ./internal/zig
GUST_ZIG=zig18 make smoke
scripts/headless.sh env GUST_ZIG=zig18 go run ./scripts/fleetcheck
```

## 5. Test it on real workers

`different compiler or standard library` indicates the local Zig is not the official build:

```sh
GUST_ZIG=zig18 gust workers check
scripts/headless.sh env GUST_ZIG=zig18 go run ./scripts/fleetcheck --live
```

## 6. Measure it

Benchmark against plain Zig per [performance.md](performance.md).

## 7. Update the documentation

Update [README](../../README.md#compatibility), [cli.md](../contracts/cli.md#eligibility), [zig-workers.md](../designs/zig-workers.md), and [CHANGELOG.md](../../CHANGELOG.md).

## Dropping a version

Drop support only in an announcing release; keep the two newest minor Zig versions.
