"""Paired compile-only Rebrew measurements through a synthetic OCI frontend."""

import argparse
import io
import json
import os
from pathlib import Path
import shlex
import shutil
import statistics
import struct
import subprocess
import sys
import tarfile
import tempfile
import time

EVENT = "synthetic-i386-coff-compile"
COMPILER_OPTIONS = ("-msse2", "-Wno-error=int-conversion", "-Wno-error=implicit-function-declaration")
TRACE = {
    "event": "rebrew_delegate",
    "reason": "Rebrew owns compiler inputs and sandbox",
}


def runtime(compiler: str, options: list[str], args: list[str]) -> None:
    """Accept only this benchmark's single-object C driver invocation."""
    if (
        not args
        or args[0] != "run"
        or "--" not in args
        or "--network=none" not in args
        or "--pull=never" not in args
        or "--entrypoint" not in args
        or args[args.index("--entrypoint") + 1 :][:1] != ["/bin/sh"]
        or "REBREW_RUNNER=zine" not in args
    ):
        raise SystemExit("unexpected synthetic runtime request")
    # Use argv for paths and flags, including arguments containing spaces.
    invocation = args[args.index("--") + 1 :]
    if (
        len(invocation) != 10
        or invocation[1] != "-c"
        or not invocation[4].endswith("/CL.EXE")
        or invocation[5:8] != ["/nologo", "/c", "/O2"]
    ):
        raise SystemExit("unexpected synthetic compiler request")
    output, source = invocation[-2:]
    if not output.startswith("/FoZ:") or source.startswith("-") or not source.endswith(".c"):
        raise SystemExit("expected a single C source and explicit object output")
    obj = Path(output[5:].replace("\\", "/")).resolve()
    src = Path(source)
    root = Path.cwd()
    if src.is_absolute() or not src.resolve().is_relative_to(root) or obj != root / "bench.obj":
        raise SystemExit("unexpected synthetic input or output path")
    result = subprocess.run([compiler, *options, "-O2", "-c", source, "-o", str(obj)], check=False)
    if result.returncode:
        raise SystemExit(result.returncode)
    print(EVENT)


