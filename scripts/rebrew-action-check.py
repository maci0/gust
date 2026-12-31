"""Compare native and Gust builds with a prepared image and a loopback executor."""

import argparse
import json
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import tempfile


TAG = "rebrew/msvc:6.0-sp5-win32"


def fixture(root: Path) -> None:
    (root / "src").mkdir(parents=True)
    (root / "rebrew-project.toml").write_text("""\
[project]
default_target = "fixture"
[targets.fixture]
binary = "fixture.exe"
reversed_dir = "src"
module = "FIXTURE"
[compiler]
profile = "msvc-6.0-sp5"
execution_backend = "unshare"
base_cflags = "/c /nologo"
includes = "src"
""")
    (root / "src/value.h").write_text("#define VALUE 42\n")
    metadata = ["format = 3"]
    for index, name in enumerate(("alpha", "beta")):
        address = 0x401000 + 16 * index
        (root / f"src/{name}.c").write_text(
            f'#include "value.h"\n// ADDRESS: FIXTURE 0x{address:08x}\n'
            f"int {name}(void) {{ return VALUE; }}\n"
        )
        metadata.append(f'''
["FIXTURE.0x{address:08x}"]
file = "src/{name}.c"
symbol = "_{name}"
name = "{name}"
kind = "FUNCTION"
status = "STUB"
size = 6
''')
    (root / "rebrew-functions.toml").write_text("\n".join(metadata))

    # Minimal PE32 reference with two functions in .text.
    reference = bytearray(1024)
    reference[:2] = b"MZ"
    struct.pack_into("<I", reference, 60, 128)
    struct.pack_into("<4sHHIIIHH", reference, 128, b"PE\0\0", 0x14C, 1, 0, 0, 0, 224, 0x102)
    optional = 152
    struct.pack_into("<H", reference, optional, 0x10B)
    struct.pack_into("<I", reference, optional + 4, 22)
    struct.pack_into("<IIIIII", reference, optional + 16, 0x1000, 0x1000, 0, 0x400000, 4096, 512)
    struct.pack_into("<II", reference, optional + 56, 8192, 512)
    struct.pack_into("<H", reference, optional + 68, 3)
    struct.pack_into("<I", reference, optional + 92, 16)
    struct.pack_into("<8sIIIIIIHHI", reference, optional + 224, b".text", 22, 4096,
                     512, 512, 0, 0, 0, 0, 0x60000020)
    code = bytes.fromhex("b82a000000c3")
    reference[512:518] = code
    reference[528:534] = code
    (root / "fixture.exe").write_bytes(reference)


def seed_image(cache: Path, prepared: Path, image: str) -> None:
    root = cache / "rebrew/experimental-unshare"
    (root / "images-v2").mkdir(parents=True)
    export = image.removeprefix("sha256:")
    subprocess.run(["cp", "-a", "--reflink=auto", str(prepared / "images-v2" / export),
                    str(root / "images-v2")], check=True, timeout=60)
    (root / "image-tags.json").write_text(json.dumps({TAG: image}) + "\n")


def checked_run(name: str, cmd: list[str], project: Path, env: dict[str, str]) -> tuple[list[tuple[str, str]], list[dict]]:
    fixture(project)
    args = ["verify", "--target", "fixture", "--no-promote", "--dry-run", "--no-cache",
            "--json", "-j", "2"]
    result = subprocess.run([*cmd, "-vv", *args], cwd=project, env=env, text=True, capture_output=True, timeout=90)
    if result.returncode:
        raise SystemExit(f"{name} exited {result.returncode}\n{result.stdout}{result.stderr}")
    report = json.loads(result.stdout)
    verdicts = sorted((row["name"], row["status"]) for row in report["results"])
    if verdicts != [("alpha", "EXACT"), ("beta", "EXACT")]:
        raise SystemExit(f"{name} produced unexpected verdicts {verdicts}\n{result.stderr}")
    trace = [json.loads(line) for line in result.stderr.splitlines() if line.startswith('{"event":')]
    if trace and "compile action accepted: /work/alpha.obj, /work/beta.obj" not in result.stderr:
        raise SystemExit(f"{name} did not accept both batch outputs\n{result.stderr}")
    return verdicts, trace


