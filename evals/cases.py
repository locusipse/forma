"""The cases: what each skill is given, and what its grader expects.

A case is a folder evals/cases/<skill>/<name>/ with a case.json:

    skill     author, gap-check, steer or one of the six shapes
    name      the folder's name
    input     author and the shapes: the file holding the dictated
              description or brief
    project   gap-check, steer: a folder of the case that holds graph/, the
              graph the skill starts from
    project_from
              the same, taken from a folder of the repository (the graph/
              folder only), for a graph that is already an example
    request   steer: the requested change
    about     what is planted, in words
    answers   interview: the engineer's answers, [{"ask", "answer"}], which
              the live prompt gives the skill in place of the engineer
    expect    what the grader requires (see grade.py and shapes.py)
"""
import json
import os
import shutil

from . import tools

CASES = os.path.join(os.path.dirname(os.path.abspath(__file__)), "cases")
GRAPH_SKILLS = ("author", "gap-check", "steer")
SHAPES = ("baseline", "checks-first", "interview", "lightweight", "regenerative", "spec-kit")
SKILLS = GRAPH_SKILLS + SHAPES


class Case:
    def __init__(self, path, data):
        self.path = path
        self.data = data
        self.skill = data["skill"]
        self.name = data["name"]
        self.expect = data.get("expect", {})
        self.answers = data.get("answers", [])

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
        if self.skill == "steer":
            return self.data["request"]
        return "Check this graph for gaps."

    def materialize(self, dest):
        """Put the starting project in dest (graph/ only; empty for author)."""
        os.makedirs(dest, exist_ok=True)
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
