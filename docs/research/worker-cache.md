---
kind: research
topic: explicit worker cache maintenance
audience: contributors
date: 2027-01-01
---

# Worker cache maintenance

Checked 2027-01-01.

- [ccache size management](https://ccache.dev/manual/latest.html#_cache_size_management) distinguishes manual cleanup from automatic cleanup on writes. It uses modification times as an approximation of recency. Gust already has an [explicit size-based prune](../../internal/store/maintain.go) that counts shared outputs only once and protects recent blobs for an hour. Run that policy on demand at the worker, keeping compilation free of cleanup scans.
- [Go's os.Root](https://pkg.go.dev/os#Root) confines file operations to a directory tree, including when resolving symlinks. Opening a root follows symlinks in its own path. Reject linked cache subdirectories before pruning, restrict removals to the two data trees and keep the worker home trusted. A root does not prevent filesystem mounts below it.
- Gust's [transport](../../internal/fleet/gateway.go) verifies the executable independently of compiler selection. Its [worker server](../../internal/worker/server.go) currently resolves a compiler per stream. Maintenance needs neither a compiler nor a file manifest. A separate conversation can use the existing authenticated session bootstrap and exchange only an operation, byte budget and summary.
