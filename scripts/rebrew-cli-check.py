"""Compare the installed Rebrew schema and its documented help surface."""

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--gust", type=Path, required=True)
    parser.add_argument("--rebrew", default="rebrew")
    args = parser.parse_args()
    rebrew = shutil.which(args.rebrew)
    if rebrew is None:
        parser.error("Rebrew executable is required")
    gust = args.gust.resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="gust-rebrew-cli-") as directory:
        root = Path(directory)
        tools = root / "bin"
        tools.mkdir()
        installed = tools / "rebrew"
        installed.symlink_to(os.path.abspath(rebrew))
        env = dict(os.environ, PATH=f"{tools}{os.pathsep}{os.environ['PATH']}")
        env.update(LC_ALL="C", TERM="dumb", COLUMNS="100", GUST_TRACE="0", PYTHONDONTWRITEBYTECODE="1")

        def run(prefix: list[str], words: tuple[str, ...]) -> tuple[int, bytes, bytes]:
            result = subprocess.run(
                [*prefix, "--no-input", "--no-color", *words],
                cwd=root, env=env, capture_output=True, timeout=20,
            )
            return result.returncode, result.stdout, result.stderr

        def compare(words: tuple[str, ...], expected: int | None = 0) -> bytes:
            plain = run([str(installed)], words)
            wrapped = run([str(gust), "rebrew"], words)
            if plain != wrapped or (expected is not None and plain[0] != expected):
                raise SystemExit(f"Rebrew parity failed for {words!r}: plain={plain[0]}, Gust={wrapped[0]}")
            if plain[0] == 0 and not plain[1]:
                raise SystemExit(f"Rebrew returned empty stdout for {words!r}")
            return plain[1]

        schema = json.loads(compare(("schema",)))
        leaves = {tuple(command["name"].split()) for command in schema["commands"]}
        if not leaves or not any(len(leaf) > 1 for leaf in leaves):
            raise SystemExit("expected a schema with nested Rebrew commands")
        pages = {leaf[:depth] for leaf in leaves for depth in range(len(leaf) + 1)}
        for path in sorted(pages):
            compare((*path, "--help"))
        # Two genuine parse failures exercise both root and nested dispatch.
        compare(("gust-cli-check-unknown-command",), expected=2)
        compare(("source", "binding", "gust-cli-check-unknown-command"), expected=2)
        print(json.dumps({
            "version": compare(("--version",)).decode().strip(),
            "schema_commands": len(leaves),
            "root_command_pages": sum(len(page) == 1 for page in pages),
            "nested_command_pages": sum(len(page) > 1 for page in pages),
            "help_pages_including_root": len(pages),
            "parse_error_pairs": 2,
        }, indent=2))


if __name__ == "__main__":
    main()
