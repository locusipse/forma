#!/usr/bin/env python3
"""Remake the cases and the recordings of the intake loop's eval.

    python3 loops/intake/testdata/record.py [--centurion BIN]

A case's input is what `forma intake` gives for a graph in evals/cases/intake/,
and the plugin's files as the workflow gives them, and the recordings hold the text of the steer and author skills and of the
graph format, so run this after a change to any of them. The replies come from
the stand-in beside this file, never from a model: this script gives Centurion
no other `claude` or `codex`.
"""
import argparse
import importlib.machinery
import importlib.util
import json
import os
from pathlib import Path
import shutil
import sys
import tempfile

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
FAKE = HERE / "claude"
CASES = HERE.parent / "draft/testdata/draft_eval/cases"
sys.path[:0] = [str(ROOT), str(ROOT / "loops/testdata")]

from evals import cases, intake, tools  # noqa: E402
import offline  # noqa: E402

# Each eval case: its name, the case in evals/cases/intake/ whose drop it is, and the moment it is drafted at. At
# `answered` the author said what holds, and at `refused` the program could not use the saved first reply.
EVAL_CASES = (
    ("two-systems", "two-systems", "first"),
    ("new-system", "new-system", "first"),
    ("open-choice", "open-choice", "first"),
    ("contradiction", "contradiction", "first"),
    ("contradiction-answered", "contradiction", "answered"),
    ("no-place", "no-place", "refused"),
)


def stand_in():
    loader = importlib.machinery.SourceFileLoader("intake_stand_in", str(FAKE))
    module = importlib.util.module_from_spec(importlib.util.spec_from_loader(loader.name, loader))
    dont_write, sys.dont_write_bytecode = sys.dont_write_bytecode, True
    try:
        loader.exec_module(module)
    finally:
        sys.dont_write_bytecode = dont_write
    return module


def plugin_input():
    """What the intake workflow gives a draft's run beside the drop: the money for its turns and the plugin's files."""
    return {"budget_usd": 4, "skill": tools.skill_file("steer"),
            "references": [tools.skill_file("author"), tools.skill_file("steer", "references/graph-format.md")],
            "questions": tools.skill_file("steer", "questions.json")["content"]}


def eval_case(name, source, moment):
    """An eval case as Centurion reads it."""
    case = cases.load("intake", source)
    saved = json.loads((HERE / "replies.json").read_text(encoding="utf-8"))["drops"][case.data["drop"]]
    with intake.Copy(case) as project:
        given = intake.read(project, case.data["drop"])
        fake = stand_in()
        first = fake.reply(saved["first"], given["nodes"])
        answers, refused, earlier = [], "", ""
        if moment == "answered":
            answers = [{"question": a["question"], "answer": case.expect["answer"]} for a in first["asks"]]
        elif moment == "refused":
            took, answer = intake.propose(project, given, first)
            if took:
                raise RuntimeError("forma took the first reply of " + name)
            refused, earlier = answer["why"], json.dumps(intake.change_of(first))
    ids = {n["name"]: n["id"] for n in given["nodes"]}
    expect = {k: v for k, v in case.expect.items() if k not in ("asks", "answer")}
    expect.update({k: [ids[n] for n in expect.get(k, [])] for k in ("systems", "removes", "answers", "replaces")})
    if moment == "first" and "asks" in case.expect:
        expect = {"asks": case.expect["asks"]}
    return {"name": name, "expect": expect, "input": {
        "drop": given["drop"], "nodes": given["nodes"], "sent_back": given["sent_back"],
        "answers": answers, "refused": refused, "earlier": earlier, **plugin_input()}}


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--centurion", default=os.environ.get("CENTURION") or shutil.which("centurion"))
    args = parser.parse_args()
    if not args.centurion:
        sys.exit("record: no centurion program: give its path with --centurion")
    tools.forma_path()
    CASES.mkdir(parents=True, exist_ok=True)
    for each in EVAL_CASES:
        (CASES / (each[0] + ".json")).write_text(json.dumps(eval_case(*each), indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    with tempfile.TemporaryDirectory(prefix="forma-record-") as tmp:
        ran = offline.evaluate(args.centurion, tmp, FAKE, "intake", "--live", "--update", "--max-usd", "1")
        sys.stdout.write(ran.stdout)
        sys.stderr.write(ran.stderr)
        return ran.returncode


if __name__ == "__main__":
    sys.exit(main())