def check_cmake(project: Path, gust: str, native_env: dict[str, str], worker_env: dict[str, str]) -> None:
    fixture(project)
    (project / "src/gamma.c").write_text('#include "value.h"\nint gamma(void) { return VALUE; }\n')
    (project / "CMakeLists.txt").write_text("""\
cmake_minimum_required(VERSION 3.21)
project(RebrewActions C)
set(CMAKE_C_COMPILER_LAUNCHER "${CMAKE_COMMAND};-E;env;REBREW_LOOPBACK_LAUNCHER=1")
add_library(probe OBJECT src/alpha.c src/beta.c src/gamma.c)
""")
    build = project / "build"

    def run(command: list[str], cwd: Path, env: dict[str, str]) -> subprocess.CompletedProcess[str]:
        result = subprocess.run(command, cwd=cwd, env=env, text=True, capture_output=True, timeout=90)
        if result.returncode:
            raise SystemExit(f"{' '.join(command)} exited {result.returncode}\n{result.stdout}{result.stderr}")
        return result

    run(["rebrew", "build", "cmake-toolchain", "--toolchain", "msvc-6.0-sp5",
         "--output", "toolchain"], project, native_env)
    toolchain = project / "toolchain/toolchain-msvc-6.0-sp5-docker.cmake"
    run(["cmake", "-G", "Ninja", "-S", ".", "-B", str(build), "-DCMAKE_BUILD_TYPE=Release",
         f"-DCMAKE_TOOLCHAIN_FILE={toolchain}"], project, native_env)
    commands = run(["ninja", "-C", str(build), "-t", "commands", "probe"], project, native_env).stdout
    if commands.count("REBREW_LOOPBACK_LAUNCHER=1") != 3 or "/Zm1000" not in commands:
        raise SystemExit("expected CMake's project launcher and MSVC heap flag in the compile graph")

    build_args = ["cmake", "--build", str(build), "--target", "probe", "-j", "3"]
    object_tree = build / "CMakeFiles/probe.dir"
    run(build_args, project, native_env)
    native = {path: path.read_bytes() for path in object_tree.rglob("*.obj")}
    if sorted(path.name for path in native) != ["alpha.c.obj", "beta.c.obj", "gamma.c.obj"]:
        raise SystemExit(f"unexpected native CMake outputs: {[path.name for path in native]}")
    for path in native:
        path.unlink()
    cache = project / ".rebrew/compile_cache"
    if cache.exists():
        shutil.rmtree(cache)

    result = run([gust, "--trace=json", *build_args], project.parent,
                 dict(worker_env, REBREW_LOG_LEVEL="debug"))
    trace = [json.loads(line) for line in result.stderr.splitlines() if line.startswith('{"event":')]
    events = sorted(row["event"] for row in trace)
    if events != ["rebrew_remote"] * 3 + ["rebrew_start"] * 3 or any(
        row["worker"] != "gust-loopback" for row in trace
    ):
        raise SystemExit(f"expected three accepted CMake actions, got {trace}\n{result.stdout}{result.stderr}")
    replay = {path: path.read_bytes() for path in object_tree.rglob("*.obj")}
    if native != replay:
        raise SystemExit("Gust CMake objects differ from native")
    accepted = {line.split("compile action accepted: ", 1)[1]
                for line in (result.stdout + "\n" + result.stderr).splitlines()
                if "compile action accepted: " in line}
    if accepted != {str(path) for path in native}:
        raise SystemExit(f"Rebrew did not confirm every CMake object: {accepted}\n{result.stdout}{result.stderr}")
    print("Native and loopback CMake produced three byte-identical MSVC Wine objects")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--gust", type=Path, required=True)
    parser.add_argument("--rebrew", required=True, help="matching Rebrew producer and executor")
    parser.add_argument("--prepared", required=True, type=Path, help="Rebrew experimental-unshare cache")
    parser.add_argument("--scratch-parent", type=Path, default=Path("/var/tmp"))
    parser.add_argument("--cmake", action="store_true", help="also check CMake with a compatible worker")
    args = parser.parse_args()
    rebrew = shutil.which(args.rebrew)
    if rebrew is None:
        parser.error("--rebrew must name an installed executable")
    image = json.loads((args.prepared / "image-tags.json").read_text()).get(TAG)
    if not isinstance(image, str) or not re.fullmatch(r"sha256:[0-9a-f]{64}", image):
        parser.error(f"prepare {TAG} before running this check")
    gust = str(args.gust.resolve(strict=True))
    with tempfile.TemporaryDirectory(prefix="gust-action-check-", dir=args.scratch_parent) as temp:
        root = Path(temp).resolve()
        tools = root / "bin"
        tools.mkdir()
        (tools / "rebrew").symlink_to(os.path.abspath(rebrew))
        home = root / "home"
        worker_tools = home / ".local/bin"
        worker_tools.mkdir(parents=True)
        (worker_tools / "rebrew").symlink_to(os.path.abspath(rebrew))
        worker = tools / "sortie"
        worker.write_text("""\
#!/bin/sh
set -eu
test "$#" = 4 && test "$1" = exec && test "$2" = gust-loopback && test "$3" = --
test "$4" = 'PATH="$HOME/.local/bin:$PATH" exec rebrew toolchain execute-action'
exec /bin/sh -c "$4"
""")
        worker.chmod(0o700)
        env = {key: value for key, value in os.environ.items()
               if not key.startswith(("REBREW_", "GUST_"))}
        env.update(HOME=str(home), PATH=f"{tools}{os.pathsep}{os.environ['PATH']}",
                   XDG_CONFIG_HOME=str(root / "config"), SOURCE_DATE_EPOCH="1700000000",
                   REBREW_RUNNER="wine", REBREW_CONTAINER_RUNTIME="/bin/false",
                   PYTHONDONTWRITEBYTECODE="1", GUST_KEEPALIVE="off")
        prepared = args.prepared.resolve(strict=True)
        local_cache = root / "native-cache"
        worker_cache = root / "worker-cache"
        seed_image(local_cache, prepared, image)
        seed_image(worker_cache, prepared, image)
        native_env = dict(env, XDG_CACHE_HOME=str(local_cache), REBREW_EXECUTABLE=str(tools / "rebrew"))
        worker_env = dict(env, XDG_CACHE_HOME=str(worker_cache), GUST_REBREW="sortie",
                          GUST_WORKERS="gust-loopback", GUST_SORTIE=str(worker),
                          GUST_CACHE_DIR=str(root / "gust-cache"))
        checked_run("native", [str(tools / "rebrew")], root / "native", native_env)
        _, trace = checked_run("loopback", [gust, "--trace=json", "rebrew"], root / "loopback",
                               worker_env)
        events = [row["event"] for row in trace]
        if events != ["rebrew_start", "rebrew_remote"] or any(row["worker"] != "gust-loopback" for row in trace):
            raise SystemExit(f"expected one accepted two-source worker batch, got {trace}")
        print("Native and loopback Verify matched two exact bindings using one real MSVC Wine batch")
        if args.cmake:
            check_cmake(root / "cmake", gust, native_env, dict(worker_env, GUST_WORKER_SLOTS="3"))


if __name__ == "__main__":
    main()
