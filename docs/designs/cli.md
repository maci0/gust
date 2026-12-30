---
kind: design
topic: command line for people and agents
audience: contributors
status: in progress
---

# A command line that explains itself

## Goal

A person finds the right command quickly and learns how to fix a mistake. An agent can discover, call and check every command without reading prose. Build commands stay exactly as transparent as they are.

## Current behavior

- Build commands pass arguments, output and exit status through unchanged.
- `workers list`, `workers check`, `cache`, `doctor` and `update` accept `--json`.
- Errors are text on stderr. Only `update` and `doctor` report problems as JSON.
- Exit status 2 means wrong arguments, and 1 means a problem or failure.
- A mistyped command points to `--help` without a suggestion.
- [Tests](../../internal/app/commands_test.go) compare the command table with help, completion and dispatch.

The [research note](../research/cli-standards.md) lists the standards considered here, and what Gust deliberately leaves out.

## Design

### One table

The [command table](../../internal/app/completion.go) becomes the only description of Gust's commands. Each entry holds:

- the full name, such as `cache prune`, and a one-line description
- its options, with type, default and allowed values
- its effect: `read_only`, `idempotent` or `non_idempotent`
- the kind of output: `data` for Gust's own commands, `opaque` for build commands and completion scripts
- the fields of its JSON output
- the errors it can report

Help, completion, the schema and the tests all read this table.

### `gust schema`

Prints the table as JSON. It needs no configuration, creates no files and contacts nobody. A name limits the output to one command or group.

```sh
gust schema cache
```

The format follows the CLI Spec's structure. While its version 0.3 is a candidate, the document carries Gust's own `schema_version` and does not claim conformance. When the spec is final, Gust adds the official version field.

### Errors

With `--json`, a failure prints one line as the last line of stderr:

```json
{"error":{"kind":"usage","message":"unknown command \"chekc\"","hint":"Did you mean \"check\"?","retryable":false,"exit_code":2}}
```

| Kind | Exit status | Retry can help | Meaning |
| --- | --- | --- | --- |
| `usage` | 2 | No | Wrong command, option or value |
| `config` | 2 | No | A setting or the worker file is invalid |
| `not_found` | 1 | No | A required program, file or release does not exist |
| `network` | 1 | Yes | A worker or GitHub could not be reached |
| `verification` | 1 | No | A checksum, version or toolchain did not match |
| `busy` | 1 | Yes | Another process holds a lock |
| `internal` | 1 | No | Anything else |

A result that is not an error also uses status 1, such as damage found by `cache verify`, a problem found by `doctor` or a failed worker in `workers check`. The normal JSON result then goes to stdout without an error line.

Gust looks for `--json` before it checks the other arguments, and stops at `--`. A mistake in the command therefore still gives a JSON error.

Without `--json`, the same error is one line of text, followed by the hint.

**Build commands never use this format.** Their stderr belongs to the compiler. `--trace=json` remains the way to follow a build.

### Suggestions

For an unknown command or option, suggest the closest known one if it differs by at most two edits. Never run the suggestion.

### Looking before deleting

`gust cache prune` and `gust cache clear` accept `--dry-run`. It reports what would be removed and changes nothing.

### Version

`gust version --json` reports the version, revision, platform, Go version, and whether the build is a release, was modified, contains the Zig shim and uses SIMD.

### The agent skill

Keep the [skill](../../skills/gust/SKILL.md) below 400 words, and move the event table and troubleshooting to files it links to. A test counts the words. Point agents to `gust schema` for details.

## Settings

No new variables. The new options are `--dry-run` for two cache commands and `--json` for `version`.

## Failure handling

| Event | Result |
| --- | --- |
| Output is closed early, as in `gust cache | head -1` | Gust ends quietly, like other command line tools |
| `--json` appears after `--`, or belongs to a build tool | It is passed on and has no effect on Gust |
| A message contains line breaks or control characters | They are escaped, so the error stays on one line |
| The home directory cannot be read | `schema`, `version`, `help` and `completion` still work |

## Implementation steps

1. Extend the command table with options, effects, output and errors.
2. Add `gust schema`, with the comparison tests in both directions.
3. Add error kinds and JSON errors, one command at a time.
4. Add suggestions, `--dry-run` and `version --json`.
5. Shorten the skill and add its limit.
6. Try the public checker for the CLI Spec and record what it reports.
7. Add a reproducible-build check and a component list to the release process.

## Checks

- `gust schema` works in an empty home directory without write access, and leaves no files behind.
- Every command, option, default, field and exit status in the schema matches the program, and the other way round.
- Each error kind is triggered once, as text and as JSON. The last line of stderr is always valid JSON when requested.
- `--json` is recognized before, between and after wrong arguments.
- Build commands produce the same bytes and status with every combination of Gust options as the tool alone.
- `--dry-run` leaves the cache unchanged and reports the same amount that the real command then frees.
- Suggestions appear for near misses and never for unrelated words.

## Measurement

Count the words of the skill and the size of `gust schema`. Check that the table adds no measurable startup time to a build.

## Out of scope

An MCP server, other output formats, prompts, colors and paging. The [research note](../research/cli-standards.md#do-not-adopt) gives the reasons.

## Open questions

- Will version 0.3 of the CLI Spec become final before Gust 1.0? If not, Gust keeps its own schema version.
