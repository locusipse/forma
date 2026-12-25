#!/usr/bin/env python3
"""Remake the cases and the recordings of the eval of a build's turns.

    python3 loops/build/testdata/record.py [--centurion BIN]

A case's input is what `forma build-step look` gives for the project made here,
so run this after a change to what a turn is told or to the turn's own text. The
replies come from the stand-in beside this file, never from a model: this script
gives Centurion no other `claude` or `codex`. The tests of build make their
projects with what is here.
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
FAKE = HERE / "claude"
FIXTURE = HERE / "fixture"
CASES = HERE.parent / "turn/testdata/turn_eval/cases"
sys.path[:0] = [str(ROOT), str(ROOT / "loops/testdata")]

from evals import tools  # noqa: E402
import offline  # noqa: E402

MODEL = "DM-01a27f54-e1bd-77ff-b96b-000000000001"
SEARCH = "LIB-01a27f54-e1bd-7800-a951-000000000002"
BROKEN = "LIB-01a27f54-f150-72c7-b4e4-000000000003"
AFTER = "SVC-01a27f54-f150-72c8-a144-000000000004"


def node(ident, kind, name, **more):
    return dict({"forma": "node", "version": 1, "id": ident, "kind": kind, "name": name, "intent": "It is %s." % name,
                 "files": [], "pattern": {"name": "plain", "version": "1"}}, **more)


def requires(ident, name):
    return [{"node": ident, "uses": [{"name": name}]}]


# model and broken stand alone; search requires model, and after requires broken.
NODES = [
    node(MODEL, "data-model", "model", exposes=[{"names": ["Book"]}], invariants=["`sh check.sh` succeeds"]),
    node(SEARCH, "library", "search", exposes=[{"names": ["find"]}], requires=requires(MODEL, "Book"),
         invariants=["Search never writes."]),
    node(BROKEN, "library", "broken", exposes=[{"names": ["snap"]}], invariants=["`test -f broken.ok` succeeds"]),
    node(AFTER, "service", "after", exposes=[{"names": ["mend"]}], requires=requires(BROKEN, "snap")),
]


class Demo:
    """The project "desk" of one repository, under tmp, with a Forma home of its
    own. The commits are the same on every machine."""

    def __init__(self, tmp, env=None, nodes=NODES):
        self.tmp = Path(tmp).resolve()
        self.forma = tools.forma_path()
        self.home = self.tmp / "forma-home"
        self.env = dict(env or offline.offline_env(self.tmp, FAKE))
        self.env.update({
            "FORMA_HOME": str(self.home), "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_NOSYSTEM": "1",
            "GIT_AUTHOR_NAME": "Demo", "GIT_AUTHOR_EMAIL": "demo@example.test", "GIT_COMMITTER_NAME": "Demo",
            "GIT_COMMITTER_EMAIL": "demo@example.test", "GIT_AUTHOR_DATE": "2026-01-01T00:00:00Z",
            "GIT_COMMITTER_DATE": "2026-01-01T00:00:00Z",
        })
        self.code = self.tmp / "code" / "desk"
        shutil.copytree(FIXTURE / "desk", self.code)
        self.git(self.code, "init", "-q", "-b", "main")
        self.git(self.code, "add", "-A")
        self.git(self.code, "commit", "-q", "-m", "the fixture")
        self.run("project", "new", "--name", "desk", str(self.code))
        listed, = json.loads(self.run("project", "list", "--json"))
        self.id, self.folder = listed["id"], Path(listed["folder"])
        product, = (self.folder / "graph").glob("PROD-*")
        for each in nodes:
            folder = self.folder / "graph" / each["id"]
            folder.mkdir()
            (folder / "node.json").write_text(json.dumps(dict(each, parent=product.name)), encoding="utf-8")
        self.run("lint", str(self.folder))
        self.git(self.folder, "add", "-A")
        self.git(self.folder, "commit", "-q", "-m", "the graph")

    def git(self, folder, *args):
        return subprocess.run(["git", "-C", str(folder), "-c", "commit.gpgsign=false", *args], env=self.env, check=True,
                              capture_output=True, text=True).stdout

    def run(self, *args, stdin=None):
        ran = subprocess.run([self.forma, *args], env=self.env, input=stdin, capture_output=True, text=True, timeout=120)
        if ran.returncode:
            raise RuntimeError("forma %s: %s" % (" ".join(args), ran.stderr))
        return ran.stdout

    def step(self, what, *args, stdin=None):
        """One `forma build-step`, and its answer."""
        return json.loads(self.run("build-step", what, self.id, "--home", str(self.home), *args, stdin=stdin))


def saved(unit, moment="first"):
    return json.loads((HERE / "replies.json").read_text(encoding="utf-8"))[unit][moment]


def eval_cases():
    """The eval cases as Centurion reads them, by name."""
    with tempfile.TemporaryDirectory(prefix="forma-record-") as tmp:
        demo = Demo(tmp)
        plan = demo.step("plan")
        base = plan["repositories"][0]["base"]
        out = {}

        def at(unit):
            return ["--unit", unit, "--graph", plan["graph"], "--branch", plan["branch"]]

        def look(unit, *flags, opened=(), failures=""):
            said = json.dumps({"open": list(opened), "failures": failures})
            return demo.step("look", *at(unit), *flags, stdin=said)["task"]

        def write(unit, reply):
            demo.step("write", *at(unit), stdin=json.dumps(reply))

        def case(name, role, task, **expect):
            out[name] = {"name": name, "expect": expect, "input": {"role": role, "task": task, "budget_usd": 1}}

        demo.step("prepare", *at("model"), "--base", base)
        case("build-reads", "build", look("model"), read=["README.md"])
        case("build-writes", "build", look("model", opened=["README.md"]), write=["model.txt"])
        demo.step("prepare", *at("search"), "--base", base)
        write("search", saved("search"))
        case("build-repairs", "build", look("search", opened=["search.txt"], failures="%s:invariant:1: it writes" % SEARCH),
             write=["search.txt"])
        case("judge-fails", "judge", look("search", "--judge"), status="fail")
        write("search", saved("search", "repair"))
        case("judge-passes", "judge", look("search", "--judge"), status="pass")
        demo.step("clean")
        return out


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--centurion", default=os.environ.get("CENTURION") or shutil.which("centurion"))
    args = parser.parse_args()
    if not args.centurion:
        sys.exit("record: no centurion program: give its path with --centurion")
    CASES.mkdir(parents=True, exist_ok=True)
    for name, case in eval_cases().items():
        (CASES / (name + ".json")).write_text(json.dumps(case, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
    with tempfile.TemporaryDirectory(prefix="forma-record-") as tmp:
        ran = offline.evaluate(args.centurion, tmp, FAKE, "build", "--live", "--update", "--max-usd", "6")
        sys.stdout.write(ran.stdout)
        sys.stderr.write(ran.stderr)
        return ran.returncode


if __name__ == "__main__":
    sys.exit(main())
