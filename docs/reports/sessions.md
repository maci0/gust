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
