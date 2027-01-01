---
kind: research
topic: Clang driver discovery in an isolated filesystem
audience: contributors
---

# What a Clang worker needs

Reviewed 2027-01-01.

- [Clang toolchain](https://clang.llvm.org/docs/Toolchain.html) documents the integrated assembler, external assembler override and `-###` dry run. The internal `-cc1` interface is unstable. Compare the driver's decisions and execute the original driver.
- [Configuration files](https://clang.llvm.org/docs/UsersManual.html#configuration-files) can inject options from user, system and executable directories. The target and driver name affect selection. A native version check alone misses cross-target configs.
- [Cross-compilation](https://clang.llvm.org/docs/CrossCompilation.html) separates target choice from sysroot and include discovery. Verify both for each action.

## Linux x86-64 probe

Clang 23.1.7 printed a canonical versioned executable, the selected triple, resource headers and GCC-derived system directories. The C++ driver kept `..` components in dependency paths. A file trace showed the driver testing the selected GCC directory's `crtbegin.o` before choosing the C++ search path. A test `clang.cfg` appeared as `Configuration file:` in the dry run. Other layouts need individual verification.

Inspect a native plan and a cross plan without running any target code.

```sh
scripts/headless.sh clang++ -### -c -x c++ /dev/null
scripts/headless.sh clang -### -c --target=aarch64-linux-gnu -x c /dev/null
```
