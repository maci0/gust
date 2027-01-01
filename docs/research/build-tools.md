---
kind: research
topic: C and C++ compiler selection in additional build tools
audience: contributors
date: 2027-01-01
---

# Where each build tool chooses its compiler

Sources checked 2027-01-01.

| Tool | Evidence | Consequence |
| --- | --- | --- |
| Autoconf and Automake | Installed GNU manuals for [Autoconf](https://www.gnu.org/software/autoconf/) 2.73 §16.3 and [Automake](https://www.gnu.org/software/automake/) 1.20 §2.2.2 describe compiler settings on the configure command line and the default Make target. | Keep compiler probes and Makefile generation local. Wrap Make when it runs those saved compiler commands. |
| Meson | [Running Meson](https://mesonbuild.com/Running-Meson.html) and [compiler settings](https://mesonbuild.com/Reference-tables.html#compiler-and-linker-selection-variables) separate setup, native and cross settings, and compilation via the default Ninja backend. | Avoid storing temporary paths at setup. Intercept named drivers when Ninja builds. Preserve machine files and explicit compiler paths. |
| SCons | The [manual](https://scons.org/doc/production/HTML/scons-man.html) documents the separate execution environment, the per-action `SHELL_ENV_GENERATORS` hook since 4.4 and the **replacement** semantics of `--site-dir`. Inspected 4.11.1 `Script/Main.py`, `Environment.py` and `Action.py` from the [published package](https://pypi.org/project/SCons/4.11.1/). | A parent PATH change misses default actions. An injected site must yield to existing sites. A generator can restrict aliases to the project's own compiler search path without copying the caller's environment. |
| BitBake | [Passing information into tasks](https://docs.yoctoproject.org/bitbake/singleindex.html#passing-information-into-the-build-task-environment) requires separate datastore and export choices, which can affect checksums. | A launcher outside BitBake cannot reliably intercept task compilers. Declare Gust inside the build and leave environment filtering intact. |

## Regeneration and custom actions

The [Ninja manual](https://ninja-build.org/manual.html#_generating_ninja_files_from_code) describes automatic rebuilding of the manifest. Meson 1.13.0 generates a `REGENERATE_BUILD` rule. On Ninja 1.13.2, `ninja -n build.ninja` reported no work with unchanged inputs and showed regeneration after editing `meson.build`. Reproduced a later plain build failure when [find_program](https://mesonbuild.com/Reference-manual_functions.html#find_program) recorded the temporary GCC alias during regeneration.

SCons 4.11.1 calls the environment hook for arbitrary command actions. A local `env.Command` producing an object used the default compiler variables but an unrelated builder. Its action differed from the object builder's suffix map in `Builder.py` and `Defaults.py`. An object suffix and the default `CCCOM` alone cannot identify a compiler action.

## Not verified

These sources establish the interfaces. They do not prove object parity, task isolation, worker placement or compatibility with custom SCons sites, alternative Meson backends or a full OpenEmbedded distribution.
