---
kind: cookbook
topic: supporting a new Zig version
audience: contributors, agents
---

# Support a new Zig version

Gust reads Zig's compiler protocol, so every new version has to be checked before its results may be cached. Until then Gust runs that version uncached, which is safe.

| Kind of version | Work |
| --- | --- |
| Patch release, such as 0.17.2 | Checksum, tests, documentation. The version check already accepts it |
| New minor release, such as 0.18.0 | Everything on this page |
| Development version | None. It stays uncached |

## 1. Read what changed

Read the [release notes](https://ziglang.org/download/) in full. Look for changes to the build runner, the compiler's `--listen` protocol, command-line options, package directories, `zig env` and output file names. Record the findings in a [research note](../templates/research.md).

## 2. Get the compiler

Download the official Linux x86-64 archive and compare its SHA-256 with the one in Zig's [download index](https://ziglang.org/download/index.json). Install it beside the existing versions under its own name, such as `zig18`.

## 3. Update the code

| What | Where |
| --- | --- |
| Accepted versions | `versionPattern` in [tool.go](../../internal/zig/tool.go) |
| Finding the build runner | `Runner` in [tool.go](../../internal/zig/tool.go) |
| Compiler messages | [protocol.go](../../internal/zig/protocol.go) |
| Known options and their effect | [plan.go](../../internal/zig/plan.go) |
| CPU query | [native.zig](../../internal/zig/native.zig) |
| Archive checksum for workers | `pinned` in [toolchain.go](../../internal/worker/toolchain.go) |
| Paths in worker replies | `checkReply` in [wire.go](../../internal/worker/wire.go) |
| Test options per version | [fleetcheck](../../scripts/fleetcheck/main.go) |

An unknown message or option must lead to a pass-through, never to a guess.

The compiler that builds Gust's own shim is a separate choice. Change it in [build.sh](../../scripts/build.sh), CI and the release checks together, in its own commit.

## 4. Test it

Replace `zig18` with the name of the new compiler. These checks can be slow, so run them [in the background](../../AGENTS.md#background-work).

```sh
scripts/headless.sh env GUST_TEST_ZIG=zig18 go test -race -count=1 ./internal/zig
```

```sh
GUST_ZIG=zig18 make smoke
```

```sh
scripts/headless.sh env GUST_ZIG=zig18 go run ./scripts/fleetcheck
```

Then repeat the same three with every version that is already supported.

## 5. Test it on real workers

This installs the new version on the enrolled machines and compares it with yours.

```sh
GUST_ZIG=zig18 gust workers check
```

```sh
scripts/headless.sh env GUST_ZIG=zig18 go run ./scripts/fleetcheck --live
```

A `different compiler or standard library` message means that the local copy is not the official build.

## 6. Measure it

Compare the new version with and without Gust, as described in [measuring performance](performance.md). A faster Zig can make some of Gust's work unnecessary.

## 7. Update the documentation

Change the supported versions in the [README](../../README.md#compatibility), the [command line contract](../contracts/cli.md#eligibility), the [Zig worker design](../designs/zig-workers.md) and the [changelog](../../CHANGELOG.md).

## Dropping a version

Remove support only in a release that says so. Keep the two newest minor versions of Zig.
