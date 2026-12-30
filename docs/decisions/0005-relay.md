---
kind: decision
topic: one connection through a relay on the gateway
audience: users, operators, contributors
status: accepted
date: 2026-12-31
---

# 0005 · Run a relay on the gateway

When a gateway is set, open one SSH connection to it and start Gust there as a relay. The relay runs `sortie exec` for each machine and carries every worker stream over that one connection.

One SSH process and login per stream cannot serve thousands of machines. Servers also refuse simultaneous logins: a gateway refused 19 of 64 in a test. OpenSSH's own connection sharing does not solve this, because it still needs one client process per stream and allows ten sessions per connection by default.

The owner approved running Gust on the gateway. That host already runs `sortie` and sees all worker traffic, so the relay learns nothing new. It is the same executable as the client, uploaded and verified like a worker, and stored below `~/.cache/gust`. It opens no port, runs as the login user and ends with the connection. If it cannot start, Gust connects to each machine directly, as before.

The [design](../designs/large-fleets.md) covers the protocol, failure handling and later steps. Revisit this if Sortie offers a shared connection of its own.
