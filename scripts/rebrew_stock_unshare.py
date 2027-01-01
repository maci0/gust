"""Native stand-ins for stock Rebrew unshare and the Sortie action command."""

import base64
import hashlib
import json
import os
from pathlib import Path
import resource
import shlex
import shutil
import subprocess
import sys
import tempfile
import time

WORKERS = {"gust-first", "gust-second"}


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def event(name):
    with Path(os.environ["GUST_STOCK_TRACE"]).open("a") as stream:
        print(name, file=stream)


def compile_object(source, output):
    subprocess.run([os.environ["GUST_STOCK_CC"], "-c", "-O2", source, "-o", output],
                   check=True, timeout=10, cwd=source.parent)


def local(image_id, args, *, entrypoint, workdir, project_cwd, **options):
    require(image_id == os.environ["GUST_STOCK_IMAGE"], "unexpected local image")
    require(options["env"]["REBREW_RUNNER"] == "wine", "runner selection changed")
    if entrypoint == "/bin/true":
        event("preflight")
    elif args[-1] == "CMakeCCompilerId.c":
        return subprocess.CompletedProcess([], 1, "", "")
    elif project_cwd:
        require(os.environ.get("GUST_STOCK_PROJECT_LAUNCHER") == "on", "lost project launcher")
        require("-c" in args and "/Zm1000" in args, "unexpected CMake compile")
        source = Path(args[-1].removeprefix("Z:").replace("\\", "/"))
        out, = [arg[3:] for arg in args if arg.startswith("/Fo")]
        target = Path(out.removeprefix("Z:").replace("\\", "/"))
        require(source.parent == workdir / "src" and target.is_relative_to(workdir / "build"),
                "unexpected CMake paths")
        event("local-" + source.stem)
        if os.environ["GUST_STOCK_FAULT"] == "busy":
            (Path(os.environ["GUST_STOCK_BARRIER"]) / "native").touch(exist_ok=False)
        compile_object(source, target)
    else:
        require(entrypoint == "/usr/local/bin/cl" and "/c" in args, "unexpected batch")
        names = sorted(arg for arg in args if arg.endswith(".c"))
        require(names == ["alpha.c", "beta.c"], "lost Verify batching")
        event("local-batch")
        for name in names:
            compile_object(workdir / name, workdir / Path(name).with_suffix(".obj"))
    return subprocess.CompletedProcess([], 0, "", "")


