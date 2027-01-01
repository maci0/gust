---
kind: research
topic: Go compiler interception
audience: contributors
date: 2027-01-01
---

# Which Go processes can leave the client?

Read the [Go build flags](https://pkg.go.dev/cmd/go#hdr-Compile_packages_and_dependencies), [cache program client](https://go.dev/src/cmd/go/internal/cache/prog.go) and the installed Go 1.27.5 sources for [compiler and assembler invocations](https://go.dev/src/cmd/go/internal/work/gc.go) and [build actions](https://go.dev/src/cmd/go/internal/work/exec.go).

| Observation | Consequence |
| --- | --- |
| `-toolexec` receives the selected tool path and arguments, including tool version probes. | Preserve the probe output so Go can identify the tool. Leave cgo, links and graph decisions to the local driver. |
| `GOCACHEPROG` handles cache requests and returns local paths. | An existing program remains in charge of Go cache hits. Compilation interception operates on misses. |
| `compile` reads source paths, package archives named by `importcfg`, files selected by `embedcfg` and sometimes `symabis`. It can also produce `go_asm.h`. | Transfer each selected input, rewrite file references together and restore every requested output. |
| `asm -gensymabis` reads a placeholder assembly header. Final assembly reads the generated header and searches package, work and toolchain directories. | Separate the two phases and account for header precedence. |
| A regular build retains source paths. With `-trimpath`, Go passes both a package mapping and an object-directory mapping. | Only relocate actions with a complete mapping to a logical package name. Adding the flag would change a user's binary. |

Locally, Go 1.27.5 on Linux amd64 built a module containing one Go declaration and one assembly definition with `go build -a -trimpath`. The trace confirmed both assembly phases, header generation, local archive packing and build ID rewriting. A second build through `-toolexec=/usr/bin/env` produced byte-identical archives. The two tool executables were static ELF files. This probe did not verify a remote compiler, platform portability or another Go distribution.
