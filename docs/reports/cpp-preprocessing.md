---
kind: report
topic: C and C++ preprocessing
audience: contributors, operators
date: 2026-12-30
---

# What C and C++ preprocessing loses

**A worker that receives only ordinary `-E` output can accept a build that should fail or put the wrong value in an object.** The same problem affects a cache keyed only by those bytes, compiler identity and flags. Each pair below produced byte-identical preprocessed files and byte-identical objects when compiled from those files. Compiling the original sources distinguished every pair.

## Results

The probe ran on x86-64 Linux with GCC 16.2.1 and Clang 23.1.7 for both C and C++. The numbers are source columns read directly from the initialized `probe_column` integer in each relocatable ELF object.

| Driver | Case | Original A | Original B | From either preprocessed file |
| --- | --- | ---: | ---: | ---: |
| GCC | `-Wmultistatement-macros` | Rejected | Accepted | Accepted |
| Clang | `-Wdocumentation` | Rejected | Accepted | Accepted |
| G++ | `std::source_location::current().column()` | 49 | 57 | 58 |
| Clang++ | `std::source_location::current().column()` | 20 | 28 | 29 |
| Clang | `__builtin_COLUMN()` | 20 | 28 | 29 |

In the GCC pair, A uses a two-statement macro after an unbraced `if`. B writes out both statements. In the Clang documentation pair, B corrects a misspelled parameter name in A's comment. Preprocessing loses the macro origin and removes the comment.

The other pairs rename a type macro from `RET` to `RETURN_TYPE`. Both expand to `unsigned int`. The different spellings shift the original column, which the expanded line no longer records. A retry on worker failure would miss all five cases because the isolated compilations succeeded.

## Reproduce

The [probe](../../scripts/cppcheck/main.go) needs Go, Linux ELF compilers and C++20 headers. It runs locally in temporary directories. Only the `.i` or `.ii` file goes to each isolated directory. It uses C17 or C++20 with `-O2 -Werror`, adds the warning flag shown for each diagnostic case and never links or runs the objects.

Run all pairs from the repository root.

```sh
scripts/headless.sh go run ./scripts/cppcheck
```

To select a compiler family and explicit drivers, use `--family clang` as below or `--family gcc` with `--gcc` and `--gxx`.

```sh
scripts/headless.sh go run ./scripts/cppcheck --family clang --clang /usr/bin/clang --clangxx /usr/bin/clang++
```

The command exits nonzero if a driver is missing or a pair fails to reproduce. Exact column values may vary by compiler. The check compares the two original results, verifies the expected diagnostic categories and requires identical preprocessed bytes and isolated objects within each pair.

Gust currently [delegates C and C++ builds](../cookbook/traditional.md#c-and-c-backend-selection). A future direct backend would need to preserve original source context or leave unsupported cases local. These fixtures test the preprocessing boundary independently of any installed wrapper.
