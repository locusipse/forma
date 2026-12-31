"""forma project onboard, forma repair and forma catch-up: what each starts,
against a stand-in Centurion, and then that run with the input the command gave,
in a built Centurion whose model turns a stand-in `claude` answers. No model is
called. The tests that need Centurion are skipped without it.
"""
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

from loop_runs import LOOPS, PERSON, as_a_person, broken_host, centurion, granted  # noqa: E402
from evals import tools  # noqa: E402
import offline  # noqa: E402
import test_loop_commands as commands  # noqa: E402

FAKE = Path(__file__).resolve().parent / "standin_design_claude.py"
LOOPED = ("repair", "catch-up", "onboard")


class Designs(commands.Project):
    """The demo of the loop commands, with two more projects, of which `site` uses what `shop` exposes."""

    def setUp(self):
        super().setUp()
        self.program_of_centurion, missing = centurion()
        self.serve()

    def made(self, name):
        repository = self.tmp / "code" / name
        repository.mkdir(parents=True)
        (repository / "README.md").write_text(name + "\n", encoding="utf-8")
        self.demo.git(repository, "init", "-q", "-b", "main")
        self.demo.git(repository, "add", "-A")
        self.demo.git(repository, "commit", "-q", "-m", "start")
        self.demo.run("project", "new", str(repository))
        return repository

    def project(self, name):
        each, = [p for p in json.loads(self.demo.run("project", "list", "--json")) if p["name"] == name]
        return each

    def change(self, name, edits):
        read = json.loads(self.demo.run("change", "read", "--project", name))
        request = self.tmp / "change.json"
        request.write_text(json.dumps({"graph": read["graph"], "text": "It is so.", "undo": "cheap",
                                       "edits": edits, "message": "change the design"}), encoding="utf-8")
        self.demo.run("change", "apply", "--project", name, str(request))
        return json.loads(self.demo.run("change", "read", "--project", name))["nodes"]

    def exposes(self, name, promise, ident=None):
        item = {"names": [name], "promise": promise}
        if ident:
            item["id"] = ident
        return {"exposes": [item]}

    def item(self):
        """The ID of what `shop` exposes."""
        part, = [n for n in json.loads(self.demo.run("change", "read", "--project", "shop"))["nodes"] if n["name"] == "part"]
        return part["manifest"]["exposes"][0]["id"]

    def renamed(self):
        """`run` goes and `execute` comes in its place, which is another item."""
        self.change("shop", [{"op": "change", "node": self.provider["id"], "manifest": self.exposes("execute", "Runs it.")}])
        self.identified("execute")

    def promised(self):
        self.change("shop", [{"op": "change", "node": self.provider["id"],
                              "manifest": self.exposes("run", "Runs it twice.", self.item())}])

    def identified(self, name):
        """Give the item of `shop` with this name its ID, and commit it."""
        folder = Path(self.project("shop")["folder"])
        self.demo.run("id", "--expose", name, str(folder / "graph"), self.provider["id"])
        self.demo.git(folder, "add", "-A")
        self.demo.git(folder, "commit", "-q", "-m", "name an item")

    def linked(self, pin=False):
        self.made("shop")
        self.made("site")
        for name, extra in (("shop", self.exposes("run", "Runs it.")), ("site", {})):
            nodes = json.loads(self.demo.run("change", "read", "--project", name))["nodes"]
            root, = [n for n in nodes if n["kind"] == "product"]
            self.change(name, [{"op": "add", "node": "@part", "text": "A part.\n", "manifest": {
                "kind": "system", "name": "part", "parent": root["id"], **extra}}])
        self.provider, = [n for n in json.loads(self.demo.run("change", "read", "--project", "shop"))["nodes"]
                          if n["name"] == "part"]
        self.identified("run")
        self.demo.run("link", "add", "--project", "site", *(["--pin"] if pin else []), "part", "shop", "run")

    def folder_of(self, *names):
        """A folder of new repositories."""
        folder = self.tmp / "folder"
        for name in names:
            repository = folder / name
            repository.mkdir(parents=True)
            (repository / "README.md").write_text(name + "\n", encoding="utf-8")
            self.demo.git(repository, "init", "-q", "-b", "main")
            self.demo.git(repository, "add", "-A")
            self.demo.git(repository, "commit", "-q", "-m", "start")
        return folder

    def links(self):
        return json.loads(self.demo.run("link", "list", "--project", "site", "--json"))["links"]


