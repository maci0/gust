# Contributing to Gust

## Quick start

```sh
git clone https://github.com/ywy50/gust
cd gust
make build
make check
make plan
```

You need Go 1.27.5, Git, Make and Bash. Add Zig 0.17.1 for the compiler tests.

## Before you start

1. Read the [product requirements](docs/prds/0001-gust.md) for what Gust must do, and [the brief](docs/brief.md) for how the owner wants the work done.
2. Pick an open task from the [milestones](docs/roadmaps/plan.md#milestones).
3. Read its [design](docs/INDEX.md#designs). Write or update one before a larger change.

## Make the change

The [development guide](docs/cookbook/development.md) lists the code map and the checks for each kind of change. Run tests through the [headless wrapper](docs/cookbook/headless.md), which also limits memory and processes.

Update the tests, documentation, roadmap and changelog together with the code. `make check` rejects undocumented commands, settings, trace events, Make targets and packages.

## Send it

Keep one topic per commit. Describe the change in the message and leave out tool attribution. State which checks you ran, and on which platform.

Report security problems as described in the [security policy](SECURITY.md). Agents working in this repository follow [AGENTS.md](AGENTS.md).
