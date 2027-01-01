"""Compare two local Rebrew --all-targets --json reports without exporting bindings."""

import argparse
from collections import Counter
import json
from pathlib import Path
import tomllib

VERDICT_FIELDS = (
    "status", "passed", "size", "match_percent", "delta", "effective_match",
)
BINDING_FIELDS = ("module", "va", "symbol", "filepath")


def read_report(path: Path, expected: set[str]) -> dict[str, dict]:
    payload = json.loads(path.read_bytes())
    reports = payload.get("targets", {payload.get("target"): payload})
    if reports.keys() != expected:
        raise SystemExit("verify report scope differs from the configured targets")
    for target, report in reports.items():
        if (
            not isinstance(report, dict)
            or "error" in report
            or report.get("target") != target
            or report.get("dry_run") is not True
            or not report.get("results")
        ):
            raise SystemExit(f"{target}: missing completed dry-run verification results")
    return reports


def binding_verdicts(rows: list[dict]) -> Counter:
    # Count duplicates as distinct results while ignoring report order and timestamps.
    return Counter(
        tuple(row.get(field) for field in (*BINDING_FIELDS, *VERDICT_FIELDS))
        for row in rows
    )


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--config", required=True, type=Path)
    parser.add_argument("--target", help="expect one configured target instead of every target")
    parser.add_argument("--plain-exit", required=True, type=int)
    parser.add_argument("--gust-exit", required=True, type=int)
    parser.add_argument("plain", type=Path)
    parser.add_argument("gust", type=Path)
    args = parser.parse_args()
    if args.plain_exit != args.gust_exit or args.plain_exit not in (0, 1):
        raise SystemExit("expected equal completed verify exit statuses (0 or 1)")
    expected = set(tomllib.loads(args.config.read_text())["targets"])
    if args.target is not None:
        if args.target not in expected:
            raise SystemExit("verify target is missing from the project configuration")
        expected = {args.target}
    plain = read_report(args.plain, expected)
    gust = read_report(args.gust, expected)
    totals = {}
    for target in sorted(expected):
        left, right = plain[target], gust[target]
        if left["summary"] != right["summary"] or binding_verdicts(left["results"]) != binding_verdicts(right["results"]):
            raise SystemExit(f"{target}: binding verdicts or summary differ")
        verdicts = Counter(row["status"] for row in left["results"])
        if not verdicts.keys() - {
            "NOT_RUN", "COMPILE_ERROR", "EXTRACT_ERROR", "INTERNAL_ERROR",
            "MISSING_FILE", "MISSING_SIZE", "INVALID_VA",
        }:
            raise SystemExit(f"{target}: no comparisons completed")
        totals[target] = {"rows": len(left["results"]), "verdicts": dict(sorted(verdicts.items()))}
    print(json.dumps({"exit": args.plain_exit, "targets": totals}, indent=2))


if __name__ == "__main__":
    main()
