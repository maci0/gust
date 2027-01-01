"""Per-build import adapter for Rebrew's pinned, pre-action-socket release."""

import os
import sys


def _installed_package():
    # Delegate to the original loader, including editable installations.
    original = sys.path[:]
    sys.path[:] = [p for p in original if os.path.abspath(p) != _directory]
    del sys.modules[__name__]
    try:
        return __import__(__name__)
    finally:
        sys.path[:] = original


def _require(condition):
    if not condition:
        raise ValueError("leave invocation with Rebrew")


def _project_path(value, root):
    from pathlib import Path

    path = Path(value.removeprefix("Z:").replace("\\", "/"))
    _require(path.is_relative_to(root) and path.resolve() == path)
    return path


def _layout(run, argv):
    from pathlib import Path
    from rebrew.buildsys import cmake_cache as cache

    project = run.project_cwd is not None
    stage = run.workdir
    _require(stage.is_absolute() and stage.resolve() == stage)
    if project:
        root = stage
        _require(not run.mounts and run.project_cwd.is_relative_to(root))
        _require(argv[:2] == ["/usr/local/bin/rebrew-clock", "/usr/bin/wine"])
        _require(argv[2] == run.spec.tool_root + "/CL.EXE")
        flags = argv[3:]
    else:
        _require(argv[0] == "/usr/local/bin/cl" and run.mounts)
        root = Path(run.mounts[0][0])
        _require(root.is_absolute() and root.resolve() == root)
        for source, dest in run.mounts:
            _require(source == dest and _project_path(source, root).is_dir())
        flags = argv[1:]
    _require((root / "rebrew-project.toml").is_file())
    _require("/c" in flags or "-c" in flags)
    includes, sources, objects = [], [], []
    directories = {str(run.project_cwd or "/work")}
    for arg in flags:
        option = arg[1:] if arg.startswith(("-", "/")) else ""
        if cache._SAFE_FLAG.fullmatch(option) or option == "Zm1000":
            continue
        if option.startswith(("D", "U")):
            _require(cache._DEFINE.fullmatch(option[1:]) and
                     not any(token in option.encode() for token in cache._UNSAFE_TEXT))
        elif option.startswith("I"):
            directory = _project_path(option[1:], root)
            _require(directory.is_dir())
            includes.append(directory)
            directories.add(str(directory))
        elif option.startswith("Fd") and project:
            # /Fd names the PDB directory. No debug or incremental flags are admitted.
            directory = _project_path(option[2:], root)
            _require(directory.is_dir())
            directories.add(str(directory))
        elif option.startswith("Fo"):
            objects.append(option[2:])
        elif not option and arg.lower().endswith((".c", ".cc", ".cpp", ".cxx")):
            if project:
                sources.append(_project_path(arg, root))
            else:
                _require(Path(arg).name == arg and "\\" not in arg)
                sources.append(stage / arg)
        else:
            raise ValueError("unsupported CL argument")
    _require(1 <= len(sources) <= 64)
    if project:
        _require(len(sources) == len(objects) == 1)
        obj = _project_path(objects[0], root)
        outputs = {str(obj): obj}
        directories.add(str(obj.parent))
    else:
        if objects:
            _require(len(sources) == len(objects) == 1)
        else:
            objects = [source.with_suffix(".obj").name for source in sources]
        _require(all(name == Path(name).name and "\\" not in name for name in objects))
        outputs = {"/work/" + name: stage / name for name in objects}
    _require(len(outputs) == len(sources))
    for obj in outputs.values():
        _require(obj.suffix.lower() == ".obj" and obj.parent.is_dir())
        _require(all(entry.name.casefold() != obj.name.casefold() for entry in obj.parent.iterdir()))
    return root, includes, sources, outputs, sorted(directories)


def _inputs(run, includes, sources):
    import hashlib
    import stat
    from rebrew.buildsys import cmake_cache as cache

    inputs = {}
    todo = list(sources)
    total = 0
    while todo:
        path = todo.pop()
        guest = str(path) if run.project_cwd or path.parent != run.workdir else "/work/" + path.name
        if guest in inputs:
            continue
        _require(len(inputs) < 4096 and path.resolve() == path)
        with open(path, "rb", opener=lambda name, flags: os.open(
                name, flags | os.O_NONBLOCK | os.O_NOFOLLOW)) as src:
            _require(stat.S_ISREG(os.fstat(src.fileno()).st_mode))
            data = src.read((8 << 20) + 1)
        total += len(data)
        _require(len(data) <= 8 << 20 and total <= 24 << 20 and b"\x00" not in data)
        _require(data.isascii() and cache._ordinary_text(data))
        inputs[guest] = dict(host=str(path), size=len(data), sha256=hashlib.sha256(data).hexdigest())
        for kind, name in cache.include_specs(data.decode("ascii")):
            # Limit the first route to direct, literal headers. Reject ambiguous
            # case or search order instead of approximating Wine's file lookup.
            _require(path in sources and kind == "quote" and name.lower().endswith(
                (".h", ".hh", ".hpp", ".hxx", ".inc", ".inl")))
            matches = {entry for directory in (path.parent, *includes)
                       for entry in directory.iterdir() if entry.name.casefold() == name.casefold()}
            header, = matches
            _require(header.name == name)
            todo.append(header)
    return inputs