class Commands(Designs):
    def test_repair_starts_a_run_of_the_projects_it_looks_at(self):
        self.linked()
        self.renamed()
        _, given, _ = self.start("repair", "--project", "site", cwd=self.tmp)
        self.check_input(given, {"projects": [self.project("site")["id"]], "max_cost_usd": 3.0,
                                 "project": "repair:" + self.project("site")["id"]})
        self.assertEqual("forma/repair", self.daemon.asked("run.start_bundle")[0]["bundle"])

    def test_catch_up_starts_a_run_of_the_project(self):
        self.linked(pin=True)
        self.promised()
        _, given, _ = self.start("catch-up", "--project", "site", "--max-cost", "2", cwd=self.tmp)
        self.check_input(given, {"project": self.project("site")["id"], "max_cost_usd": 2.0})

    def second_consumer(self):
        """A project `depot` that uses what `shop` exposes, as `site` does."""
        self.made("depot")
        root, = [n for n in json.loads(self.demo.run("change", "read", "--project", "depot"))["nodes"] if n["kind"] == "product"]
        self.change("depot", [{"op": "add", "node": "@part", "text": "A part.\n",
                               "manifest": {"kind": "system", "name": "part", "parent": root["id"]}}])
        self.demo.run("link", "add", "--project", "depot", "part", "shop", "run")

    def test_a_project_that_cannot_be_recovered_is_left_out_of_all(self):
        self.linked()
        self.renamed()
        mark = Path(self.project("shop")["folder"]) / ".forma"
        mark.mkdir(exist_ok=True)
        (mark / "change.json").write_text("not a change\n", encoding="utf-8")
        _, given, _ = self.start("repair", "--all", cwd=self.tmp)
        self.assertEqual([self.project("site")["id"]], given["projects"])

    def test_a_repair_of_the_same_links_is_joined_and_stopped(self):
        self.linked()
        self.renamed()
        self.start("repair", "--project", "site", cwd=self.tmp)
        # --all has more projects, and only those of the run have a broken link.
        ran = self.forma("repair", "--all", "--max-cost", "1", cwd=self.tmp)
        self.assertEqual(4, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("joining it", ran.stdout)
        self.assertIn("It keeps the options it was started with", ran.stdout)
        self.assertEqual(1, len(self.daemon.asked("run.start_bundle")))
        ran = self.forma("repair", "--all", "--stop", cwd=self.tmp)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.assertEqual(1, len(self.daemon.asked("run.cancel")))

    def test_a_repair_of_part_of_these_links_is_not_started_beside(self):
        self.linked()
        self.second_consumer()
        self.renamed()
        self.start("repair", "--project", "site", cwd=self.tmp)
        ran = self.forma("repair", "--all", cwd=self.tmp)
        self.assertEqual(1, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("is already active, and nothing was started", ran.stderr)
        self.assertEqual(1, len(self.daemon.asked("run.start_bundle")))

    def test_a_stop_names_every_project_of_the_run_it_stops(self):
        self.linked()
        self.second_consumer()
        self.renamed()
        self.start("repair", "--all", cwd=self.tmp)
        ran = self.forma("repair", "--project", "site", "--stop", cwd=self.tmp)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        said = ran.stdout.split(" (run ")[0]
        self.assertTrue(said.startswith("Stopped the repair of "), ran.stdout)
        self.assertEqual({"site", "depot"}, set(said.removeprefix("Stopped the repair of ").split(", ")))

    def test_a_run_that_ends_before_it_is_joined_does_not_have_the_extractions_told_twice(self):
        folder = self.folder_of("api", "web")
        self.start("project", "onboard", str(folder), cwd=self.tmp)
        for name in ("api", "web"):
            self.demo.run("project", "new", str(folder / name))
        api = self.project("api")["id"]
        kept = self.demo.home / "onboard"
        kept.mkdir(mode=0o700, exist_ok=True)
        (kept / (hashlib.sha256(json.dumps(str(folder)).encode()).hexdigest() + ".json")).write_text(json.dumps({
            "folder": str(folder), "asked": "a plan", "done": False,
            "choice": {"extract": ["api"], "shares": {"api": 1}, "max_cost_usd": 20},
            "extract": [{"name": "api", "id": api, "max_cost_usd": 1, "state": "pending"}]}), encoding="utf-8")
        handle = self.daemon.handle

        def ends_after_the_first_list(op, args):
            answer = handle(op, args)
            if op == "run.list":
                for run in answer["runs"]:
                    self.daemon.end(run["id"], "completed")
            return answer

        self.daemon.handle = ends_after_the_first_list
        ran = self.forma("project", "onboard", str(folder), cwd=self.tmp)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.assertEqual(1, ran.stdout.count("forma extract --max-cost"), ran.stdout + ran.stderr)

    def test_a_run_that_still_carries_a_plan_out_is_joined(self):
        folder = self.folder_of("api", "web")
        self.start("project", "onboard", str(folder), cwd=self.tmp)
        # As while its step keeps notes: all is in projects and the plan is not done.
        for name in ("api", "web"):
            self.demo.run("project", "new", str(folder / name))
        kept = self.demo.home / "onboard"
        kept.mkdir(mode=0o700, exist_ok=True)
        (kept / (hashlib.sha256(json.dumps(str(folder)).encode()).hexdigest() + ".json")).write_text(
            json.dumps({"folder": str(folder), "asked": "a plan", "done": False}), encoding="utf-8")
        ran = self.forma("project", "onboard", str(folder), cwd=self.tmp)
        self.assertEqual(4, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("joining it", ran.stdout)

    def test_a_branch_name_git_cannot_start_with_is_refused_before_a_run(self):
        folder = self.folder_of("api", "web")
        config = self.tmp / "gitconfig"
        config.write_text('[init]\ndefaultBranch = "bad name"\n')
        self.env["GIT_CONFIG_GLOBAL"] = str(config)
        ran = self.forma("project", "onboard", str(folder), cwd=self.tmp)
        self.assertEqual(2, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("init.defaultBranch", ran.stderr)
        self.assertEqual({}, self.daemon.runs)

    def test_a_folder_spelled_another_way_has_no_second_run(self):
        folder = self.folder_of("api", "web")
        other = folder.with_name(folder.name.upper())
        self.assertNotEqual(folder, other)
        if not other.exists():
            self.skipTest("this disk tells letter case apart")
        self.start("project", "onboard", str(folder), cwd=self.tmp)
        ran = self.forma("project", "onboard", str(other), cwd=self.tmp)
        self.assertEqual(4, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("joining it", ran.stdout)
        self.assertEqual(1, len(self.daemon.runs))

    def onboard(self, folder, *more):
        return self.forma("project", "onboard", *more, str(folder), cwd=self.tmp)

    def record(self, folder, **kept):
        """Write what was done for a folder, as an onboarding keeps it."""
        directory = self.demo.home / "onboard"
        directory.mkdir(mode=0o700, exist_ok=True)
        name = hashlib.sha256(json.dumps(str(folder)).encode()).hexdigest() + ".json"
        (directory / name).write_text(json.dumps({"folder": str(folder), **kept}), encoding="utf-8")

    def test_a_folder_renamed_while_its_run_is_open_has_no_second_run(self):
        folder = self.folder_of("api", "web")
        self.start("project", "onboard", str(folder), cwd=self.tmp)
        moved = folder.rename(self.tmp / "moved")
        ran = self.onboard(moved)
        self.assertEqual(1, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("was started when this folder was at %s" % folder, ran.stderr)
        self.assertIn("forma project onboard --stop %s" % moved, ran.stderr)
        self.assertEqual(1, len(self.daemon.runs))
        ran = self.onboard(moved, "--stop")
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.start("project", "onboard", str(moved), cwd=self.tmp)

    def test_the_run_of_a_folder_is_not_taken_up_by_another_at_its_path(self):
        folder = self.folder_of("api", "web")
        self.start("project", "onboard", str(folder), cwd=self.tmp)
        folder.rename(self.tmp / "first")
        self.folder_of("api", "web")
        ran = self.onboard(folder)
        self.assertEqual(1, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("another folder is at %s now" % folder, ran.stderr)
        self.assertIn("forma project onboard --stop %s" % folder, ran.stderr)
        self.assertEqual(1, len(self.daemon.runs))
        ran = self.onboard(folder, "--stop")
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)

    def test_a_stop_on_one_of_two_folders_that_swapped_names_stops_one_run(self):
        first = self.folder_of("api", "web")
        second = shutil.copytree(first, self.tmp / "second")
        for folder in (first, second):
            self.start("project", "onboard", str(folder), cwd=self.tmp)
        _, two = self.daemon.runs
        first.rename(self.tmp / "aside")
        second.rename(first)
        (self.tmp / "aside").rename(second)
        ran = self.onboard(first, "--stop")
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        # The run of the folder that has this name now, and no other.
        self.assertEqual(1, ran.stdout.count("Stopped the project onboard"), ran.stdout)
        self.assertIn("(run %s)" % two, ran.stdout)

    def test_a_run_from_before_is_joined_by_its_path_as_it_was(self):
        folder = self.folder_of("api", "web")
        self.start("project", "onboard", str(folder), cwd=self.tmp)
        run, = self.daemon.runs.values()
        del run["input"]["folder_id"]
        folder.rename(self.tmp / "first")
        self.folder_of("api", "web")
        ran = self.onboard(folder)
        self.assertEqual(4, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("joining it", ran.stdout)

    def test_what_was_approved_for_another_folder_at_this_path_is_not_taken_up(self):
        folder = self.folder_of("api", "web")
        for name in ("api", "web"):
            self.demo.run("project", "new", str(folder / name))
        api = self.project("api")["id"]
        self.record(folder, asked="a plan", done=False, folder_id="1:1",
                    choice={"extract": ["api"], "shares": {"api": 1}, "max_cost_usd": 20},
                    extract=[{"name": "api", "id": api, "max_cost_usd": 1, "state": "pending"}])
        ran = self.onboard(folder)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("is not taken up: this is another folder", ran.stderr)
        # The limit that was approved, not the default.
        self.assertIn("forma extract --max-cost 1.00 %s" % api, ran.stderr)
        self.assertNotIn("forma extract --max-cost", ran.stdout)
        self.assertNotIn("rest of the approved plan", ran.stderr)

    def check_input(self, given, expected):
        given = dict(given)
        self.assertEqual(self.program, given.pop("forma"))
        self.assertEqual(str(self.demo.home.resolve() / "work"), given.pop("work"))
        env = given.pop("env")
        self.assertLessEqual(set(env), {"PATH", "TMPDIR", "PLANAR_HOME", "FORMA_PLANAR"})
        self.assertTrue(env["PLANAR_HOME"])
        for user in json.loads(given.pop("git")).values():
            self.assertEqual({"Demo", "demo@example.test"}, {v for v in user.values() if v})
        self.assertEqual(expected, given)

    def test_without_centurion_nothing_is_started_and_a_folder_in_projects_is_still_told(self):
        self.linked(pin=True)
        self.env["CENTURION"] = str(self.tmp / "no-centurion")
        for args in (("repair", "--all"), ("catch-up", "--project", "site")):
            ran = self.forma(*args, cwd=self.tmp)
            self.assertEqual(3, ran.returncode, ran.stdout + ran.stderr)
            self.assertIn("Centurion", ran.stderr)
        ran = self.forma("project", "onboard", str(self.tmp / "code"), cwd=self.tmp)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("no model is called", ran.stdout)


class Runs(Designs):
    """The run a command starts, in a real Centurion."""

    def setUp(self):
        super().setUp()
        if not self.program_of_centurion:
            self.skipTest("no Centurion")
        self.database_of_run = self.tmp / "run.db"

    host = FAKE

    def real(self, *args):
        env = dict(self.demo.env, CENTURION_CLAUDE=str(self.host), CENTURION_CODEX=str(self.host))
        return subprocess.run([self.program_of_centurion, "--database", str(self.database_of_run), "--daemon", "never",
                               "--json", *args], env=env, cwd=self.tmp, capture_output=True, text=True, timeout=180)

    def install(self, loop):
        written = json.loads(self.demo.run("workflows", "--json"))
        config = Path(self.demo.env["CENTURION_HOME"]) / "config.toml"
        config.parent.mkdir(parents=True, exist_ok=True)
        config.write_text('[workflow_folder."forma"]\npath = %s\n' % json.dumps(written["path"]) + granted(
            self.program_of_centurion, self.demo.env, written["path"], self.tmp, self.program), encoding="utf-8")
        versions = {w["name"]: "%s@%d" % (w["name"], w["version"]) for w in written["workflows"]}
        name = "forma/" + loop
        ran = self.real("workflow", "install", *[n for n in versions if n == name or n.startswith(name + "-")])
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.bundle = versions[name]

    def go_on(self, given):
        ran = self.real("delivery", "start", self.bundle, "--input", json.dumps(given), "--key", "run", "--wait",
                        "--local", "--timeout", "120")
        self.assertTrue(ran.stdout, ran.stderr)
        return json.loads(ran.stdout)

    def finish(self, given, answers={}):
        """Approve every gate, answering the named questions, until the run ends."""
        shown = []
        for _ in range(12):
            run = self.go_on(given)
            if run["status"] != "waiting_user":
                self.assertEqual("completed", run["status"], run)
                return run["result"]["result"], shown
            gate, = [g for g in json.loads(self.real("gate", "list", run["id"]).stdout)["gates"] if g["status"] == "pending"]
            shown.append((gate["name"], gate["summary"]))
            verb = ["answer", run["id"], answers[gate["name"]]] if gate["name"] in answers else ["approve", run["id"]]
            ran = self.real("gate", *verb, "--gate", gate["name"], "--local")
            self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.fail("the run did not end: %s" % shown)

    def test_a_broken_link_is_repaired_after_its_approval(self):
        self.linked()
        self.renamed()
        _, given, _ = self.start("repair", "--project", "site", cwd=self.tmp)
        self.install("repair")
        result, shown = self.finish(given)
        self.assertEqual(["link-1-1"], [name for name, _ in shown])
        self.assertIn("execute", shown[0][1])
        self.assertEqual(1, len(result["repaired"]), result)
        self.assertEqual([self.item()], [link["item"] for link in self.links()])

    def test_a_repair_says_what_each_link_was_and_is_and_counts_the_removed(self):
        self.linked()
        both = self.exposes("run", "Runs it.", self.item())
        both["exposes"].append({"names": ["gone"], "promise": "Goes."})
        self.change("shop", [{"op": "change", "node": self.provider["id"], "manifest": both}])
        self.demo.run("id", "--expose", "gone", str(Path(self.project("shop")["folder"]) / "graph"), self.provider["id"])
        self.demo.git(Path(self.project("shop")["folder"]), "commit", "-q", "-a", "-m", "name another")
        self.demo.run("link", "add", "--project", "site", "part", "shop", "gone")
        self.renamed()
        _, given, _ = self.start("repair", "--project", "site", cwd=self.tmp)
        self.install("repair")
        result, shown = self.finish(given)
        self.assertEqual(2, len(shown))
        self.assertEqual((1, 1), (len(result["repaired"]), len(result["removed"])), result)
        for said in ("1 link repaired, 1 removed.",
                     ' Repaired "part" to "run" in "site": it now requires "execute".',
                     ' Removed the link "part" to "gone" in "site": nothing replaces it.'):
            self.assertIn(said, result["summary"])
        self.assertNotIn('Repaired "part" to "gone"', result["summary"])

    def test_a_pinned_link_is_brought_forward_with_the_fix(self):
        self.linked(pin=True)
        self.promised()
        _, given, _ = self.start("catch-up", "--project", "site", cwd=self.tmp)
        self.install("catch-up")
        result, shown = self.finish(given)
        self.assertIn("Uses what is promised now.", shown[0][1])
        self.assertIn("was brought forward: 1 link moved, with the fixes", result["summary"])
        part, = [n for n in json.loads(self.demo.run("change", "read", "--project", "site"))["nodes"] if n["name"] == "part"]
        self.assertIn("Uses what is promised now.", part["text"])

    def failed(self, loop, given):
        """Run it with a host that fails, and give its result."""
        self.host = broken_host(self.tmp)
        self.install(loop)
        result, shown = self.finish(given)
        self.assertEqual([], shown)
        self.assertEqual({"outcome": "invalid_output", "reason": "invalid_stdout"}, result["model_failed"])
        self.assertEqual(result["cost_usd"], result["unknown_usd"])
        self.assertGreater(result["unknown_usd"], 0)
        return result

    def test_a_repair_whose_host_fails_says_so(self):
        self.linked()
        self.renamed()
        _, given, _ = self.start("repair", "--project", "site", cwd=self.tmp)
        self.assertEqual(0, len(self.failed("repair", given)["repaired"]))

    def test_a_catch_up_whose_host_fails_says_so(self):
        self.linked(pin=True)
        self.promised()
        _, given, _ = self.start("catch-up", "--project", "site", cwd=self.tmp)
        self.assertIn("Nothing was changed", self.failed("catch-up", given)["summary"])

    def test_an_onboarding_whose_host_fails_says_so(self):
        _, given, _ = self.start("project", "onboard", str(self.folder_of("api", "web")), cwd=self.tmp)
        self.assertIn("Nothing was changed", self.failed("onboard", given)["summary"])

    def test_a_folder_is_onboarded(self):
        folder = self.folder_of("api", "web")
        _, given, _ = self.start("project", "onboard", str(folder), cwd=self.tmp)
        self.install("onboard")
        result, shown = self.finish(given, {"which-1-1": "stock"})
        self.assertEqual(["plan-1-1", "which-1-1"], [name for name, _ in shown])
        self.assertIn("1 projects made.", result["summary"])
        self.assertEqual({"api", "web"}, {r["name"] for r in self.project("stock")["repositories"]})
        ran = self.forma("project", "onboard", str(folder), cwd=self.tmp)
        self.assertIn("forma extract --max-cost", ran.stdout, ran.stderr)

    def test_a_run_writes_nothing_in_another_folder_at_its_path(self):
        folder = self.folder_of("api", "web")
        _, given, _ = self.start("project", "onboard", str(folder), cwd=self.tmp)
        self.install("onboard")
        run = self.go_on(given)
        self.assertEqual("waiting_user", run["status"], run)
        # A copy: all that is read of it is the same.
        folder.rename(self.tmp / "first")
        shutil.copytree(self.tmp / "first", folder)
        ran = self.real("gate", "approve", run["id"], "--gate", "plan-1-1", "--local")
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        run = self.go_on(given)
        if run["status"] == "waiting_user":
            self.assertEqual(0, self.real("gate", "answer", run["id"], "stock", "--gate", "which-1-1", "--local").returncode)
            run = self.go_on(given)
        self.assertIn("is not the one this run was started for", json.dumps(run))
        # The run has ended with this: there is nothing to stop.
        self.assertNotIn("--stop", json.dumps(run))
        self.assertEqual([], [p for p in json.loads(self.demo.run("project", "list", "--json")) if p["name"] == "stock"])

    def test_a_project_that_gains_a_repository_is_committed_as_its_folder_says(self):
        for env in (self.env, self.demo.env):
            as_a_person(env)
        folder = self.folder_of("api", "web")
        self.demo.run("project", "new", "--name", "stock", str(folder / "api"))
        kept = Path(self.project("stock")["folder"])
        self.demo.git(kept, "config", "user.email", "me@work.test")
        self.made("other")  # one that commits as the home does: it is not passed on by itself
        _, given, _ = self.start("project", "onboard", str(folder), cwd=self.tmp)
        self.assertEqual({str(self.demo.home.resolve()), str(kept)}, set(json.loads(given["git"])))
        self.install("onboard")
        self.finish(given, {"which-1-1": "none"})
        self.assertEqual({"api", "web"}, {r["name"] for r in self.project("stock")["repositories"]})
        self.assertEqual("me@work.test", self.demo.git(kept, "log", "-1", "--format=%ae").strip())
        self.assertIn("web", self.demo.git(kept, "log", "-1", "--format=%s"))


class Workflows(unittest.TestCase):
    """What Centurion says of the written workflows and of their evals."""

    def setUp(self):
        self.program, missing = centurion()
        if missing:
            self.skipTest(missing)
        self.tmp = Path(tempfile.mkdtemp(prefix="forma-design-")).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)

    def test_each_rehearses_as_it_is_written(self):
        env = dict(offline.offline_env(self.tmp, FAKE), FORMA_HOME=str(self.tmp / "forma-home"))
        ran = subprocess.run([tools.forma_path(), "workflows", "--json"], env=env, capture_output=True, text=True, timeout=60)
        self.assertEqual(0, ran.returncode, ran.stderr)
        written = Path(json.loads(ran.stdout)["path"])
        for loop in LOOPED:
            for source in sorted((LOOPS / loop).iterdir()):
                folder = written / (loop if source.name == loop else loop + "-" + source.name)
                shutil.copy(source / "rehearsal.json", folder)
                with self.subTest(folder.name):
                    ran = subprocess.run([self.program, "workflow", "rehearse", str(folder)], env=env, cwd=self.tmp,
                                         capture_output=True, text=True, timeout=120)
                    self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)

    def test_the_evals_pass_replayed(self):
        for loop in LOOPED:
            with self.subTest(loop):
                (self.tmp / loop).mkdir()
                ran = offline.evaluate(self.program, self.tmp / loop,
                                       FAKE, loop)
                self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
                self.assertIn(" passed, 0 failed", ran.stdout)


if __name__ == "__main__":
    unittest.main()
