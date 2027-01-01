---
kind: design
topic: test coverage for a change
audience: contributors
status: implemented
---

# Check which changes the tests exercised

## Goal

Review test gaps and documentation checks for each PR. Keep the compiler, launcher and release binaries unchanged.

## Current behavior

The [handbook tests](../docs_test.go) check documented commands, settings, trace events, targets, packages and links. [The wrapper fixture](../../internal/traditional/run_test.go) now retains the coverage directory to avoid [instrumentation warnings](../research/go-1.27.md#measuring-changed-code).

## Design

Use an atomic Go test profile and the added line ranges in a zero-context diff. Count a block's statements once whenever it intersects an added range. For cross-package profiles, combine records by filename and both line and column endpoints. Each block is covered if any test binary exercised it. List uncovered ranges in source order. Separate unavailable profiles and changes outside measured statements from covered code.

## Settings

`make coverage` runs the suite including documentation tests. Select the comparison revision with `BASE`. CI uses the PR merge base. The report can require full coverage explicitly.

## Failure handling

Fail on unsuccessful tests, bad Git revisions and malformed input. Strict mode also rejects uncovered or unmeasured changed Go files. Keep raw program diagnostics intact.

## Implementation steps

1. Restore the coverage directory for instrumented subprocesses.
2. Report affected blocks in a single pass over the profile.
3. Run headlessly in CI and document reproduction.

## Checks

Test overlapping hunks, deletes, missing profiles, partial and full coverage, invalid inputs and strict status. Exercise the repository's real handbook and subprocess tests.

## Measurement

The [profile benchmark](../../scripts/changecheck/main_test.go) scans 12,001 records with one changed file. On a Ryzen 9 7950X with Go 1.27.5 and one CPU, the median of five 500 ms runs fell from 6.36 ms with regular expression submatches to 0.86 ms with in-place parsing and duplicate handling (7.4×). Allocations fell from 2,884,626 to 4,560 bytes per report (99.84% less). These numbers exclude compilation and test execution.

## Out of scope

Go block coverage does not establish path coverage, external binary execution or the quality of assertions. Keep the compiler, worker and release checks.
