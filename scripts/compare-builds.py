"""Compare warm Gust builds from the repository root without using a real project."""

import argparse
import hashlib
import json
import math
import os
import shutil
import subprocess
import sys
from pathlib import Path
from statistics import median
from tempfile import TemporaryDirectory
from time import perf_counter_ns

DIRECTIONS = ("north", "east", "south", "west")


def executable(name, role):
    found = shutil.which(name)
    if not found:
        raise ValueError(f"{role} executable unavailable")
    return str(Path(found).resolve(strict=True))


def environment(work, zig):
    home, runtime = work / "home", work / "runtime"
    home.mkdir(mode=0o700)
    runtime.mkdir(mode=0o700)
    # Never inherit desktop connections, SSH credentials or worker settings.
    return {
        "PATH": os.defpath,
        "HOME": str(home),
        "XDG_RUNTIME_DIR": str(runtime),
        "LC_ALL": "C",
        "NO_COLOR": "1",
        "GUST_ZIG": zig,
        "GUST_CACHE_DIR": str(work / "gust"),
        "GUST_CONFIG": str(work / "workers.json"),
        "GUST_WORKERS": "off",
        "ZIG_GLOBAL_CACHE_DIR": str(work / "zig"),
    }


def fixture(work):
    project = work / "project"
    (project / "src").mkdir(parents=True)
    example = Path("examples/zig")
    files = ["build.zig", "src/compass.zig"]
    files.extend(f"src/{name}.{ext}" for name in DIRECTIONS for ext in ("txt", "zig"))
    for rel in files:
        src = example / rel
        if not src.is_file() or src.is_symlink():
            raise ValueError(
                "expected the authored examples/zig fixture in the Gust checkout"
            )
        shutil.copyfile(src, project / rel)
    (project / "unit.zig").write_text("export fn unit() usize {return 42;}\n")
    return project


def run_one(binary, cwd, env, command, files, warming=False):
    argv = [binary, "--local", "--trace=json", "zig", *command]
    start = perf_counter_ns()
    p = subprocess.run(
        argv,
        cwd=cwd,
        env=env,
        capture_output=True,
        check=False,
        timeout=240 if warming else 30,
    )
    elapsed = perf_counter_ns() - start
    if p.returncode:
        raise ValueError(f"{command[0]} failed with exit {p.returncode}")
    records = [
        json.loads(line) for line in p.stderr.splitlines() if line.startswith(b"{")
    ]
    if len(records) != len(files) + 1 or records[-1].get("event") != "summary":
        raise ValueError("expected one JSON trace per action followed by a summary")
    allowed = ("local", "hit") if warming else ("hit",)
    if any(e.get("event") not in allowed for e in records[:-1]):
        raise ValueError("unexpected compilation, fallback or remote action")
    if not warming and records[-1].get("hits") != len(files):
        raise ValueError("cache-hit count differs from the expected graph")
    keys = sorted((e["name"], e["key"]) for e in records[:-1])
    if len({key for _, key in keys}) != len(files):
        raise ValueError("expected distinct compiler actions")
    # Output verification is deliberately outside the timed interval.
    digests = []
    for rel in files:
        output = cwd / rel
        if not output.is_file() or output.is_symlink() or not output.stat().st_size:
            raise ValueError("missing or invalid artifact")
        digests.append(hashlib.sha256(output.read_bytes()).digest())
    return elapsed, (keys, digests)


