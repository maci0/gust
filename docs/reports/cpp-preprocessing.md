---
kind: report
topic: C and C++ preprocessing
audience: contributors, operators
date: 2026-12-30
---

# What C and C++ preprocessing loses

**Compiling ordinary `-E` output can accept code that must fail or emit wrong values**, and caches keyed solely on `-E` output inherit the same flaw. Every pair below produced identical `.i`/`.ii` files and identical objects from them, while compiling original sources distinguished every pair.

## Results

Linux x86-64, GCC 16.2.1 and Clang 23.1.7 (C17/C++20, `-O2 -Werror`; column values read directly from `probe_column` in relocatable ELF objects):

| Driver | Case | Original A | Original B | From preprocessed |
| --- | --- | ---: | ---: | ---: |
| GCC | `-Wmultistatement-macros` | Rejected | Accepted | Accepted |
| Clang | `-Wdocumentation` | Rejected | Accepted | Accepted |
| G++ | `std::source_location::current().column()` | 49 | 57 | 58 |
| Clang++ | `std::source_location::current().column()` | 20 | 28 | 29 |
| Clang | `__builtin_COLUMN()` | 20 | 28 | 29 |

GCC A uses a two-statement macro after an unbraced `if` (B expands inline); Clang A misspells a doc-comment parameter (B fixes it); column pairs rename `RET`→`RETURN_TYPE` (`unsigned int`). Preprocessing strips macro origins, comments, and original columns—and because isolated compiles succeed, failure retries never catch them.

## Reproduce

[scripts/cppcheck/main.go](../../scripts/cppcheck/main.go) runs locally in temp dirs without linking/executing objects (exits nonzero if any pair fails to reproduce):

```sh
scripts/headless.sh go run ./scripts/cppcheck
scripts/headless.sh go run ./scripts/cppcheck --family clang --clang /usr/bin/clang --clangxx /usr/bin/clang++
```

See [traditional.md](../cookbook/traditional.md#c-and-c-backend-selection) for current delegation; direct backends must preserve original source context or leave unsupported cases local.
