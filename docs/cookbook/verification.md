---
kind: cookbook
topic: verification
audience: contributors
---

# Verify Gust

All checks must run [headlessly](headless.md). Keep foreign binaries compile-only.

Use Go 1.26 or newer, Git, Make, Bash, the `file` utility and Zig 0.17.1. Run from the repository root. This checks formatting, vet, race detection and the real compiler adapter.

```sh
GUST_TEST_ZIG=zig make check
```

Run the CLI against a temporary copy of the four-target example. The script checks a clean rebuild, three hits after one embedded file changes, actual test execution, an AArch64 object, local execution and an intentional compiler error.

```sh
make smoke
```

If Zig 0.16 is installed as `zig16`, exercise the earlier runner and protocol as well.

```sh
scripts/headless.sh env GUST_TEST_ZIG=zig16 go test ./internal/zig
GUST_ZIG=zig16 make smoke
```

Use traces when reviewing performance. A correct executable alone cannot establish whether the cache was used or the compiler ran locally.

## Adding a check

When an outcome has a deterministic test, make it a repeatable assertion. Use the same entry point locally and in CI. Reserve manual inspection for properties the program cannot check. A measurable failure belongs in the test suite with its inputs, expected output and an informative failure message. See [the automation policy](../../AGENTS.md#deterministic-automation-is-the-default).
