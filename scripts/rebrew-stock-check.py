"""Exercise stock Rebrew's OCI and unshare entry points without running PE code."""

import argparse
import fcntl
import json
import os
from pathlib import Path
import runpy
import shlex
import shutil
import struct
import subprocess
import sys
import tempfile


VERSION = "6.195.0"
IMAGE = "sha256:" + "a" * 64
TAG = "rebrew/msvc:6.0-sp5-win32"


def fixture(root: Path) -> None:
    (root / "src").mkdir(parents=True)
    (root / "rebrew-project.toml").write_text("""[project]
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
    metadata = ["format = 3"]
    for index, name in enumerate(("alpha", "beta")):
        address = 0x401000 + 16 * index
        (root / f"src/{name}.c").write_text(
            f"// ADDRESS: FIXTURE 0x{address:08x}\nint {name}(void) {{ return 42; }}\n"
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

    # A minimal PE32 reference with two six-byte functions in .text.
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


def host_path(arg: str) -> Path:
    return Path(arg.removeprefix("Z:").replace("\\", "/"))


def require_lock(path: Path) -> None:
    with path.open("rb") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            return
    raise SystemExit(f"expected Rebrew to hold the Wine {path.name} lock")


def frontend(compiler: str, args: list[str]) -> None:
    if args == ["info"] or args[:1] in (["rm"], ["kill"]):
        return
    if args[:2] in (["image", "inspect"], ["container", "inspect"]):
        print(IMAGE)
        return
    if args[:1] != ["run"] or not {"--pull=never", "--network=none", "--cap-drop=ALL"} <= set(args):
        raise SystemExit("unexpected stock Rebrew OCI request")

    boundary = args.index("--")
    options = args[:boundary]
    image, *argv = args[boundary + 1:]
    entry = options[options.index("--entrypoint") + 1]
    project = Path(os.environ["GUST_STOCK_PROJECT"])
    runner = os.environ["REBREW_RUNNER"]
    if entry == "/usr/bin/wine":
        prefix_arg, = [option for option in options if option.startswith("WINEPREFIX=")]
        prefix = Path(prefix_arg.removeprefix("WINEPREFIX=")).resolve()
        if runner != "wine" or not prefix.is_relative_to(Path(os.environ["XDG_CACHE_HOME"])):
            raise SystemExit("unexpected Wine prefix")
        require_lock(prefix / ".init.lock")
        if argv == ["wineboot", "-u"] and image == TAG:
            with Path(os.environ["GUST_STOCK_TRACE"]).open("a") as trace:
                print("wineboot_locked", file=trace)
            return
        require_lock(prefix / ".run.lock")
    work = options[options.index("-w") + 1]
    if work == "/work":
        mounts = [options[i + 1] for i, option in enumerate(options) if option == "-v"]
        working_mount, = [mount.removesuffix(":/work") for mount in mounts if mount.endswith(":/work")]
        workdir = Path(working_mount).resolve()
        if entry != "/usr/local/bin/cl" or image != IMAGE or "/c" not in argv:
            raise SystemExit("expected Verify batch at the pinned image")
        if not workdir.is_relative_to(Path(os.environ["XDG_CACHE_HOME"])):
            raise SystemExit("unexpected Verify staging directory")
        if "--cidfile" not in options:
            raise SystemExit("expected a Verify container receipt")
        Path(options[options.index("--cidfile") + 1]).write_text("b" * 64)
        sources = sorted(proj for proj in argv if proj.endswith(".c"))
        if sources != ["alpha.c", "beta.c"]:
            raise SystemExit("expected both Verify translation units in one OCI request")
        compiles = [(workdir / name, workdir / Path(name).with_suffix(".obj")) for name in sources]
        event = "verify_batch"
    else:
        expected_entry = "/usr/bin/wine" if runner == "wine" else "/bin/sh"
        if entry != expected_entry or image != TAG or not Path(work).is_absolute():
            raise SystemExit("expected the CMake stock compiler wrapper")
        if argv[-1] == "CMakeCCompilerId.c":
            # This fixture has no PE linker.
            raise SystemExit(1)
        tool_at = 0 if runner == "wine" else 3
        if len(argv) <= tool_at or not argv[tool_at].endswith("/CL.EXE") or "-c" not in argv:
            raise SystemExit("expected a CMake compile-only action")
        source = host_path(argv[-1])
        output_arg, = [arg[3:] for arg in argv if arg.startswith("/Fo")]
        output = (Path(work) / host_path(output_arg)).resolve()
        if (source != project / "src/alpha.c" or not output.is_relative_to(project / "build")
                or os.environ.get("GUST_STOCK_PROJECT_LAUNCHER") != "on"):
            raise SystemExit("unexpected CMake source or object path")
        workdir = Path(work)
        compiles = [(source, output)]
        event = "cmake_compile"
    for source, output in compiles:
        subprocess.run([compiler, "-O2", "-c", str(source), "-o", str(output)],
                       cwd=workdir, check=True, timeout=15)
    with Path(os.environ["GUST_STOCK_TRACE"]).open("a") as trace:
        print(event, file=trace)


def run_pair(root: Path, prefix: list[str], env: dict[str, str]) -> tuple[bytes, list[str]]:
    fixture(root)
    env = dict(env, GUST_STOCK_PROJECT=str(root), GUST_STOCK_TRACE=str(root / "frontend.log"),
               XDG_CACHE_HOME=str(root / "cache"), XDG_CONFIG_HOME=str(root / "config"),
               GUST_CACHE_DIR=str(root / "gust-cache"))

    def run(args: list[str]) -> str:
        result = subprocess.run(args, cwd=root, env=env, capture_output=True, text=True, timeout=60)
        if result.returncode:
            raise SystemExit(f"{' '.join(args)}: exit {result.returncode}\n{result.stdout}{result.stderr}")
        return result.stdout

    rebrew = [*prefix, "rebrew"]
    report = json.loads(run([*rebrew, "verify", "--target", "fixture", "--no-promote",
                             "--dry-run", "--no-cache", "--json", "-j", "2"]))
    verdicts = sorted((row["name"], row["status"]) for row in report["results"])
    if verdicts != [("alpha", "EXACT"), ("beta", "EXACT")]:
        raise SystemExit(f"unexpected Verify verdicts: {verdicts}")
    run([*rebrew, "build", "cmake-toolchain", "--toolchain", "msvc-6.0-sp5", "--output", "toolchain"])
    (root / "CMakeLists.txt").write_text("""cmake_minimum_required(VERSION 3.21)
project(Synthetic C)
set(CMAKE_C_COMPILER_LAUNCHER "${CMAKE_COMMAND};-E;env;GUST_STOCK_PROJECT_LAUNCHER=on")
add_library(probe OBJECT src/alpha.c)
""")
    run([*prefix, "cmake", "-G", "Ninja", "-S", ".", "-B", "build",
         "-DCMAKE_TOOLCHAIN_FILE=toolchain/toolchain-msvc-6.0-sp5-docker.cmake"])
    run([*prefix, "cmake", "--build", "build", "--target", "probe"])
    events = (root / "frontend.log").read_text().splitlines()
    expected_events = ["verify_batch", "cmake_compile"]
    if env["REBREW_RUNNER"] == "wine":
        expected_events.insert(1, "wineboot_locked")
    if events != expected_events:
        raise SystemExit(f"unexpected OCI compiler actions: {events}")
    obj, = (root / "build").rglob("alpha.c.obj")
    data = obj.read_bytes()
    if len(data) < 20 or struct.unpack_from("<H", data)[0] != 0x14C:
        raise SystemExit("expected a CMake i386 COFF object")
    return data, events


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--gust", required=True, type=Path)
    parser.add_argument("--rebrew", default="rebrew")
    parser.add_argument("--compiler", help="i686 MinGW-w64 GCC or Clang")
    args = parser.parse_args()
    rebrew = shutil.which(args.rebrew)
    compiler = (shutil.which(args.compiler) if args.compiler else
                shutil.which("i686-w64-mingw32-gcc") or shutil.which("clang"))
    if not rebrew or not compiler or not shutil.which("cmake") or not shutil.which("ninja"):
        parser.error("install pinned Rebrew, i686 MinGW-w64 GCC or Clang, CMake and Ninja")
    rebrew = os.path.abspath(rebrew)
    compiler = os.path.abspath(compiler)
    gust = str(args.gust.resolve(strict=True))
    with tempfile.TemporaryDirectory(prefix="gust-rebrew-stock-") as temp:
        scratch = Path(temp)
        tools = scratch / "bin"
        tools.mkdir()
        if Path(compiler).name.startswith("clang"):
            cross = tools / "cc"
            cross.write_text(f'#!/bin/sh\nexec {shlex.quote(compiler)} --target=i686-windows-gnu "$@"\n')
            cross.chmod(0o700)
            compiler = str(cross)
        docker = tools / "docker"
        command = [sys.executable, str(Path(__file__).resolve()), "--frontend", compiler]
        docker.write_text(f'#!/bin/sh\nexec {shlex.join(command)} "$@"\n')
        docker.chmod(0o700)
        (tools / "rebrew").symlink_to(rebrew)
        for tool in ("wine", "wine64", "wineserver", "wineboot", "wibo", "zine", "podman", "nerdctl", "unshare"):
            (tools / tool).symlink_to("/bin/false")
        env = {
            key: value for key, value in os.environ.items()
            if not key.startswith(("REBREW_", "GUST_")) and key != "SOURCE_DATE_EPOCH"
        }
        env.update(PATH=f"{tools}{os.pathsep}{os.environ['PATH']}", LC_ALL="C", TZ="UTC0",
                   REBREW_EXECUTABLE=rebrew, REBREW_EXECUTION_BACKEND="docker",
                   GUST_WORKERS="off", GUST_KEEPALIVE="off")
        version = subprocess.check_output([rebrew, "--version"], env=env, text=True, timeout=15)
        if version.split()[:2] != ["rebrew", VERSION]:
            raise SystemExit(f"expected stock Rebrew {VERSION}, got {version.strip()}")
        for runner in ("zine", "wine"):
            runner_env = dict(env, REBREW_RUNNER=runner)
            plain = run_pair(scratch / f"{runner}-plain", [], runner_env)
            wrapped = run_pair(scratch / f"{runner}-wrapped", [gust, "--local"], runner_env)
            if plain != wrapped:
                raise SystemExit(f"Gust changed the {runner} CMake object or OCI compiler actions")
            print(f"Stock Rebrew {runner} OCI seam: two exact Verify verdicts and identical CMake objects")
        print("Stock Rebrew Wine OCI holds the prefix run lock during CMake compiler requests")
        check = runpy.run_path(str(Path(__file__).with_name("rebrew_stock_unshare.py")))["check"]
        check(scratch, env, gust, compiler, fixture, IMAGE, TAG)


if __name__ == "__main__":
    if sys.argv[1:2] == ["--frontend"]:
        frontend(sys.argv[2], sys.argv[3:])
    else:
        main()
