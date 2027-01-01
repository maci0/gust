---
kind: report
topic: Sortie session reuse
audience: contributors, operators
date: 2026-12-31
---

# Session reuse on live workers

`gust workers check` across four enrolled workers (**~17× faster** than the quicker one-shot run):

| Check | One-shot session | Kept session |
| --- | ---: | ---: |
| First | 9.36 s, 4.43 s | 3.89 s |
| Subsequent | — | 0.262 s, 0.261 s, 0.300 s |

Changed ~9.9 MB debug object with empty client cache (roughly halved; download now dominates, motivating [scheduling.md](../designs/scheduling.md)):

| Mode | New session | Kept (first open) | Kept (reused) |
| --- | ---: | ---: | ---: |
| Wall time | 13.4 s, 13.1 s | 9.0 s | 5.5 s, 6.2 s |

Stage costs: SSH gateway RTT 0.21–0.26 s; `sortie exec` empty command 3.5–3.7 s; open-session RTT 0.24 s. Single runs over internet VMs via SSH gateway (first one-shot may include VM wakeup; client recovering from load).

## Reproduce

With [enrolled workers](../cookbook/sortie.md) ([fleet.md](../cookbook/fleet.md) verifies session-open counts deterministically):

```sh
gust workers disconnect
time GUST_KEEPALIVE=off gust workers check
time gust workers check
time gust workers check
```

## Provider changes and unused caches

On Linux amd64 with Go 1.27.5, the [two offline status failures](../research/cli-standards.md#offline-status-at-0a1055b) reproduced at `0a1055b`. The [command checks](../../internal/app/commands_test.go) and [keeper checks](../../internal/fleet/keep_test.go) passed three consecutive runs at `621e5e3`. The [changed-block check](../cookbook/verification.md#review-test-coverage) exercised 52 of 52 statements across the four modified production files.

- Replacing the provider of an idle worker with `/bin/false {name} {script}` now reports `closed`. The original CLI reproducer passed twice. Two working providers each opened one session for the same name, both directly and behind one simulated gateway. Borrowing one left the other idle. Switching back reused its session without another login.
- At `8a15f11`, `cache verify --json` reported zero damaged entries. Both cleanup commands reported zero removed bytes, including previews with `dry_run: true`. Every check left the missing local directory absent.

Run the regressions without a worker allocation.

```sh
scripts/headless.sh go test -count=3 -run '^(TestCacheCommand|TestWorkerList|TestKeptWorkersMatchProvider)$' ./internal/app ./internal/fleet
```