def _offer(run, toolchain):
    import json
    from rebrew.compiler import unshare

    spec = run.spec
    _require(spec.name in ("msvc-6.0-sp5", "msvc-6.0-sp5-pp", "msvc-6.0-sp5-crt"))
    _require(spec.runtime == "wine" and toolchain.image_uses_wine(spec))
    _require(spec.family == "msvc" and spec.bits in (None, 32) and spec.image.endswith("-win32"))
    _require(run.image_id and toolchain.image_content_id(run.image_id) == run.image_id)
    _require(unshare.recorded_image_id(spec.image) == run.image_id)
    directory = unshare._cache_root() / "images-v2" / run.image_id.removeprefix("sha256:")
    info = json.loads((directory / "image.json").read_bytes())
    _require(info["Id"] == run.image_id and spec.image in info["RepoTags"])
    profile = unshare._profile(directory / "rootfs", info, directory, run.args,
                               spec.image_entrypoint, run.workdir, run.mounts,
                               toolchain.image_compile_env(spec), run.project_cwd)
    process = profile["process"]
    env = dict(item.split("=", 1) for item in process["env"])
    _require(env.get("SOURCE_DATE_EPOCH") and env.get("REBREW_RUNNER", "wine") == "wine")
    argv = process["args"]
    root, includes, sources, outputs, dirs = _layout(run, argv)
    request = dict(protocol="gust-stock-rebrew", version=1, toolchain=spec.name,
                   image=run.image_id, runner="wine", argv=argv, env=env, cwd=process["cwd"],
                   timeout_ms=int(run.timeout * 1000), inputs=_inputs(run, includes, sources),
                   directories=dirs, outputs=sorted(outputs))
    if run.project_cwd:
        request["project_root"] = str(root)
    return request, outputs


def _publish(outputs, objects):
    import base64
    import hashlib
    import tempfile
    from contextlib import ExitStack
    from pathlib import Path

    _require(objects.keys() == outputs.keys())
    with ExitStack() as cleanup:
        staged = []
        for guest, target in outputs.items():
            obj = objects[guest]
            data = base64.b64decode(obj["data"], validate=True)
            _require(hashlib.sha256(data).hexdigest() == obj["sha256"])
            folder = cleanup.enter_context(tempfile.TemporaryDirectory(
                dir=target.parent, ignore_cleanup_errors=True))
            temp = Path(folder) / "object"
            temp.write_bytes(data)
            staged.append((temp, target))
        installed = []
        try:
            for temp, target in staged:
                os.link(temp, target)
                installed.append((temp, target))
        except OSError:
            for temp, target in installed:
                if target.exists() and temp.samefile(target):
                    target.unlink()
            raise


def _execute(run, toolchain, address):
    import json
    import socket

    request, outputs = _offer(run, toolchain)
    data = json.dumps(request, separators=(",", ":")).encode() + b"\n"
    _require(len(data) <= 4 << 20)
    with socket.socket(socket.AF_UNIX) as conn:
        conn.settimeout(min(5, run.timeout))
        conn.connect(address)
        conn.sendall(data)
        conn.settimeout(run.timeout)
        with conn.makefile("rb") as stream:
            line = stream.readline((64 << 20) + 1)
        _require(len(line) <= 64 << 20 and line.endswith(b"\n"))
        result = json.loads(line)
        _require(result["version"] == 1 and result["decision"] == "executed" and
                 result["image"] == run.image_id and result["exit_code"] == 0)
        _require(_offer(run, toolchain) == (request, outputs))
        completed = toolchain.RunResult(0, result["stdout"], result["stderr"],
                                        backend="unshare", image_id=run.image_id)
        _publish(outputs, result["outputs"])
        # Wait for the coordinator to record placement before the build exits.
        # A lost acknowledgement must never run a published compile twice.
        try:
            conn.settimeout(5)
            conn.sendall(b"+")
            conn.recv(1)
        except OSError:
            pass
        return completed


def _install(package):
    import hashlib
    from pathlib import Path

    address = os.path.join(_directory, "compiler.sock")
    if (os.environ.get("REBREW_ACTION_SOCKET") != address or
            os.environ.get("GUST_REBREW_SOCKET") != address or
            os.environ.get("REBREW_RUNNER", "wine") != "wine" or
            os.environ.get("REBREW_EXECUTION_BACKEND", "unshare") != "unshare" or
            getattr(package, "__version__", "") != "6.195.0" or
            os.path.basename(sys.argv[0]) != "rebrew" or
            not ("verify" in sys.argv[1:] or sys.argv[1:4] == ["build", "driver", "cl"])):
        return
    root = Path(package.__file__).parent
    for name, digest in {
        "compiler/toolchain.py": "1ad73560d42f2dc7a07f07522c28476283dc429103599050c8269aca11ca6859",
        "compiler/unshare.py": "465dafd35f5086c07ccabc60056f6ee86661ed592d6af6c6f5e56b49252e6b6d",
        "buildsys/cmake_cache.py": "e2a91dad2cfcf8770ad57588d050d5da737d69b0ef56f74dc70f911da8d3a4db",
    }.items():
        if hashlib.sha256((root / name).read_bytes()).hexdigest() != digest:
            return
    from rebrew.compiler import toolchain

    original = toolchain._run_unshare_compiler

    def dispatch(run):
        try:
            return _execute(run, toolchain, address)
        except Exception:
            pass
        # Keep adapter failures out of native exception chains.
        return original(run)

    toolchain._run_unshare_compiler = dispatch


_directory = os.path.dirname(os.path.dirname(__file__))
_package = _installed_package()
try:
    _install(_package)
except Exception:
    pass
