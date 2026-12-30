---
kind: decision
topic: keeping worker sessions open
audience: users, contributors
status: accepted
date: 2026-12-31
---

# 0003 · Keep Sortie sessions open between builds

Keep verified worker sessions open for ten idle minutes by default, using a private helper process that passes descriptors to the next build.

Opening a session costs seconds and no compiler speedup can recover that. The price is a small background process and one idle SSH process per worker. Both end on their own. Set `GUST_KEEPALIVE=off` to open and close sessions within each build, or run `gust workers disconnect` to close them now.

The [design](../designs/sessions.md) covers failure handling and alternatives. The [report](../reports/sessions.md) has the measurements.

Revisit this if Sortie gains a fast way to reattach to a session, or if idle sessions turn out to interfere with how a provider suspends machines.
