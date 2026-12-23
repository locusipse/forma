"""The cases: what each skill is given, and what its grader expects.

A case is a folder evals/cases/<skill>/<name>/ with a case.json:

    skill     author, gap-check, steer, architect, capture, shape-check, one
              of the six shapes, or queue or intake, whose case is for the
              loop of that name
    name      the folder's name
    input     author and the shapes: the file holding the dictated
              description or brief
    project   gap-check, steer: a folder of the case that holds graph/, the
              graph the skill starts from
    project_from
              the same, taken from a folder of the repository (the graph/
              folder only), for a graph that is already an example
    request   steer: the requested change
    inputs    capture: files of the case's inputs/ folder that are put in the
              project's inputs/ folder (a saved run, a file of code)
    revision  capture: the revision the code is at, which the prompt gives
    folder    capture: the folder the prompt names for a pattern folder
    drop      intake: the name of the drop in the graph that is worked
    about     what is planted, in words
    key       queue: the file that holds the answers a run's choices are
              compared with, and either the groups or the decisions they
              follow (see backlog.py)
    answers   interview: the engineer's answers, [{"ask", "answer"}], which
              the live prompt gives the skill in place of the engineer
    expect    what the grader requires (see grade.py, shapes.py, backlog.py
              and intake.py). Intake: `asks` is the question the drop must get
              and `answer` what the author says to it; `systems`, `adds`,
              `removes`, `answers` and `replaces` are what the change is
              about, the last two being the questions it settles and the
              decisions it replaces; `decided`
              and `left_open` are the lines of each choice, [first, last];
              `placed` and `unplaced` are lines with and without a place
"""
import json
import os
import shutil

from . import tools

CASES = os.path.join(os.path.dirname(os.path.abspath(__file__)), "cases")
GRAPH_SKILLS = ("author", "gap-check", "steer", "architect", "capture", "shape-check")
SHAPES = ("baseline", "checks-first", "interview", "lightweight", "regenerative", "spec-kit")
SKILLS = GRAPH_SKILLS + SHAPES
# Run by a loop and not by `evals live`, so they are apart from SKILLS.
LOOP_SKILLS = ("queue", "intake")


class Case:
    def __init__(self, path, data):
        self.path = path
        self.data = data
        self.skill = data["skill"]
        self.name = data["name"]
        self.expect = data.get("expect", {})
        self.answers = data.get("answers", [])
        self.inputs = data.get("inputs", [])
        self.revision = data.get("revision")
        self.folder = data.get("folder")

    def project_dir(self):
        """The folder holding the starting graph, or None for author."""
        if "project" in self.data:
            return os.path.join(self.path, self.data["project"])
        if "project_from" in self.data:
            return os.path.join(tools.ROOT, self.data["project_from"])
        return None

    def task(self):
        """The text the skill is given: the description, brief or request, or
        for gap-check a fixed request."""
        if self.skill == "author" or self.skill in SHAPES:
            with open(os.path.join(self.path, self.data["input"]), encoding="utf-8") as f:
                return f.read().strip()
        if self.skill in ("steer", "capture"):
            return self.data["request"]
        if self.skill == "architect":
            return "Walk this graph with me and raise what is worth stopping for."
        if self.skill == "shape-check":
            return "Check the shape of this graph."
        return "Check this graph for gaps."

    def materialize(self, dest):
        """Put the starting project in dest (graph/ and the case's inputs/;
        empty for author)."""
        os.makedirs(dest, exist_ok=True)
        for name in self.inputs:
            os.makedirs(os.path.join(dest, "inputs"), exist_ok=True)
            shutil.copy(os.path.join(self.path, "inputs", name), os.path.join(dest, "inputs", name))
        src = self.project_dir()
        if src is not None:
            shutil.copytree(os.path.join(src, "graph"), os.path.join(dest, "graph"), dirs_exist_ok=True)


def load(skill, name):
    path = os.path.join(CASES, skill, name)
    with open(os.path.join(path, "case.json"), encoding="utf-8") as f:
        return Case(path, json.load(f))


def all_cases(skill=None):
    out = []
    for s in ([skill] if skill else SKILLS):
        base = os.path.join(CASES, s)
        for name in sorted(os.listdir(base)):
            if os.path.isfile(os.path.join(base, name, "case.json")):
                out.append(load(s, name))
    return out
