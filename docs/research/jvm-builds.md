---
kind: research
topic: JVM compilation and shared cache boundaries
audience: contributors
date: 2027-01-01
---

# Who owns a JVM compilation?

Checked 2027-01-01. A named driver may never appear on `PATH` during the build. A Gradle [JavaCompile task](https://docs.gradle.org/current/dsl/org.gradle.api.tasks.compile.JavaCompile.html) selects its Java toolchain. The Maven [compiler plugin](https://maven.apache.org/plugins/maven-compiler-plugin/compile-mojo.html#fork) normally uses the built-in compiler. [sbt and Zinc](https://www.scala-sbt.org/1.x/docs/Remote-Caching.html) track incremental compilation and can publish its analysis alongside classes.

| Tool | Shared result | Evidence to collect |
| --- | --- | --- |
| Gradle | [Opt-in HTTP build cache](https://docs.gradle.org/current/userguide/build_cache.html) stores task outputs | Disable the local build cache, require a successful GET and `compileJava FROM-CACHE` after deleting outputs |
| Maven | [Build Cache Extension](https://maven.apache.org/extensions/maven-build-cache-extension/remote-cache.html) shares module artifacts by GET, HEAD and PUT | Use a fresh [local cache location](https://maven.apache.org/extensions/maven-build-cache-extension/parameters.html) for each invocation, inspect the restored JAR and check compiler execution |
| sbt 1.x | [Remote caching](https://www.scala-sbt.org/1.x/docs/Remote-Caching.html) publishes classes and Zinc data to a Maven repository | Push to a private filesystem repository, clean, pull and compile. Check extraction and absence of recompilation |

On Linux x86-64 with OpenJDK 27.0.1.1, Gradle 9.9.4 started and sbt 1.13.2 compiled a Java source, published two artifacts and extracted both after `clean`. The following `compile` logged no recompilation. This probe did not establish class parity, Maven behavior or cross-machine speed.
