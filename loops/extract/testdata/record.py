#!/usr/bin/env python3
"""Remake the cases and the recordings of extract's eval.

    python3 loops/extract/testdata/record.py [--centurion BIN]

A case's input is what `forma extract-step task` gives for a project of the two
repositories in fixture/, so run this after a change to the facts, to a task or
to the draft's own text. The replies come from the stand-in beside this file,
never from a model: this script gives Centurion no other `claude` or `codex`.
The tests of extract make their projects with what is here.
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
CASES = HERE.parent / "draft/testdata/draft_eval/cases"
sys.path[:0] = [str(ROOT), str(ROOT / "loops/testdata")]

from evals import tools  # noqa: E402
import offline  # noqa: E402

CORRECTION = "Call the till the register: that is what we say."


class Demo:
    """The project "demo" of the two repositories, in folders under tmp, with a
    Forma home of its own. The commits are the same on every machine."""

    def __init__(self, tmp, env=None):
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
        self.repositories = {}
        for name in ("orders", "till"):
            folder = self.tmp / "code" / name
            shutil.copytree(FIXTURE / name, folder)
            self.repositories[name] = folder
            self.git(folder, "init", "-q", "-b", "main")
            self.commit(name, "the fixture")
        self.run("project", "new", "--name", "demo", str(self.repositories["orders"]))
        self.run("project", "add", "demo", str(self.repositories["till"]))
        listed, = json.loads(self.run("project", "list", "--json"))
        self.id, self.folder = listed["id"], Path(listed["folder"])

    def git(self, folder, *args):
        return subprocess.run(["git", "-C", str(folder), "-c", "commit.gpgsign=false", *args], env=self.env, check=True,
                              capture_output=True, text=True).stdout

    def commit(self, name, message):
        self.git(self.repositories[name], "add", "-A")
        self.git(self.repositories[name], "commit", "-q", "-m", message)

    def run(self, *args, stdin=None):
        ran = subprocess.run([self.forma, *args], env=self.env, input=stdin, capture_output=True, text=True, timeout=120)
        if ran.returncode:
            raise RuntimeError("forma %s: %s" % (" ".join(args), ran.stderr))
        return ran.stdout

    def step(self, what, *args, stdin=None):
        """One `forma extract-step`, and its answer."""
        return json.loads(self.run("extract-step", what, self.id, "--home", str(self.home), *args, stdin=stdin))

    def draw(self, what, step, reply, system=None):
        """check or apply a reply as the workflow does."""
        scope = ["--step", step] + (["--system", self.system(system)] if system else [])
        given = self.step("task", *scope)
        sent = json.dumps({"graph": given["graph"], "revisions": given["revisions"], "reply": reply})
        return self.step(what, *scope, stdin=sent)

    def system(self, name):
        return next(i for i, m in tools.manifests(str(self.folder)).items() if m["kind"] == "system" and m["name"] == name)


def saved(step, system="", moment="first"):
    return json.loads((HERE / "replies.json").read_text(encoding="utf-8"))[step][system][moment]


def eval_cases():
    """The eval cases as Centurion reads them, by name."""
    with tempfile.TemporaryDirectory(prefix="forma-record-") as tmp:
        demo = Demo(tmp)

        def case(name, step, expect, system=None, corrections=(), refused="", earlier=""):
            scope = ["--step", step] + (["--system", demo.system(system)] if system else [])
            return {"name": name, "expect": expect, "input": {
                "task": demo.step("task", *scope)["task"], "corrections": list(corrections), "refused": refused,
                "earlier": earlier, "budget_usd": 1}}

        wrong = saved("atlas")
        wrong["nodes"][0]["code"][0]["path"] = "api"
        why = demo.draw("check", "atlas", wrong)["why"]
        out = [
            case("atlas", "atlas", {"nodes": ["orders", "till"], "questions": 1}),
            case("atlas-corrected", "atlas", {"nodes": ["orders", "register"], "absent": ["till"]},
                 corrections=[CORRECTION], earlier=json.dumps(saved("atlas"), sort_keys=True)),
            case("atlas-repair", "atlas", {"nodes": ["orders", "till"]}, refused=why,
                 earlier=json.dumps(wrong, sort_keys=True)),
        ]
        demo.draw("apply", "atlas", saved("atlas"))
        out.append(case("parts", "parts", {"nodes": ["store", "ordersd"]}, system="orders"))
        demo.draw("apply", "parts", saved("parts", "orders"), system="orders")
        out.append(case("features", "features", {"nodes": ["take-an-order"], "questions": 1}, system="orders"))
        return {c["name"]: c for c in out}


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
        ran = offline.evaluate(args.centurion, tmp, FAKE, "extract", "--live", "--update", "--max-usd", "6")
        sys.stdout.write(ran.stdout)
        sys.stderr.write(ran.stderr)
        return ran.returncode


if __name__ == "__main__":
    sys.exit(main())
