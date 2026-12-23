#!/usr/bin/env python3
"""Remake the cases and the recordings of the queue loop's evals.

    python3 loops/queue/testdata/record.py [--centurion BIN]

The cases' records are what `forma query record` gives for the graphs they come
from, and the recordings hold the queue skill's text, so run this after a
change to either. The replies come from the stand-in beside this file, never
from a model: this script gives Centurion no other `claude` or `codex`.
"""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
QUEUE = HERE.parent
FAKE = HERE / "claude"
BACKLOG = ROOT / "evals/cases/queue/backlog/project"
PROPOSALS = HERE / "proposals"
DECISIONS = HERE / "decisions"

# Each case: the bundle, the case's name, the project its records come from and which of them, in queue order.
CASES = (
    ("brief", "one-record", BACKLOG, slice(15, 16)),
    ("brief", "first-batch", BACKLOG, slice(0, 8)),
    ("brief", "storage-batch", BACKLOG, slice(35, 43)),
    ("brief", "proposals", PROPOSALS, slice(None)),
    ("brief", "decisions", DECISIONS, slice(None)),
    ("group", "backlog", BACKLOG, slice(None)),
    ("group", "proposals", PROPOSALS, slice(None)),
)


def testdata(bundle):
    return QUEUE / bundle / "testdata" / (bundle + "_eval")


def rows(forma, project):
    """The queue of a project and the decisions it names, read in a copy, since forma keeps its view beside the graph."""
    with tempfile.TemporaryDirectory(prefix="forma-rows-") as tmp:
        shutil.copytree(Path(project) / "graph", Path(tmp) / "graph")
        ran = subprocess.run([forma, "query", ".", "record"], cwd=tmp, capture_output=True, text=True, check=True)
    answer = json.loads(ran.stdout)
    return answer["records"], answer.get("decisions", [])


def case_input(forma, bundle, project, which):
    records, decisions = rows(forma, project)
    records = records[which]
    if bundle == "brief":
        named = {i for record in records for i in record.get("decisions", [])}
        return {"records": records, "decisions": [d for d in decisions if d["id"] in named]}
    if bundle == "group":
        briefs = json.loads((HERE / "replies.json").read_text(encoding="utf-8"))["briefs"]
        records = [{**record, **briefs[record["id"]]} for record in records]
    return {"records": records}


def offline_env(tmp):
    """An environment in which the only `claude` and `codex` are the stand-in, and Centurion's home is under tmp."""
    tmp = Path(tmp)
    tools = tmp / "tools"
    tools.mkdir(exist_ok=True)
    for name, path in (("python3", sys.executable), ("git", shutil.which("git"))):
        if path and not (tools / name).exists():
            (tools / name).symlink_to(path)
    path = os.pathsep.join([str(tools), "/usr/bin", "/bin"])
    for vendor in ("claude", "codex"):
        if shutil.which(vendor, path=path):
            raise RuntimeError(f"a real {vendor} is on the PATH {path}")
    home = tmp / "home"
    home.mkdir(exist_ok=True)
    return {"PATH": path, "HOME": str(home), "TMPDIR": str(tmp), "CENTURION_HOME": str(home / "centurion"),
            "CENTURION_CLAUDE": str(FAKE), "CENTURION_CODEX": str(FAKE)}


def evaluate(centurion, tmp, *options, cwd=ROOT / "loops", claude=FAKE):
    """`centurion eval` of the two evals, away from any daemon and from the user's Centurion."""
    return subprocess.run([centurion, "--daemon", "never", "--database", str(Path(tmp) / "unused.db"), "eval",
                           "--out", str(Path(tmp) / "out"), *options, "./..."],
                          cwd=cwd, env={**offline_env(tmp), "CENTURION_CLAUDE": str(claude)}, capture_output=True, text=True, timeout=300)


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--centurion", default=os.environ.get("CENTURION") or shutil.which("centurion"))
    args = parser.parse_args()
    if not args.centurion:
        sys.exit("record: no centurion program: give its path with --centurion")
    with tempfile.TemporaryDirectory(prefix="forma-record-") as tmp:
        forma = str(Path(tmp) / "forma")
        subprocess.run(["go", "build", "-o", forma, "./cmd/forma"], cwd=ROOT, check=True)
        for bundle, name, project, which in CASES:
            path = testdata(bundle) / "cases" / (name + ".json")
            case = json.loads(path.read_text(encoding="utf-8"))
            case["input"] = case_input(forma, bundle, project, which)
            path.write_text(json.dumps(case, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        ran = evaluate(args.centurion, tmp, "--live", "--update", "--max-usd", "1")
        sys.stdout.write(ran.stdout)
        sys.stderr.write(ran.stderr)
        return ran.returncode


if __name__ == "__main__":
    sys.exit(main())
