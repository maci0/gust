"""Check the Gust worker bridge with synthetic legacy MSVC compile actions."""

import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import shlex
import socket
import subprocess
import sys
import tempfile


def action(image: str, sources: dict[str, str]) -> dict:
    return {
        "version": 1,
        "profile": "msvc-6.0-sp5",
        "image": image,
        "runner": "wine",
        "argv": ["/nologo", "/c", "/O2", *sources],
        "timeout_ms": 60_000,
        "source_date_epoch": "1735689600",
        "inputs": {name: base64.b64encode(text.encode()).decode() for name, text in sources.items()},
        "outputs": [Path(name).with_suffix(".obj").name for name in sources],
    }


def check_result(request: dict, response: dict) -> dict[str, str]:
    if response.get("decision") != "compiled" or response.get("exit_code") != 0:
        raise SystemExit("synthetic Wine action did not compile on the worker")
    if response.get("image") != request["image"] or set(response.get("outputs", {})) != set(request["outputs"]):
        raise SystemExit("worker image or output inventory differs")
    outputs = {}
    for name, result in response["outputs"].items():
        data = base64.b64decode(result["data"], validate=True)
        digest = hashlib.sha256(data).hexdigest()
        if data[:2] != b"\x4c\x01" or digest != result["sha256"]:
            raise SystemExit("worker did not return verified i386 COFF")
        outputs[name] = digest
    return outputs


def child() -> None:
    data = sys.stdin.buffer.readline()
    with socket.socket(socket.AF_UNIX) as peer:
        peer.settimeout(65)
        peer.connect(os.environ["GUST_REBREW_SOCKET"])
        peer.sendall(data)
        with peer.makefile("rb") as reply:
            sys.stdout.buffer.write(reply.readline(32 * 1024 * 1024 + 1))


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--gust", required=True, type=Path)
    parser.add_argument("--image", required=True)
    parser.add_argument("--local-worker", type=Path, help="optional helper with the same prepared image")
    args = parser.parse_args()
    checks = [
        action(args.image, {"one.c": "int one(void) { return 105; }\n"}),
        action(args.image, {"one.c": "int one(void) { return 106; }\n", "two.c": "int two(void) { return 207; }\n"}),
    ]
    for value in (11, 12):
        request = action(args.image, {"include.c": "#include <value.h>\nint include(void) { return VALUE; }\n"})
        request["version"] = 2
        request["argv"].insert(0, "/I/var/tmp/gust-rebrew-project/src")
        request["project_inputs"] = {"src/value.h": base64.b64encode(f"#define VALUE {value}\n".encode()).decode()}
        checks.append(request)
    with tempfile.TemporaryDirectory(prefix="gust-rb-smoke-") as directory:
        launcher = Path(directory) / "rebrew"
        command = shlex.join([sys.executable, str(Path(__file__).resolve()), "--child"])
        launcher.write_text(f"#!/bin/sh\nexec {command}\n", encoding="utf-8")
        launcher.chmod(0o700)
        env = dict(os.environ, PATH=f"{directory}:{os.environ['PATH']}", GUST_REBREW="sortie")
        reports = []
        for request in checks:
            encoded = json.dumps(request) + "\n"
            result = subprocess.run(
                [str(args.gust.resolve()), "--trace=json", "rebrew"], input=encoded,
                capture_output=True, text=True, timeout=70, check=True, env=env,
            )
            trace = [json.loads(line) for line in result.stderr.splitlines() if line.startswith("{")]
            if sum(event.get("event") == "rebrew_remote" for event in trace) != 1:
                raise SystemExit("synthetic action lacks a verified remote trace")
            remote = json.loads(result.stdout)
            reports.append(check_result(request, remote))
            if args.local_worker is not None:
                plain = subprocess.run(
                    [str(args.local_worker.resolve())], input=encoded, capture_output=True,
                    text=True, timeout=70, check=True,
                )
                if reports[-1] != check_result(request, json.loads(plain.stdout)):
                    raise SystemExit("worker output differs from the local Wine toolchain")
    if reports[0]["one.obj"] == reports[1]["one.obj"]:
        raise SystemExit("edited source produced the original object")
    if reports[2]["include.obj"] == reports[3]["include.obj"]:
        raise SystemExit("edited header produced the original object")
    print(json.dumps({"remote_actions": len(reports), "objects": sum(map(len, reports)), "local_parity": args.local_worker is not None}))


if __name__ == "__main__":
    if sys.argv[1:] == ["--child"]:
        child()
    else:
        main()
