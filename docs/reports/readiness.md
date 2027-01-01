---
kind: report
topic: Evidence and release blockers after Gust 0.10.1
audience: users, contributors
date: 2027-01-01
---

# Roadmap review after 0.10.1

The published version at review time was [0.10.1](https://github.com/ywy50/gust/releases/tag/v0.10.1). The following checks cover later commits on the main branch. No 0.11 release is implied.

## Verification record

| Scope | Reproduction and result |
| --- | --- |
| Linux x86-64, Go 1.27.5 | [Compiler integration](https://github.com/ywy50/gust/pull/64), [build tools](https://github.com/ywy50/gust/pull/67) and [cancellation fix](https://github.com/ywy50/gust/pull/68) passed release rehearsal and the three packaged smoke checks on Linux arm64 and macOS arm64 and amd64. The [merged build](https://github.com/ywy50/gust/actions/runs/53147203339) passed on `0a1055b`. |
| Tests | `make check` passed. The ordinary `make coverage` suite measured 62.6% of repository statements. Relative to `891f1cb`, [changed-block checking](../cookbook/verification.md#review-test-coverage) exercised 3,279 of 3,279 Go statements. This combines atomic unit profiles with instrumented Go, C3, Hare, Cargo and C driver runs, then replaces the changed gateway file's counters with the final fleet race profile. The ordinary suite alone exercised 2,998 of 3,276 before the three-statement gateway fix. Coverage does not establish correctness for every input. |
| Worker shutdown | [Cancellation regression](worker-setup.md#cancellation-during-a-greeting) failed on `d32862d` and passed 500 race-enabled repetitions on `b5ec7ba`. The [fleet checker](../cookbook/fleet.md) passed offline with Zig 0.16.0 and 0.17.1 and on four enrolled workers with 0.17.1. Checks included both caches, session reuse, retry, C header edits and foreign output inspection. |
| CLI and onboarding | At `87dfd5d`, all 40 commands from `891f1cb` retained their argument, effect and output contracts. All 66 `gust schema` entries matched individual lookups and their top-level names appeared in Bash, Zsh and Fish completions. [All ten diagrams](https://github.com/ywy50/gust/pull/69) rendered offline from `8d22169` with Mermaid CLI 12.2.0 and headless Chromium. Each output SVG contained a nonempty title. |
| Reproducibility | `make reprocheck` passed all eleven comparisons, including cross-path and worker outputs, clock input changes and prefix maps. The release process still needs [independent package reproducibility](../roadmaps/plan.md#release-readiness) and a clean installation walkthrough. |

## Priority findings

The five-area review started at `0a1055b`. Treat a wrong artifact or a successful substitution for a failing build as a release blocker.

| Area | Observed behavior | Required check |
| --- | --- | --- |
| Zig with C | A missing directory before `..` in a header probe, or changing the identity of headers with equal bytes and `#pragma once`, could restore the wrong object on both supported Zig versions. | Compare plain, cold, edited and restored outputs. Retain filesystem lookup semantics or defer unsafe inputs. |
| GCC | A precompiled header using `__BASE_FILE__` gave a different object and dependency list on a worker. | Verify the same header choice before cache lookup and dispatch. |
| Native linking | Two archives defined the same symbol. GNU ld and LLD selected different definitions. With only the earlier archive, LLD could also turn a failing GNU link into a success. | Check exit status and execution with reordered archives and back references. |
| Rust | A procedural macro reading a private environment value produced 2 locally and 1 on the worker and on replay. | Keep undeclared inputs private and preserve local expansion semantics. |
| Worker operations | Cancellation after a slot grant left a busy reservation. Session listings could retain an old provider's status. Empty caches omitted expected JSON fields. | Check reservation accounting, provider changes and empty-cache diagnostics. |

## Corrections and checks

| Area | How the reproducer now behaves |
| --- | --- |
| Zig with C | [Header paths and identity](zig-c-code.md#header-paths-and-file-identity) trigger a rebuild when directory traversal or file aliases change. Ambiguous paths stay uncached. |
| GCC | [Precompiled header consumers](cpp-workers.md#gcc-precompiled-headers) stay with the original driver before cache lookup. Objects and dependency files match. |
| Native linking | [Order-sensitive archives](linkers.md#archive-order) keep the project linker. Tests check which definition runs and whether an unresolved reference fails. |
| Rust | [Private macro inputs](rust-rebuilds.md#private-macro-inputs) stay local by default. A controlled consumer can opt in, and withdrawing that permission stops reuse. |
| Worker scheduling | [Cancellation after a grant](worker-setup.md#worker-command-preparation) returns the slot. The race check passed 100 repetitions. Pool validation uses an immutable snapshot of enrolled names. |
| Worker status and caches | [Provider changes and unused caches](sessions.md#provider-changes-and-unused-caches) now show only matching sessions and preserve zero counts and preview status. |

These checks cover the reported failures. The [roadmap](../roadmaps/plan.md#release-readiness) tracks the remaining release checks.

On Linux x86-64 at `33f3c93`, `make check` passed with the project guides and the five remaining fixes integrated on top of `bbc697a`. With Zig 0.17.1, Clang and Rust integration tests enabled, the ordinary suite covered 63.4% of Go statements. [Changed-block coverage](../cookbook/verification.md#review-test-coverage) exercised 207 of 207 statements relative to `bbc697a`. The earlier [Rust macro correction](rust-rebuilds.md#private-macro-inputs) has its own checks.
