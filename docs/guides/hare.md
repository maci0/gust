---
kind: guide
topic: distributing one Hare program
audience: users, contributors
---

# Build one Hare executable from modules

**Hare can compile independent modules for one program at the same time.** If your project already has independent modules, no source edits are needed. A worker can run `harec` to produce type definitions and intermediate code. QBE can then produce assembly on a worker. Your machine assembles the results and links one executable.

| Step | Input | Where the output goes |
| --- | --- | --- |
| Compile a module with `harec` | Hare source files and the definitions of imported modules | The worker returns type definitions for dependent modules and intermediate code for QBE. |
| Generate assembly with QBE | One module's intermediate code | The worker returns assembly instructions to your machine. |
| Assemble and link locally | Assembly from every required module | The assembler turns each part into an object file (`.o`). The linker combines them into one executable, `north` in the example. |

The compiler and QBE steps for one module run in order. Other modules can progress on different workers when their own inputs are ready.

## In your project

Use Linux x86-64, Hare and harec 0.26.3, QBE 1.3 and GNU binutils. [Set up Gust and two trusted workers](README.md#set-up-the-examples) with Linux x86-64 and Bubblewrap. Gust sends the required tools, sources and imported definitions.

If a single module dominates the build, move independent features into their own module directories. Export the functions used by the caller and add a `use` declaration for each module. Put common definitions in a module both can import. Extra files within one module still compile together. A chain of imports makes each compiler wait for the previous module's definitions.

Keep your usual flags and module search path. Run your existing tests with plain Hare after reorganizing. From the main module directory, this allows two parallel jobs and uses local slots first.

```sh
gust --trace hare build -j2
```

## Try the example

From the Gust checkout, build just [north](../../examples/hare/cmd/north/main.ha). It imports [compass](../../examples/hare/compass/compass.ha), which exports `announce` and imports `fmt`. The compiler must respect that chain, but independent dependencies of the program can run side by side.

```sh
cd examples/hare &&
gust --trace hare build -j2 -R -o north cmd/north &&
./north
```

## Verify the build

Stay in `examples/hare`. This Bash check uses `jq`, prefers workers and allows one job per worker. It compares a plain build with a distributed build using the same private `HARECACHE` path because [Hare can embed the path](../reports/hare.md). For your project, use the same main module and flags in both builds and adapt the output check.

```sh
(
    set -e
    work=$(mktemp -d)
    trap 'rm -rf "$work"' EXIT
    export HARECACHE="$work/hare" GUST_CACHE_DIR="$work/gust"
    hare build -j2 -R -o "$work/plain" cmd/north
    mv "$HARECACHE" "$work/previous"
    GUST_ROUTE=remote GUST_WORKER_SLOTS=1 \
        gust --trace=json hare build -j2 -R -o "$work/wrapped" cmd/north 2>"$work/trace" ||
        { cat "$work/trace" >&2; exit 1; }
    cmp "$work/plain" "$work/wrapped"
    test "$("$work/wrapped")" = north
    jq -r 'select(.command == "harec") |
        [.name // "main", .event, .worker, .cached, .reason] | @tsv' "$work/trace"
    jq -es '[.[] | select(.event == "remote" and .command == "harec" and .cached == false) |
        .worker] | unique | length >= 2' "$work/trace"
)
```

The rows give module, route, worker, cache status and any local reason. A final `true` means at least two workers compiled modules. A `remote` row with `cached=true` used an existing worker result. A warm native Hare cache can skip Gust entirely.

At `a37cdc7`, two offline workers completed 27 `harec` and 27 QBE jobs with no hits. The binary matched plain Hare and printed `north`. [Live placement](../reports/hare.md#public-project-on-four-sortie-workers) also covered one upstream program on four machines.

## Limits

Explicit compiler settings such as `HAREC`, `QBE`, `HARECFLAGS` and `QBEFLAGS` preserve the original driver. Unsupported inputs and worker failures fall back locally. [Hare run and test](../cookbook/traditional.md#hare) stay local.