def run_batch(
    prefix: list[str],
    sources: list[Path],
    root: Path,
    env: dict[str, str],
    traced: bool,
) -> tuple[float, list[tuple[bytes, str, str]]]:
    output = root / "bench.obj"
    objects = []
    elapsed = 0.0
    for source in sources:
        cmd = [
            *prefix, "build", "driver", "cl", "--",
            "/REBREW_TOOLCHAIN:msvc-6.0-sp5-pp",
            "/nologo", "/c", "/O2", f"/Fo{output}", str(source),
        ]
        start = time.monotonic()
        result = subprocess.run(cmd, cwd=root, env=env, capture_output=True, text=True, timeout=20)
        elapsed += time.monotonic() - start
        if result.returncode or result.stdout.splitlines().count(EVENT) != 1:
            raise SystemExit(f"{source}: exit {result.returncode}\n{result.stdout}{result.stderr}")
        stderr = result.stderr
        if traced:
            first, _, stderr = stderr.partition("\n")
            if json.loads(first) != TRACE:
                raise SystemExit("expected one Rebrew delegation event per object")
        data = output.read_bytes()
        output.unlink()
        if len(data) < 20:
            raise SystemExit("expected an i386 COFF object")
        machine, sections, _, _, _, optional_size, _ = struct.unpack_from("<HHIIIHH", data)
        if machine != 0x14C or sections == 0 or optional_size != 0 or len(data) < 20 + 40 * sections:
            raise SystemExit("expected an i386 COFF object")
        objects.append((data, result.stdout, stderr))
    return elapsed * 1000, objects


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--project", type=Path, required=True)
    parser.add_argument("--tree", type=Path, required=True, help="tracked compile input directory")
    parser.add_argument("--gust", type=Path, required=True)
    parser.add_argument("--rebrew", default="rebrew")
    parser.add_argument("--compiler", default="i686-w64-mingw32-gcc")
    parser.add_argument("--compiler-option", action="append", choices=COMPILER_OPTIONS, default=[])
    parser.add_argument("--pairs", type=int, default=5)
    parser.add_argument("sources", type=Path, nargs="+", help="project-relative C sources in the input tree")
    args = parser.parse_args()
    tree = args.tree
    if (
        args.pairs < 1
        or tree == Path(".")
        or tree.is_absolute()
        or ".." in tree.parts
        or len(set(args.sources)) != len(args.sources)
        or any(not p.is_relative_to(tree) or ".." in p.parts or p.suffix != ".c" for p in args.sources)
    ):
        parser.error("use a positive pair count and unique relative C sources under --tree")
    rebrew = shutil.which(args.rebrew)
    compiler = shutil.which(args.compiler)
    if rebrew is None or compiler is None:
        parser.error("Rebrew and the native i686 COFF cross compiler must be installed")
    rebrew = os.path.abspath(rebrew)
    compiler = os.path.abspath(compiler)
    gust = str(args.gust.resolve(strict=True))
    git = ["git", "-C", str(args.project)]
    revision = subprocess.check_output([*git, "rev-parse", "HEAD"], text=True).strip()
    # Extract only tracked sources and the project config at the measured revision.
    archive = subprocess.check_output([*git, "archive", revision, "--", str(tree), "rebrew-project.toml"])
    with tempfile.TemporaryDirectory(prefix="gust-rebrew-") as temp:
        root = Path(temp) / "project"
        with tarfile.open(fileobj=io.BytesIO(archive)) as tar:
            tar.extractall(root, filter="data")
        tools = Path(temp) / "bin"
        tools.mkdir()
        runtime_args = [
            sys.executable, str(Path(__file__).resolve()), "--synthetic-runtime",
            compiler, *args.compiler_option, "--",
        ]
        docker = tools / "docker"
        docker.write_text(f'#!/bin/sh\nexec {shlex.join(runtime_args)} "$@"\n')
        docker.chmod(0o700)
        # Keep Gust's lookup pinned to the exact same Rebrew installation.
        (tools / "rebrew").symlink_to(rebrew)
        for tool in ("wine", "wine64", "wineserver", "wineboot", "wibo", "zine", "podman", "nerdctl", "unshare"):
            (tools / tool).symlink_to("/bin/false")
        env = {
            key: value for key, value in os.environ.items()
            if not key.startswith(("REBREW_", "GUST_")) and key != "SOURCE_DATE_EPOCH"
        }
        env.update(
            PATH=f"{tools}{os.pathsep}{os.defpath}", LC_ALL="C", TZ="UTC0",
            REBREW_EXECUTION_BACKEND="docker", REBREW_RUNNER="zine",
            XDG_CACHE_HOME=str(Path(temp) / "cache"),
            GUST_CACHE_DIR=str(Path(temp) / "gust-cache"), GUST_WORKERS="off",
        )
        baseline = [str(tools / "rebrew")]
        candidate = [gust, "--trace=json", "rebrew"]
        samples: list[dict[str, float]] = []
        for index in range(args.pairs):
            order = ("plain", "cold", "warm") if index % 2 == 0 else ("cold", "warm", "plain")
            times: dict[str, float] = {}
            outputs = {}
            for role in order:
                traced = role != "plain"
                times[role], outputs[role] = run_batch(
                    candidate if traced else baseline, args.sources, root, env, traced,
                )
            if outputs["plain"] != outputs["cold"] or outputs["plain"] != outputs["warm"]:
                raise SystemExit("COFF objects or compiler streams differ")
            samples.append(times)
        if Path(env["GUST_CACHE_DIR"]).exists():
            raise SystemExit("delegation unexpectedly wrote a Gust cache")
    print(json.dumps({
        "revision": revision,
        "rebrew": subprocess.check_output([rebrew, "--version"], text=True).strip(),
        "compiler": subprocess.check_output([compiler, "--version"], text=True).splitlines()[0],
        "objects_per_batch": len(args.sources),
        "compiler_options": args.compiler_option,
        "delegations": len(args.sources) * args.pairs * 2,
        "samples_ms": samples,
        "median_ms": {key: statistics.median(sample[key] for sample in samples) for key in samples[0]},
    }, indent=2))


if __name__ == "__main__":
    if len(sys.argv) > 2 and sys.argv[1] == "--synthetic-runtime":
        delimiter = sys.argv.index("--", 3)
        runtime(sys.argv[2], sys.argv[3:delimiter], sys.argv[delimiter + 1 :])
    else:
        main()
