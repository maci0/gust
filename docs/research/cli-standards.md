---
kind: research
topic: command line standards for people and agents
audience: contributors
date: 2026-12-31
---

# What Gust should adopt from CLI standards

## Sources

Read 2026-12-31: [cli-anything](https://github.com/maci0/cli-anything) (`6b8dcbd`, PRD-03/CLI reference/Gauntlet summary; code unread; derived largely from [Gauntlet](https://github.com/maci0/gauntlet)), [CLI Spec 0.3 candidate](https://clispec.dev/) (asks tools not to ship `"clispec": "0.3"` yet; 0.2 frozen page unreachable), and selected [clig.dev](https://clig.dev/) sections.

## Command split

- **Build commands** (`gust zig build`, `gust make`): *opaque* output—the wrapped tool owns output and exit status.
- **Gust commands** (`workers`, `cache`, `doctor`, `update`, `version`): Gust owns output and exit status; standards below apply here.

## Adopt

| Idea | Reason |
| --- | --- |
| Offline `gust schema` JSON of commands, options, effects, outputs, errors | Agents inspect the exact installed version without prose |
| Single-line JSON error object last on stderr (`kind`, `hint`, `retryable`, `exit_code`), even on bad args (`--json` scanned early) | Eliminates brittle stderr scraping |
| Unified command/error table driving code, help, completion, schema, and bidirectional tests ([docs_test.go](../docs_test.go)) | Prevents drift |
| Effect annotations (`read_only`/`idempotent`/`non_idempotent`) + `--dry-run` on destructive cache commands | Safe agent execution |
| "Did you mean" typo suggestions without auto-running | Faster recovery |
| `version --json` with build kind + reproducible-build checks & release component list | Distinguishes release vs dev builds |
| Word limit on agent skill | Protects agent context budgets |

## Do not adopt

| Idea | Reason |
| --- | --- |
| Auto-JSON on non-TTY pipes | Spec allows keeping text; Gust keeps text and declares it in schema |
| YAML / TOON output | JSON suffices; avoids maintenance cost |
| Login/profiles, pagination, prompts | No accounts; short lists; cache is rebuildable (`--dry-run` suffices) |
| Built-in MCP server | CLI already works for agents; revisit if demanded |
| Per-error exit codes | Build tools need full exit-code range; `kind` carries detail |

## Not verified

- CLI Spec 0.2 text; `clispec` checker compatibility (tracked in [cli.md](../designs/cli.md)).

## Offline status at 0a1055b

Checked on 2027-01-01 against Gust's [operator contract](../contracts/cli.md#worker-status) and Linux amd64 fixtures.

- [Worker listing](../../internal/app/workers.go) matched the name and gateway alone. After parking a stand-in Sortie worker and selecting `/bin/false {name} {script}` under the same name, `workers list --json` still reported `open`. [Direct sessions](../../internal/fleet/keep.go) already key leases by command. A [gateway](../../internal/fleet/gateway.go) leases the outer SSH connection, while the [relay](../../internal/relay/server.go) keys individual workers by their provider arguments and returns only names when detaching.
- With `GUST_CACHE_DIR` pointing to an absent directory, [local cache maintenance](../../internal/app/cache.go) returned only path and usage for stats, verification and both cleanup previews. The early return skipped the [command-specific fields](../contracts/cli.md#cache-maintenance). The directory stayed absent.
