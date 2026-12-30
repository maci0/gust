---
kind: research
topic: command line standards for people and agents
audience: contributors
date: 2026-12-31
---

# What Gust should adopt from CLI standards

## Sources

Read on 2026-12-31:

- [cli-anything](https://github.com/maci0/cli-anything) at commit `6b8dcbd`: its CLI requirements (PRD-03), CLI reference and Gauntlet summary. Its code was not reviewed.
- [The CLI Spec](https://clispec.dev/), version 0.3. **It is a candidate.** The text asks tools not to ship `"clispec": "0.3"` yet, because it can still change. Version 0.2 is frozen, but its page could not be found at the address tried.
- [Command Line Interface Guidelines](https://clig.dev/), selected sections

cli-anything generates command line programs for websites, apps and APIs. Many of its rules come from [Gauntlet](https://github.com/maci0/gauntlet), which is already a model for Gust.

## The important difference

Gust has two kinds of commands.

| Kind | Examples | Who owns the output and exit status |
| --- | --- | --- |
| Build commands | `gust zig build`, `gust make` | The build tool. Gust must not change either |
| Gust's own commands | `workers`, `cache`, `doctor`, `update`, `version` | Gust |

Most of these standards apply only to the second kind. The CLI Spec has a name for the first: *opaque* output, passed through unchanged.

## Adopt

| Idea | Why it helps Gust |
| --- | --- |
| A `schema` command that lists every command, option, effect, output field and error as JSON, without network or configuration | An agent can learn Gust from the installed program, in the version it really has |
| One error object on the last line of stderr when JSON was requested, with a kind, a hint and whether a retry can help | Scripts no longer have to match error text |
| JSON errors even when the arguments are wrong | The request for JSON is recognized before the rest is checked |
| One table that defines error kinds and exit codes, used by the program and its schema | The two cannot disagree |
| Each command states whether it only reads, can be repeated safely, or can have another effect | An agent knows what it may run without asking |
| `--dry-run` for commands that delete | A look before `cache prune` and `cache clear` |
| "Did you mean" for mistyped commands, without running the guess | Quicker recovery for people and agents |
| `version --json`, with the kind of build | A measurement from a development build cannot be mistaken for a release |
| Tests that compare commands, options, defaults, exit codes and variables with help and documentation in both directions | Gust has [part of this](../docs_test.go) |
| A size limit for the agent skill | Every word costs an agent context in every session |
| Two clean builds that must be identical, and a list of the components in a release | Users can verify where a program came from. Gauntlet has both |

## Do not adopt

| Idea | Reason |
| --- | --- |
| JSON by default when output goes to a pipe | The spec allows an existing tool to keep text. Gust keeps text and says so in its schema |
| YAML and TOON output | JSON is enough, and each format is more code to maintain |
| Login and profiles | Gust has no accounts |
| A built-in MCP server | Agents can already run the command. Reconsider if someone needs it |
| Pagination | Gust's lists are short |
| Confirmation prompts | Gust never prompts. The cache can always be rebuilt, so `--dry-run` is enough |
| A separate exit code for every kind of error | Build commands need the whole range for the tool's own status. The error kind carries the detail |

## Not verified

- The text of version 0.2 of the CLI Spec.
- Whether the `clispec` checker accepts Gust's output. The [design](../designs/cli.md) includes this as a step.