def worker(args):
    require(len(args) == 4 and args[0] == "exec" and args[1] in WORKERS and args[2] == "--" and
            args[3] == 'PATH="$HOME/.local/bin:$PATH" exec rebrew toolchain execute-action',
            "unexpected Sortie request")
    action = json.load(sys.stdin)
    require(action["protocol"] == "rebrew-compile-action" and action["version"] == 1 and
            action["image"] == os.environ["GUST_STOCK_IMAGE"] and action["runner"] == "wine" and
            action["toolchain"] == "msvc-6.0-sp5" and action["env"]["SOURCE_DATE_EPOCH"] == "1700000000"
            and "GUST_STOCK_SECRET" not in action["env"], "wrong worker envelope")
    names = {Path(name).name for name in action["inputs"]}
    if "project_root" in action:
        project = Path(action["project_root"])
        require(action["cwd"] == str(project / "build") and "/Zm1000" in action["argv"] and
                action["argv"][:2] == ["/usr/local/bin/rebrew-clock", "/usr/bin/wine"] and
                names in ({"alpha.c", "value.h"}, {"beta.c", "value.h"}), "wrong CMake closure")
        source, = names - {"value.h"}
        require(len(action["outputs"]) == 1 and
                Path(action["outputs"][0]).name == source + ".obj", "wrong CMake output")
        event(args[1] + "-" + source)
        # No timing threshold. Neither worker can return before both have entered.
        barrier = Path(os.environ["GUST_STOCK_BARRIER"])
        (barrier / args[1]).touch(exist_ok=False)
        deadline = time.monotonic() + 15
        peers = {"native"} if os.environ["GUST_STOCK_FAULT"] == "busy" else WORKERS
        while not all((barrier / worker).exists() for worker in peers):
            require(time.monotonic() < deadline, "serialized worker dispatch")
            time.sleep(0.02)
    else:
        require(action["cwd"] == "/work" and action["argv"][0] == "/usr/local/bin/cl" and
                set(action["inputs"]) == {"/work/alpha.c", "/work/beta.c"} and
                set(action["outputs"]) == {"/work/alpha.obj", "/work/beta.obj"}, "wrong Verify closure")
        event(args[1] + "-batch")
    if os.environ["GUST_STOCK_FAULT"] == "disconnect":
        raise SystemExit(23)
    objects = {}
    with tempfile.TemporaryDirectory() as tmp:
        for name, entry in action["inputs"].items():
            data = base64.b64decode(entry["data"], validate=True)
            require("host" not in entry and len(data) == entry["size"] and
                    hashlib.sha256(data).hexdigest() == entry["sha256"], "invalid worker input")
            (Path(tmp) / Path(name).name).write_bytes(data)
        for output in action["outputs"]:
            target = Path(tmp) / Path(output).name
            source = target.with_suffix("") if "project_root" in action else target.with_suffix(".c")
            compile_object(source, target)
            data = target.read_bytes()
            objects[output] = dict(data=base64.b64encode(data).decode(), sha256=hashlib.sha256(data).hexdigest())
    if os.environ["GUST_STOCK_FAULT"] == "damage":
        objects[action["outputs"][-1]]["sha256"] = "0" * 64
    if os.environ["GUST_STOCK_FAULT"] == "edit":
        # Both workers already have the original header. Change it on the
        # fixture client before either valid reply reaches the adapter.
        if args[1] == "gust-first":
            require(project == barrier.parent, "unexpected fixture directory")
            (project / "src/value.h").write_text("#define VALUE 43\n")
            (barrier / "changed").touch()
        while not (barrier / "changed").exists():
            require(time.monotonic() < deadline, "header never changed")
            time.sleep(0.02)
    print(json.dumps(dict(version=1, decision="executed", image=action["image"],
                          exit_code=0, stdout="", stderr="", outputs=objects)))


def check_verify_pair(root, store, env, gust):
    if not shutil.which("jq") or not Path("/usr/bin/time").is_file():
        print("SKIP saved Verify baseline check (requires jq and GNU time)")
        return
    pair = Path(__file__).resolve().with_name("rebrew-verify-pair.sh")
    baseline = root.parent / "pair"
    root.chmod(0o700)
    shutil.rmtree(root / ".rebrew", ignore_errors=True)
    for name in ("pair", "mismatch", "partial"):
        state = root.parent / name
        shutil.copytree(store, state / "cache/rebrew/experimental-unshare")
        settings = dict(env, GUST_REBREW_VERIFY_PROJECT=str(root), GUST_STOCK_FAULT="",
                        GUST_WORKERS="gust-first")
        if state != baseline:
            settings["GUST_REBREW_VERIFY_BASELINE"] = str(baseline)
        executable = gust
        if name == "mismatch":
            settings["SOURCE_DATE_EPOCH"] = "1700000001"
        if name == "partial":
            executable = state / "partial"
            extra = json.dumps(dict(event="rebrew_fallback", worker="gust-first"))
            executable.write_text(f'#!/bin/sh\necho {shlex.quote(extra)} >&2\nexec {shlex.quote(gust)} "$@"\n')
            executable.chmod(0o700)
        result = subprocess.run([pair, state, executable, env["REBREW_EXECUTABLE"], "wine", "2", "2"],
                                env=settings, text=True, capture_output=True, timeout=60)
        if state == baseline:
            require(result.returncode == 0 and
                    (state / "remote-actions").read_text().splitlines() == ["gust-first"],
                    f"fixed-clock Verify pair failed: {result.stdout}{result.stderr}")
        elif name == "mismatch":
            require(result.returncode == 2 and "build clocks differ" in result.stderr,
                    "mismatched clock was not refused before compilation")
        else:
            require(result.returncode != 0 and "worker fallback" in result.stderr,
                    f"unexpected mixed placement result: {result.stderr}")
    print("Stock unshare Verify pair rejected mismatched clocks and mixed worker/fallback traces")


