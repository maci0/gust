---
kind: reference
topic: vocabulary
audience: users, contributors, agents
---

# Glossary

| Term | Meaning |
| --- | --- |
| **Action** | One compiler invocation, identified by the hash of everything that can affect its result |
| **Action key** | That hash. Traces show its first twelve characters |
| **ADR** | Architecture decision record. Gust keeps them under `docs/decisions` |
| **Blob** | One stored file, named by its SHA-256 |
| **Client** | The machine where you run `gust` |
| **Client hit** | A result restored from the client's cache, with no network access |
| **Coordinator** | The Go process that lives for one build and makes every caching and scheduling decision |
| **Enrollment** | Your explicit choice of Sortie sessions that Gust may use |
| **Fingerprint** | A hash of the Zig compiler and the library files it uses |
| **Gateway** | An SSH host that runs Sortie on the client's behalf, selected with `--via` |
| **Keeper** | The small local process that holds idle worker sessions between builds |
| **Maker** | The program Zig uses to run a build graph |
| **Pass-through** | A request Gust returned to the original compiler because it could not verify it safely |
| **PRD** | Product requirements document. It says what Gust must do and how that is checked |
| **Retry** | A local compilation after a worker failed |
| **Session** | A running Sortie machine, always named `gust-…` here |
| **Shim** | The tiny Zig program that takes the compiler's place and forwards each call |
| **Worker** | The Gust process on a session that compiles actions |
| **Worker hit** | A result the worker already had. The client still downloads the output |
