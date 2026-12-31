---
kind: cookbook
topic: reproducible builds
audience: users, contributors, maintainers
---

# Reproducible builds

Compatibility with [reproducible-builds.org](https://reproducible-builds.org/) is non-negotiable for Gust. This guide covers both building Gust itself reproducibly and running reproducible builds through Gust.

## Specifications supported

| Specification | How Gust handles it |
| --- | --- |
| [`SOURCE_DATE_EPOCH`](https://reproducible-builds.org/specs/source-date-epoch/) | Validated in [`internal/repro`](../../internal/repro/repro.go) as an ASCII decimal integer in `[0, 2^63-1]`. For Zig, included in the portable `gust-zig-v4` cache key, forwarded to local and remote compilers, and isolated from the worker host's environment. Malformed values (including empty string) defer to the original compiler so its exact diagnostic and exit code are preserved. For Make, Ninja, CMake, Cargo, C/C++ and `rustc`, passed through unchanged. |
| [`BUILD_PATH_PREFIX_MAP`](https://reproducible-builds.org/specs/build-path-prefix-map/) | Parser, encoder (escaping `%` as `%#`, `=` as `%+`, `:` as `%.`) and right-to-left applier live in [`internal/repro`](../../internal/repro/repro.go). Preserved verbatim for Make, Ninja, CMake, Cargo, C/C++ and `rustc`. Never sent to remote Zig workers because it contains machine-local build paths and Zig 0.16/0.17 does not read it. |
| Compiler prefix-map flags | `-ffile-prefix-map`, `-fdebug-prefix-map`, `-fmacro-prefix-map` and `--remap-path-prefix` pass through unchanged to GCC, Clang, `rustc` and wrappers (`ccache`, `sccache`). |
| Environment normalization | Zig actions compile with `LC_ALL=C` and `TZ=UTC` (plus validated `SOURCE_DATE_EPOCH` when set). Cached outputs are stored and installed with fixed modes (`0644` / `0755`), independent of `umask`. Manifests and file walks are sorted lexically. |
| Non-deterministic flags | Zig `--build-id=uuid` stays with the original compiler instead of being cached or distributed. |

## Verify reproducible builds

Run the headless verifier from a Gust checkout after building `bin/gust`. It compares SHA-256 hashes (never timing thresholds) across two differently-named directories with varied `TZ`, `LC_ALL`, `LANG` and `umask`. When `diffoscope` is installed, any mismatch prints its structural diff.

```sh
make reprocheck
```

To also prove that Gust itself rebuilds bit-for-bit identically from two separate clones of `HEAD` (including the embedded Zig shim), pass `--self` (or `--self --all-targets` to verify all four release targets):

```sh
scripts/headless.sh go run ./scripts/reprocheck --self
scripts/headless.sh go run ./scripts/reprocheck --self --all-targets
```

Pass `--no-traditional` to run only the Zig checks, or `--zig PATH` to check another Zig installation.

## Verified Zig 0.17.1 reproducibility matrix

Measured empirically with `diffoscope` across two differently-named build directories, varied `TZ` (`UTC` vs `Pacific/Auckland`), `LC_ALL` (`C` vs `C.UTF-8`) and `umask` (`0022` vs `0077`):

| Mode | Plain Zig across paths | Gust cold vs plain | Gust cross-path hit | Gust worker (different dir) |
| --- | --- | --- | --- | --- |
| `build-obj -Osmall` | Identical | Identical | Identical (hit) | Identical |
| `build-obj -Osafe -fstrip` | Identical | Identical | Identical (hit) | Identical |
| `build-obj -Ofast -fstrip` | Identical | Identical | Identical (hit) | Identical |
| `build-obj -Odebug -fstrip -j1` | Identical | Identical | Identical (hit) | Identical |
| `build` graph `-Doptimize=small` | Identical | Identical | Identical (4/4 hits) | Eligible |
| Unstripped `-Odebug` / `-Osafe` / `-Ofast` | Differs | Local matches plain | Local key ignores cwd | Differs (worker cwd in DWARF) |
| `-Odebug -fstrip` without `-j1` | Differs (even in same dir) | Non-deterministic upstream | Non-deterministic upstream | Non-deterministic upstream |

### Known upstream compiler limitations

- **Unstripped Zig artifacts embed build paths:** Zig 0.17.1 writes `DW_AT_comp_dir` containing the build working directory, the Zig library path and the global cache directory into unstripped `-Odebug`, `-Osafe` and `-Ofast` objects and executables. Use `-fstrip` or `-Osmall` for path-independent builds, or `--local` / `--no-cache` when you need a single host's `DW_AT_comp_dir` in debug info.
- **Zig `-Odebug` without `-j1`:** Parallel semantic analysis in Zig 0.17.1 assigns anonymous symbol suffixes (`__anon_XXXX`) in non-deterministic order even within the same build directory. Pass `-j1` with `-Odebug -fstrip` for bit-for-bit reproducible debug-mode objects.
- **GCC, Clang and `rustc` and `BUILD_PATH_PREFIX_MAP`:** GCC 16.2.1, Clang 23.1.7, Zig 0.17.1 (`zig cc`) and `rustc` 1.101.0 do not read `BUILD_PATH_PREFIX_MAP` directly; pass `-ffile-prefix-map` / `-fdebug-prefix-map` (C/C++) or `--remap-path-prefix` (Rust). Gust preserves `BUILD_PATH_PREFIX_MAP` verbatim for build drivers and wrappers that translate it.
- **`SOURCE_DATE_EPOCH` in `ccache`:** Verified with `ccache` 4.14.2 that distinct `SOURCE_DATE_EPOCH` values (`1000` vs `2000`) produce distinct objects matching unwrapped GCC, and empty or non-integer values fail as GCC expects.

## Running with `reprotest` and `diffoscope`

Works in either order. Pass Gust as the build command under `reprotest`:

```sh
reprotest 'gust --local zig build -Doptimize=small' 'zig-out/bin/*'
reprotest 'gust make -j4' 'build/*'
```

Or prefix `reprotest` with `gust` directly:

```sh
gust --local reprotest 'zig build -Doptimize=small' 'zig-out/bin/*'
gust reprotest 'make -j4' 'build/*'
```

For local (`null` server) runs, `gust reprotest` puts private wrappers on `PATH` for C/C++ compilers (reusing Gust's native shim), `zig` (forwarding `--local`, `--trace`, `--trace=json`, `--workers` and `--via`, and resolving `GUST_CACHE_DIR` before `reprotest` varies `HOME`), and `cargo`/`rustc` (when `sccache` is installed and local mode is off). Every variation `reprotest` applies — build path, `SOURCE_DATE_EPOCH`, `TZ`, `LC_ALL`, `HOME`, `umask`, etc. — reaches the underlying compilers unchanged, and explicit `gust zig` or `gust make` inside the build command works without recursion. Non-`null` virtual servers (`chroot`, `qemu`, `lxc`, `ssh`, ...), `--help`, `--version` and `--no-cache` pass through unmodified.

Use a fresh cache directory or `--local` when testing worker-versus-local reproducibility on unstripped Zig debug targets (see the matrix above).

## Reproducing Gust releases

[`scripts/build.sh`](../../scripts/build.sh) sets `LC_ALL=C` and `TZ=UTC`, builds the embedded Zig shim with `-Osafe -fsingle-threaded -fstrip -mcpu baseline`, and builds the Go coordinator with `CGO_ENABLED=0 go build -trimpath`. [`scripts/release`](../../scripts/release/main.go) pins Go `1.27.5` and sorts `checksums.txt`. `build-info.json` records Go build metadata without build-host paths, timestamps or usernames.

Reproduce any tagged release from two independent checkouts with `scripts/reprocheck --self --all-targets` or compare staged outputs with `sha256sum -c checksums.txt` and `diffoscope`.
