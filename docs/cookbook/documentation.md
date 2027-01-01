---
kind: cookbook
topic: documentation
audience: contributors, agents
---

# Write and maintain documentation

Docs ship with the change so any fresh session can resume from them alone.

## Choose the page

| Fact | Home |
| --- | --- |
| Owner requirement or standing instruction | [brief.md](../brief.md) |
| Repo working rule | [AGENTS.md](../../AGENTS.md) |
| Product requirements and status | [PRD 0001](../prds/0001-gust.md) ([template](../templates/prd.md)) |
| Task order and status | [plan.md](../roadmaps/plan.md) |
| Feature design | `docs/designs/` ([template](../templates/design.md)) |
| Architectural choice | `docs/decisions/` ([template](../templates/decision.md)) |
| Repeatable procedure | `docs/cookbook/` ([template](../templates/cookbook.md)) |
| Adapting another project's code and build for distribution | [Project guide](../templates/guide.md) |
| User-facing behavior | [cli.md](../contracts/cli.md) or [configuration.md](../contracts/configuration.md) |
| Running code map | [architecture/build.md](../architecture/build.md) |
| Measurement | `docs/reports/` ([template](../templates/report.md)) |
| External primary sources | `docs/research/` ([template](../templates/research.md)) |
| Postmortem | `docs/incidents/` ([template](../templates/incident.md)) |
| Term definition | [glossary.md](../glossary.md) |
| User-visible change | [CHANGELOG.md](../../CHANGELOG.md) |

Keep one home per fact and link from other pages.

## Write the page

1. Start from the template with required `kind`, `topic`, and `audience` front matter.
2. Lead with the answer or goal; add background after.
3. Place explanations before command blocks. Use Mermaid for process, topology, and sequence diagrams, with an accessible title and a description where the surrounding text does not explain the flow.
4. Separate shipped behavior from plans.
5. Cite primary sources with dates; mark unverified claims.
6. Omit personal names, accounts, hostnames, and local paths (public repo).

## Keep the plan true

- Open tasks require a milestone; completed tasks require an evidence link.
- Keep design `status` synchronized with [docs/INDEX.md](../INDEX.md#designs).
- Fix wrong docs immediately, even mid-task.

## Check it

Offline handbook and code-coverage checks (index entries, local links, front matter, README command blocks, milestones, and undocumented commands/settings/trace events/Make targets/packages):

```sh
scripts/headless.sh go test ./docs
```

Online external link check:

```sh
make links
```

Also read modified pages for clarity and condensation.

### Preview README diagrams

On Linux, use an installed Mermaid CLI (`mmdc`), its headless Chromium and Bubblewrap. This renders the README in both themes without network access or write access to the checkout outside `.scratch`.

```sh
(
    set -e
    mkdir -p .scratch
    for theme in default dark; do
        scripts/headless.sh bwrap --unshare-net --ro-bind / / \
            --bind "$PWD/.scratch" "$PWD/.scratch" --dev /dev --proc /proc --tmpfs /tmp \
            -- mmdc -t "$theme" -b transparent -i README.md -o ".scratch/$theme.svg"
    done
)
```

Expect two numbered SVGs per theme. Check that each has a title and description. Inspect both at 328 px and 830 px available width in both themes. Keep the reading direction consistent. Show the [distributed build](../../README.md#how-distributed-compilation-works) branching into independent compilations on different workers and joining into one executable. Keep the workers side by side and text legible with no clipping or overlap. Put protocol detail in the [full exchange](../architecture/build.md#one-compilation-across-the-network). Remove the generated previews after review.

## Publish it

Commit and push docs as soon as ready. In agent sessions, edit with a visible edit tool (never a script) and report "done" only after pushing.
