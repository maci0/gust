---
kind: cookbook
topic: distcc over Sortie
audience: users, operators, contributors
---

# Run distcc over Sortie

Gust can give the local distcc client an SSH transport backed by your [enrolled Sortie sessions](sortie.md). This is an explicit choice for C and C++ builds. Standard distcc does the preprocessing and distribution. With ccache installed, only cache misses reach distcc. Your build program and linker stay local.

## Choose the route

Use only trusted projects and workers. The distcc client can send preprocessed source, embedded data, paths and compiler arguments. Treat object files from a worker as executable code.

Install distcc on the client. The workers need a compatible `distccd` and a matching compiler, target and toolchain. An absolute compiler path from the client must resolve correctly there, either at the same location or through a suitable server command mapping. This path uses distcc's compiler selection and fallback behavior. The Zig fingerprint check applies to Gust's native Zig workers.

First review the enrolled machines. Gust accepts only explicitly selected `gust-` names.

```sh
gust workers list
```

With matching workers, enable the transport for one build. Leave `DISTCC_HOSTS` and `DISTCC_SSH` unset for automatic routing.

```sh
GUST_DISTCC=sortie gust --trace make -j4
```

To reuse the setting in a shell, export it once. Subsequent C or C++ commands use the same [wrapper selection](traditional.md#c-and-c-backend-selection), including Ninja and configured CMake builds.

```sh
export GUST_DISTCC=sortie
gust make -j4
```

To return to your normal wrapper settings, remove the opt-in.

```sh
unset GUST_DISTCC
```

## What changes for the child build

- Gust assigns one distcc slot per enrolled session. It points `DISTCC_SSH` at the current Gust executable. It never launches, lists or releases provider machines.
- For each connection Gust validates the worker name and the distcc argument list again. It runs `distccd --inetd` over `sortie exec`. Distcc 3.4 may also request its `--enable-tcp-insecure` flag for this connection. Gust accepts it only alongside the fixed single-request stdio mode. No TCP listener or persistent daemon is started by Gust.
- Set `GUST_DISTCCD` to an absolute worker path ending in `/distccd` if the server is outside the worker's search path. A path with spaces, shell syntax or parent-directory components is rejected.
- An explicitly set `DISTCC_HOSTS` or `DISTCC_SSH`, including an empty value, disables automatic host configuration. Explicit `CCACHE_PREFIX` settings still take precedence. `--local` and `--no-cache` skip the automatic transport.
- Each miss can incur a new Sortie connection. Small translation units can be faster locally. The [preprocessing checks](../reports/cpp-preprocessing.md) explain why some diagnostics and source-location-sensitive code require a local compiler.

## Verify without a cloud worker

The [distcc checker](../../scripts/distcccheck/main.go) runs a real distcc client and server with isolated caches and an offline Sortie stand-in. It needs Linux x86-64, Zig 0.17.1, Make, ccache, distcc and distccd. The fixture uses Zig's C and C++ frontends to give both sides the same compiler. Regular distcc use can employ other matching compilers.

```sh
make distcccheck
```

## Verify on enrolled workers

This test temporarily copies the local Linux x86-64 `distccd` executable, two small compiler launchers and synthetic inputs to one to four trusted sessions. It requires compatible shared libraries. The checker verifies the uploaded bundle and the worker Zig executable, then removes its private directories. It never installs a system package or leaves a server running.

First verify the Zig toolchains and then run the live test.

```sh
scripts/headless.sh bin/gust workers check
scripts/headless.sh go run ./scripts/distcccheck --live
```

If the worker lacks libpopt and the host has a compatible copy at the location below, bundle that library in the same temporary directory.

```sh
scripts/headless.sh go run ./scripts/distcccheck --live --libpopt /usr/lib/libpopt.so.0
```

The checker disables local retries. It requires a C and a C++ call recorded on each worker, two local cache hits after deleting the output files, and a third remote call for C alone after a header edit. It compares each exported function's machine code against a direct local build. The fixture pins the target and frame-pointer policy. It inspects the objects without executing them. The test's temporary compiler mapping and server are removed, so the live check leaves the worker's normal distcc configuration unchanged.