def compare(binaries, cwd, env, samples, command, files):
    reference = None
    for binary in binaries:
        run_one(binary, cwd, env, command, files, warming=True)
        _, state = run_one(binary, cwd, env, command, files)
        if reference is not None and reference != state:
            raise ValueError("different action keys or artifact bytes after warm-up")
        reference = state

    times = [[], []]
    for i in range(samples):
        for index in (0, 1) if i % 2 == 0 else (1, 0):
            elapsed, state = run_one(binaries[index], cwd, env, command, files)
            if state != reference:
                raise ValueError(
                    "action keys or artifact bytes changed during measurement"
                )
            times[index].append(elapsed)
    deltas = [a - b for a, b in zip(*times)]
    for label, values in zip(("baseline", "candidate"), times):
        p95 = sorted(values)[math.ceil(0.95 * samples) - 1]
        print(
            f"{command[0]:<12} {label:<11} {median(values) / 1e6:11.3f} {p95 / 1e6:10.3f}"
        )
    wins = sum(delta > 0 for delta in deltas)
    print(
        f"  Paired median saving {median(deltas) / 1e6:.3f} ms   Candidate faster in {wins}/{samples} pairs\n"
    )
    return {"baseline_ns": times[0], "candidate_ns": times[1], "candidate_wins": wins}


def main():
    parser = argparse.ArgumentParser(
        description="Compare two Gust executables on local, fully cached Zig builds.",
        formatter_class=argparse.RawDescriptionHelpFormatter,
        epilog="""EXAMPLES
  scripts/headless.sh uv run --no-project scripts/compare-builds.py bin/gust-a bin/gust-b
  scripts/headless.sh uv run --no-project scripts/compare-builds.py bin/gust-a bin/gust-b --zig zig16""",
    )
    parser.add_argument("baseline", help="original Gust executable")
    parser.add_argument("candidate", help="proposed Gust executable")
    parser.add_argument("--zig", default="zig", help="Zig 0.17.1 or 0.16.0 executable")
    parser.add_argument(
        "--samples", type=int, default=80, help="pairs per graph (default 80)"
    )
    parser.add_argument(
        "--out", type=Path, help="save checked samples in a new JSON file"
    )
    options = parser.parse_args()
    if not 1 <= options.samples <= 10000:
        parser.error("--samples must be between 1 and 10000")
    if options.out and (options.out.exists() or options.out.is_symlink()):
        parser.error("--out must be a new file")
    binaries = [
        executable(options.baseline, "baseline"),
        executable(options.candidate, "candidate"),
    ]
    zig = executable(options.zig, "Zig")
    with TemporaryDirectory(prefix="gust-pair-") as tmp:
        work = Path(tmp).resolve()
        env = environment(work, zig)
        cwd = fixture(work)
        version = subprocess.run(
            [zig, "version"],
            cwd=cwd,
            env=env,
            capture_output=True,
            check=False,
            timeout=10,
        )
        v = version.stdout.decode().strip()
        if version.returncode or v not in ("0.17.1", "0.16.0"):
            raise ValueError("expected Zig 0.17.1 or 0.16.0")
        flags = (
            ["-Doptimize=small", "--seed=0x3a"]
            if v == "0.17.1"
            else ["-Doptimize=ReleaseSmall", "--seed", "0x3a"]
        )
        print(f"WARM CACHE   Zig {v}   {options.samples} pairs per workload\n")
        print(f"{'WORKLOAD':<12} {'BUILD':<11} {'MEDIAN ms':>11} {'P95 ms':>10}")
        result = {"zig": v, "samples": options.samples}
        result["build"] = compare(
            binaries,
            cwd,
            env,
            options.samples,
            ["build", "-j4", *flags],
            [f"zig-out/bin/{n}" for n in DIRECTIONS],
        )
        result["build-obj"] = compare(
            binaries,
            cwd,
            env,
            options.samples,
            ["build-obj", "unit.zig", "-femit-bin=unit.o"],
            ["unit.o"],
        )
    if options.out:
        with options.out.open("x", encoding="utf-8") as out:
            json.dump(result, out)
            out.write("\n")


if __name__ == "__main__":
    try:
        main()
    except subprocess.TimeoutExpired:
        sys.exit("compare-builds: timed out")
    except (OSError, KeyError, ValueError) as exc:
        # Never include environment values, command lines or private paths.
        detail = str(exc) if type(exc) is ValueError else type(exc).__name__
        sys.exit(f"compare-builds: {detail}")