def check(scratch, env, gust, compiler, fixture, image, tag):
    root = scratch / "native"
    fixture(root)
    tools = scratch / "bin"
    script = str(Path(__file__).resolve())
    # Replace only the final sandbox call. No real image or loader is installed.
    (tools / "sitecustomize.py").write_text(f"""
import os, runpy, sys
if os.path.basename(sys.argv[0]) == "rebrew":
    import rebrew.compiler.unshare as unshare
    unshare.run_unshare = runpy.run_path({script!r})["local"]
    if os.environ.get("GUST_STOCK_PROJECT_LAUNCHER") == "on":
        with open(os.environ["GUST_STOCK_TRACE"], "a") as log:
            print("launcher", file=log)
""")
    sortie = tools / "sortie"
    sortie.write_text(f'#!/bin/sh\nexec {shlex.join([sys.executable, "-I", script])} "$@"\n')
    sortie.chmod(0o700)
    cache = root / "cache"
    store = cache / "rebrew/experimental-unshare"
    export = store / "images-v2" / image.removeprefix("sha256:")
    (export / "rootfs").mkdir(parents=True)
    (export / "image.json").write_text(json.dumps(dict(
        Id=image, RepoTags=[tag], Config=dict(Env=["HOME=/home/rebrew", "WINEPREFIX=/opt/wineprefix"]))))
    (store / "image-tags.json").write_text(json.dumps({tag: image}))
    trace = root / "trace"
    env = dict(env, SOURCE_DATE_EPOCH="1700000000", REBREW_RUNNER="wine",
               REBREW_CONTAINER_RUNTIME="/bin/false", XDG_CONFIG_HOME=str(root / "config"),
               XDG_CACHE_HOME=str(cache), PYTHONDONTWRITEBYTECODE="1", PYTHONPATH=str(tools),
               GUST_STOCK_TRACE=str(trace), GUST_STOCK_CC=compiler, GUST_STOCK_IMAGE=image,
               GUST_STOCK_SECRET="private", GUST_CACHE_DIR=str(root / "gust-cache"),
               GUST_WORKERS=",".join(sorted(WORKERS)), GUST_REBREW="sortie", GUST_SORTIE=str(sortie),
               GUST_WORKER_SLOTS="1")
    env.pop("REBREW_EXECUTION_BACKEND")
    measured = {}

    def run(argv, label, fault=""):
        if (root / ".rebrew").exists():
            shutil.rmtree(root / ".rebrew")
        trace.write_text("")
        barrier = root / label
        barrier.mkdir()
        before = resource.getrusage(resource.RUSAGE_CHILDREN)
        start = time.monotonic()
        settings = dict(env, GUST_STOCK_FAULT=fault, GUST_STOCK_BARRIER=str(barrier))
        if fault == "busy":
            settings["GUST_WORKERS"] = "gust-first"
        result = subprocess.run(argv, cwd=root, capture_output=True, text=True, timeout=60, env=settings)
        after = resource.getrusage(resource.RUSAGE_CHILDREN)
        measured[label] = dict(wall=round(time.monotonic() - start, 3),
                               cpu=round(after.ru_utime + after.ru_stime - before.ru_utime - before.ru_stime, 3))
        require(result.returncode == 0, f"{label} failed: {result.stdout}{result.stderr}")
        events = trace.read_text().splitlines()
        routing = [json.loads(s) for s in result.stderr.splitlines() if s.startswith('{"event":')]
        starts = [r for r in routing if r["event"] == "rebrew_start"]
        results = [r for r in routing if r["event"] in ("rebrew_remote", "rebrew_fallback")]
        if fault == "busy":
            require(len(starts) == 1 and sorted((r["event"], r["worker"]) for r in results) ==
                    [("rebrew_fallback", ""), ("rebrew_remote", "gust-first")],
                    f"declined offer missing from trace: {routing}")
        elif argv[0] == gust:
            expected = 2 if "cmake" in argv else 1
            decision = "rebrew_fallback" if fault else "rebrew_remote"
            require(len(results) == len(starts) == expected and
                    {row["inflight"] for row in starts} == set(range(1, expected + 1)) and
                    {row["event"] for row in results} == {decision} and
                    {row["worker"] for row in results} == set(sorted(WORKERS)[:expected]),
                    f"{label} unexpected placement: {routing} / {events}\n{result.stdout}{result.stderr}")
        return result.stdout, events

    prefix = [gust, "--trace=json"]
    verify = ["rebrew", "verify", "--target", "fixture", "--no-promote",
              "--dry-run", "--no-cache", "--json", "-j", "2"]
    for label, command, fault in (("plain-verify", verify, ""), ("worker-verify", prefix + verify, ""),
                                  ("retry-verify", prefix + verify, "damage")):
        stdout, events = run(command, label, fault)
        verdicts = sorted((row["name"], row["status"]) for row in json.loads(stdout)["results"])
        require(verdicts == [("alpha", "EXACT"), ("beta", "EXACT")], f"{label}: {verdicts}")
        expected = ["preflight"]
        if command[0] == gust:
            expected.append("gust-first-batch")
        if label != "worker-verify":
            expected.append("local-batch")
        require(events == expected, f"{label} unexpected executor: {events}")

    check_verify_pair(root, store, env, gust)
    header = root / "src/value.h"
    header.write_text("#define VALUE 42\n")
    for source in (root / "src").glob("*.c"):
        source.write_text('#include "value.h"\n' + source.read_text().replace("42;", "VALUE;"))
    (root / "CMakeLists.txt").write_text("""cmake_minimum_required(VERSION 3.21)
project(Synthetic C)
set(CMAKE_C_COMPILER_LAUNCHER "${CMAKE_COMMAND};-E;env;GUST_STOCK_PROJECT_LAUNCHER=on")
add_library(probe OBJECT src/alpha.c src/beta.c)
""")
    run(["rebrew", "build", "cmake-toolchain", "--toolchain", "msvc-6.0-sp5",
         "--output", "toolchain"], "generate")
    run(["cmake", "-G", "Ninja", "-S", ".", "-B", "build", "-DCMAKE_BUILD_TYPE=Release",
         "-DCMAKE_TOOLCHAIN_FILE=toolchain/toolchain-msvc-6.0-sp5-docker.cmake"], "configure")
    build = ["cmake", "--build", "build", "--target", "probe", "-j", "2"]

    def rebuild(label, args, fault=""):
        _, events = run(args, label, fault)
        local_calls = sorted(name for name in events if name.startswith("local-"))
        expected = [] if args[0] == gust and not fault else ["local-alpha", "local-beta"]
        local_ok = len(local_calls) == 1 if fault == "busy" else local_calls == expected
        require(events.count("launcher") == 2 and local_ok,
                f"{label} failed launcher or local fallback check: {events}")
        files = sorted((root / "build/CMakeFiles/probe.dir").rglob("*.obj"))
        require([p.name for p in files] == ["alpha.c.obj", "beta.c.obj"], "incomplete objects")
        objects = [path.read_bytes() for path in files]
        for path in files:
            path.unlink()
        return objects

    original = rebuild("plain-cmake", build)
    require(original == rebuild("worker-cmake", prefix + build), "CMake worker output changed")
    require(original == rebuild("retry-cmake", prefix + build, "disconnect"), "local retry changed output")
    require(original == rebuild("busy", prefix + build, "busy"), "busy worker changed output")
    retried = rebuild("concurrent-edit", prefix + build, "edit")
    edited = rebuild("plain-edit", build)
    require(retried == edited, "concurrent edit returned stale worker objects")
    require(all(a != b for a, b in zip(original, edited)), "header edit had no effect")
    require(edited == rebuild("worker-edit", prefix + build), "stale worker output")
    print("Stock unshare: exact Verify batch, parallel CMake, concurrent edit, busy, damage and disconnect retries passed")
    print(json.dumps(measured, sort_keys=True))


if __name__ == "__main__":
    worker(sys.argv[1:])
