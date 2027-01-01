---
kind: guide
topic: distributing one Go program
audience: users, contributors
---

# Build one Go executable from packages

**Go can compile independent packages at the same time.** If your command already imports independent packages, it needs no source changes. Each package waits for its imports to finish. Go links all the packages into one executable on your machine.

| Machine | Input | What it produces |
| --- | --- | --- |
| Worker A | Source files for `internal/parser` and its imports' compiled interfaces | Returns a Go package archive (`.a`) for the parser. |
| Worker B | Source files for `internal/renderer` and its imports' compiled interfaces | Returns a package archive for the renderer. |
| Your machine | Both archives and the compiled `main` package | The Go linker combines them and the other dependencies into one executable. |

An archive contains compiled code and information that lets other packages use exported names. Gust verifies each result and returns it to the local Go build. Go manages the archive paths and passes them to dependent compiler calls.

## In your project

Use Go 1.27 on Linux amd64. [Set up Gust and two trusted workers](README.md#set-up-the-examples) with Linux amd64 and Bubblewrap. Gust transfers the static compiler, assembler and required inputs.

If everything is in `package main`, two source files still share one compilation. To expose useful work in parallel, choose two substantial features that can compile independently.

1. Move each into its own directory, such as `internal/parser` and `internal/renderer`. Give each directory its own package and export the functions the command calls.
2. Import both packages from `main`. Keep shared types in a third package both can import. If the renderer imports the parser, it must wait for the parser.
3. Run your usual tests with plain Go. Check initialization order and package-level state when moving code between packages.

Prefix your existing build with `gust`. From a command directory, a build that already uses `-trimpath` can allow two parallel jobs with `-p 2`. Keep the same flags in the plain comparison. `-trimpath` changes embedded paths and Gust never adds it.

```sh
gust --trace go build -trimpath -p 2 .
```

## Try the example

[Gust's own command](../../cmd/gust/main.go) uses [the C3 planner](../../internal/c3compile) and [the Zig planner](../../internal/zig) through its build coordinator. Separate workers can compile the planners. From the Gust checkout, build that one command. By default Gust uses local slots first.

```sh
gust --trace go build -trimpath -p 2 -o bin/go-example ./cmd/gust
```

## Verify the build

Use Bash and `jq` from the Gust checkout. For your project, replace both occurrences of `./cmd/gust` with your command package. This comparison uses a fresh Go cache for the worker build, prefers workers and allows one job per worker. It leaves your existing cache intact and checks the final binary against plain Go.

```sh
(
    set -e
    work=$(mktemp -d)
    trap 'rm -rf "$work"' EXIT
    go build -trimpath -p 2 -o "$work/plain" ./cmd/gust
    GOCACHE="$work/go" GUST_ROUTE=remote GUST_WORKER_SLOTS=1 \
        gust --trace=json go build -trimpath -p 2 -o "$work/wrapped" ./cmd/gust 2>"$work/trace" ||
        { cat "$work/trace" >&2; exit 1; }
    cmp "$work/plain" "$work/wrapped"
    jq -r 'select(.event == "remote" and .command == "go compile") |
        [.worker, .package, .cached] | @tsv' "$work/trace"
    jq -es '[.[] | select(.event == "remote" and .command == "go compile" and .cached == false) |
        .worker] | unique | length >= 2' "$work/trace"
)
```

The columns show worker, package and cache status. A final `true` means at least two workers actually compiled packages. A worker can reuse a result even with a fresh client cache. If the check prints `false`, look for `cached=true` rows, a single available worker or a `local` event in the [Go trace](../cookbook/traditional.md#go-packages).

On Linux amd64 with Go 1.27.5, this comparison at `a37cdc7` produced 22 uncached package compiles across two local worker stand-ins and a byte-identical executable. [Offline tests](../cookbook/development.md#go-package-workers) cover changes, diagnostics and worker loss.

## Limits

Gust can distribute eligible `compile` and `asm` calls. Standard library compilation, cgo, links, untrimmed builds and builds using a custom `-toolexec` stay local. A warm Go cache can satisfy the build before any compiler runs. The [smaller example](../../examples/go) demonstrates assembly and embedded data, but its two packages depend on each other.
