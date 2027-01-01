---
kind: report
topic: shared Java build outputs in Gradle, Maven and sbt
audience: users, contributors
date: 2027-01-01
---

# Twelve clean restores skipped Java compilation

All three build tools restored the Java class after deleting the outputs, with and without Gust. **No Java source compilation remained for Gust on a shared hit.** Every edit ran the compiler and changed the class. Each invalid source returned status 1 with the same failing identifier. Gust emitted one delegation event per invocation and requested no workers.

## Results

Two rounds per tool, plain first and then the same command with `gust --trace=json`. Wall columns show both readings in seconds. Ratios divide mean plain wall time by mean prefixed wall time. CPU seconds and peak process RSS in MiB are means, plain → Gust.

| Tool | Phase | Plain s | Gust s | Ratio | CPU s | RSS MiB |
| --- | --- | ---: | ---: | ---: | ---: | ---: |
| Gradle | Cold | 5.82, 4.99 | 6.31, 4.78 | 0.97× | 8.82 → 8.93 | 424 → 429 |
| Gradle | Restore | 7.03, 4.69 | 5.27, 4.10 | 1.25× | 8.50 → 7.68 | 380 → 380 |
| Gradle | Edit | 6.14, 4.51 | 5.14, 5.39 | 1.01× | 8.81 → 8.90 | 426 → 424 |
| Maven | Cold | 3.34, 2.52 | 3.61, 2.29 | 0.99× | 4.79 → 4.96 | 282 → 289 |
| Maven | Restore | 2.43, 2.33 | 3.45, 1.97 | 0.88× | 4.05 → 4.33 | 183 → 202 |
| Maven | Edit | 3.10, 2.79 | 3.47, 2.46 | 0.99× | 5.14 → 5.05 | 332 → 310 |
| sbt | Cold | 6.83, 7.67 | 6.77, 6.67 | 1.08× | 12.45 → 11.35 | 676 → 669 |
| sbt | Restore | 4.88, 5.14 | 4.80, 4.04 | 1.13× | 8.48 → 7.18 | 566 → 562 |
| sbt | Edit | 4.86, 5.74 | 5.33, 4.26 | 1.11× | 8.67 → 8.05 | 633 → 627 |

Gradle fetched 965–968 bytes per restore. Maven fetched 9,988 bytes and published 678 bytes. These are loopback HTTP bodies, excluding framing. The sbt file repository stored 1,861–1,866 bytes per compile artifact including Zinc analysis. During edits sbt could restore the test artifact independently. The checker requires extraction of the compile artifact on a shared hit.

## Setup

Linux x86-64, Ryzen 9 7950X, two logical CPUs, 3 GiB headless scopes, OpenJDK 27.0.1.1 targeting Java 17, Go 1.27.5. The [fixture](../../scripts/jvmcheck/jvm_test.go) builds one class using Gradle 9.9.4 with daemon reuse and local build cache disabled, Maven 3.9.16 with Build Cache Extension 1.3.0 and a fresh local result cache per invocation, or sbt 1.13.2 with a private Maven repository. No external cache service or VM.

Each route starts with a fresh project and empty shared result cache after an untimed dependency warm-up. Each phase starts a fresh driver process. Restore and edit retain the shared cache and remove project outputs. Class bytes matched across routes in both rounds. The second round also verified the complete Maven JAR. The first round ran each tool separately during development, the second used the complete Make target.

## Limits

The shared host, JVM startup, fixed order and two samples make wall-time differences unsuitable for attributing a speedup to Gust. The JVM tools control their own cache correctness. Larger projects, production networks and other JVM languages remain unmeasured. Neither the 10,000× speed nor the 99% resource target was met. A fresh compile still runs the compiler. A Gust cache hit still checks inputs and restores verified outputs.

## Reproduce

Follow [JVM build checks](../cookbook/development.md#jvm-build-checks) with the versions above. Run twice for two samples.

```sh
make jvmcheck
```
