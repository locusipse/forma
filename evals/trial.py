"""The trial folder: what one run of a skill leaves, and what the graders read.

    <trial>/
      trial.json   {"skill", "case", "host", "run"}
      base/        the project as the skill started (graph/ only; empty for author
                   and the shapes)
      after/       the project when the skill stopped (graph/, specs/ and patterns/ only)
      report.md    a graph skill's report, ending in one fenced json block; a
                   shape's closing note, which names the finished folder

The harness makes base/ before the run, from the case, and after/ from the
project once the run ends. The grader trusts base/, never the base folder the
skill says it made.
"""
import json
import os
import re
import shutil

from . import cases

FENCE = re.compile(r"```json[ \t]*\n(.*?)\n```", re.S)


def write(trial, case, host="saved", run=1):
    os.makedirs(trial, exist_ok=True)
    with open(os.path.join(trial, "trial.json"), "w", encoding="utf-8") as f:
        json.dump({"skill": case.skill, "case": case.name, "host": host, "run": run}, f, indent=2)
        f.write("\n")


def read(trial):
    """(case, meta) of a trial folder."""
    with open(os.path.join(trial, "trial.json"), encoding="utf-8") as f:
        meta = json.load(f)
    return cases.load(meta["skill"], meta["case"]), meta


def snapshot(project, dest):
    """Copy a project's graph/, specs/ and patterns/ into dest, leaving dest
    without them when the project has none."""
    shutil.rmtree(dest, ignore_errors=True)
    os.makedirs(dest)
    for name in ("graph", "specs", "patterns"):
        if os.path.isdir(os.path.join(project, name)):
            shutil.copytree(os.path.join(project, name), os.path.join(dest, name))


def report_block(trial):
    """The last fenced json block of report.md as a dict, or (None, why)."""
    path = os.path.join(trial, "report.md")
    if not os.path.isfile(path):
        return None, "no report.md"
    with open(path, encoding="utf-8") as f:
        blocks = FENCE.findall(f.read())
    if not blocks:
        return None, "report.md has no json block"
    try:
        data = json.loads(blocks[-1])
    except ValueError as e:
        return None, "the last json block does not parse: %s" % e
    if not isinstance(data, dict):
        return None, "the last json block is not an object"
    return data, ""
