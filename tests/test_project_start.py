"""forma project start: a project from a prompt. The folder becomes a project,
the prompt a drop in its inbox, and intake starts. Centurion is a stand-in
(standin_centurion.py) and no model is called.
"""
import fcntl
import hashlib
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

from loop_runs import WithCenturion, record_of  # noqa: E402
import offline  # noqa: E402
from terminal import Terminal  # noqa: E402
from test_loop_commands import Project  # noqa: E402
import standin_centurion as standin  # noqa: E402

# git, which signals the program that runs it when its arguments hold STOP_AT,
# before it runs or after, and once.
GIT = r'''#!/usr/bin/env python3
import os, signal, subprocess, sys
at = os.environ.get("STOP_AT", "")
mark = os.environ.get("STOP_MARK", "")
hit = at and at in " ".join(sys.argv[1:]) and not os.path.exists(mark)
if hit:
    open(mark, "w").close()
    os.kill(os.getppid(), getattr(signal, os.environ.get("STOP_SIGNAL", "SIGINT")))
    if os.environ.get("STOP_SIGNAL") == "SIGKILL":
        sys.exit(1)
    import time
    time.sleep(0.3)  # the signal is taken before this step is over
sys.exit(subprocess.run([os.environ["REAL_GIT"], *sys.argv[1:]]).returncode)
'''


intake_record = record_of("intake")

# What the stand-in model drafts from the prompt.
DRAFT = {"first": {
    "name": "a-till", "text": "A till for the shop.", "undo": "cheap",
    "edits": [{"op": "add", "node": "@till", "manifest": {
        "kind": "feature", "name": "till", "parent": "=desk", "audience": "product", "intent": "A shop takes money at a till.",
        "accept": [{"name": "paid", "given": ["a sale"], "when": ["it is paid"], "then": ["it is kept"]}]}}],
    "statements": [{"node": "@till", "part": "node", "first": 1, "last": 1, "words": "a till for the shop"}]}}


class Start(Project):
    def setUp(self):
        super().setUp()
        self.desk = self.tmp / "desk"
        self.desk.mkdir()
        self.serve()

    def start_in(self, *args, folder=None, stdin=None, env=None):
        """forma project start, until it ends by itself."""
        return subprocess.run([self.demo.forma, "project", "start", *args], cwd=folder or self.desk,
                              env=dict(self.env, **(env or {})), input=stdin,
                              stdin=subprocess.DEVNULL if stdin is None else None,
                              capture_output=True, text=True, timeout=60)

    def intake(self, *args, folder=None, stdin=""):
        """forma project start, until intake asks its first question: the run, its input and what was printed."""
        before = set(self.daemon.runs)
        given = self.tmp / "given"
        given.write_bytes(stdin.encode())
        with given.open("rb") as standard:
            running = subprocess.Popen([self.demo.forma, "project", "start", *args], cwd=folder or self.desk, env=self.env,
                                       stdin=standard if stdin else subprocess.DEVNULL,
                                       stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        self.addCleanup(running.kill)
        deadline = time.monotonic() + 30
        while not set(self.daemon.runs) - before:
            if running.poll() is not None or time.monotonic() > deadline:
                running.kill()
                self.fail("nothing was started: %s%s" % running.communicate())
            time.sleep(0.05)
        run, = set(self.daemon.runs) - before
        self.daemon.ask(run, "gate-" + run, "Approve to start.")
        out, errors = running.communicate(timeout=60)
        self.assertEqual(4, running.returncode, out + errors)
        return run, self.daemon.runs[run]["input"], out

    def projects(self):
        return {p["name"]: p for p in json.loads(self.demo.run("project", "list", "--json"))}

    def inbox(self, name):
        return json.loads(self.demo.run("query", str(self.projects()[name]["folder"]), "inbox"))["inbox"]

    def text(self, name, drop):
        return (Path(self.projects()[name]["folder"]) / "graph" / drop / "text.md").read_bytes()

    def git(self, folder, *args):
        return subprocess.run(["git", "-C", str(folder), *args], env=self.env, check=True,
                              capture_output=True, text=True).stdout

    def clean(self, name):
        self.assertEqual("", self.git(self.projects()[name]["folder"], "status", "--porcelain", "--", "graph"))

    def nothing_made(self, ran, says, code=1, folder=None):
        self.assertEqual(code, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn(says, ran.stderr)
        self.assertFalse((Path(folder or self.desk) / ".git").exists())
        self.assertEqual({"demo"}, set(self.projects()))
        self.assertEqual({}, self.daemon.runs)

    def stopping(self, at, how="SIGINT"):
        """The environment in which `how` reaches forma when it runs a git command that holds `at`."""
        wrapped = self.tmp / "wrapped"
        wrapped.mkdir(exist_ok=True)
        (wrapped / "git").write_text(GIT)
        (wrapped / "git").chmod(0o755)
        mark = self.tmp / "stopped"
        mark.unlink(missing_ok=True)
        real = shutil.which("git", path=self.env["PATH"])
        return {"PATH": str(wrapped) + os.pathsep + self.env["PATH"], "REAL_GIT": real,
                "STOP_AT": at, "STOP_SIGNAL": how, "STOP_MARK": str(mark)}


class TestStart(Start):
    def test_a_folder_becomes_a_project_with_the_prompt_and_intake_starts(self):
        run, input, said = self.intake("a", "till", "for a shop", "--max-cost", "3")
        self.assertIn("made an empty Git repository", said)
        self.assertEqual({"demo", "desk"}, set(self.projects()))
        drop, = self.inbox("desk")
        self.assertEqual("prompt", drop["name"])
        self.assertEqual(b"a till for a shop", self.text("desk", drop["id"]))
        self.clean("desk")
        self.assertEqual(self.projects()["desk"]["folder"], input["project"])
        self.assertEqual({"max_cost_usd": 3}, input["options"])
        self.assertEqual("intake", self.daemon.runs[run]["bundle"])

    def test_the_prompt_is_kept_byte_for_byte_from_a_file_and_standard_input(self):
        text = "one\r\ntwo 日本 $(x)\r\n  no last newline"
        file = self.tmp / "p"
        file.write_bytes(text.encode())
        for name, args, stdin in (("a", ["--file", str(file)], None), ("b", [], text), ("c", ["-"], text)):
            folder = self.tmp / name
            folder.mkdir()
            self.intake(*args, folder=folder, stdin=stdin or "")
            drop, = self.inbox(name)
            self.assertEqual(text.encode(), self.text(name, drop["id"]))

    def test_the_repositories_it_makes_start_on_the_persons_branch(self):
        config = self.tmp / "gitconfig"
        config.write_text("[init]\ndefaultBranch = trunk\n")
        self.env["GIT_CONFIG_GLOBAL"] = str(config)
        self.intake("a")
        for folder in (self.desk, self.projects()["desk"]["folder"]):
            self.assertEqual("trunk\n", self.git(folder, "symbolic-ref", "--short", "HEAD"))

    def test_what_is_refused_before_anything_is_made(self):
        home = Path(self.env["HOME"])
        self.nothing_made(self.start_in("-", "a"), "not two", code=2)
        self.nothing_made(self.start_in(), "the prompt is empty")
        self.nothing_made(self.start_in(stdin="x" * 100001), "too long")
        self.nothing_made(self.start_in("a", "--max-cost", "99"), "--max-cost", code=2)
        self.nothing_made(self.start_in("a", "--name", ""), "--name needs a name", code=2)
        self.nothing_made(self.start_in("a", "--name", "-x"), "is no name for a project")
        self.nothing_made(self.start_in("a", "--name", "x" * 101), "is no name for a project")
        self.nothing_made(self.start_in("a", "--name", "DEMO"), "a project named demo exists")
        (self.demo.home / "projects" / "taken").mkdir()
        taken = self.start_in("a", "--name", "taken")
        self.assertIn("exists and is no project", taken.stderr)
        self.assertFalse((self.desk / ".git").exists())
        (self.demo.home / "projects" / "taken").rmdir()
        self.nothing_made(self.start_in("a", folder=home), "your home folder", folder=home)
        self.nothing_made(self.start_in("a", folder=self.tmp), "this folder holds Forma's home", folder=self.tmp)
        inside = self.demo.home / "x"
        inside.mkdir()
        self.nothing_made(self.start_in("a", folder=inside), "inside Forma's home", folder=inside)
        holds = self.tmp / "holds"
        (holds / "build" / "a" / "b").mkdir(parents=True)
        self.git(holds / "build" / "a" / "b", "init", "-q")
        self.nothing_made(self.start_in("a", folder=holds), "holds repositories", folder=holds)
        broken = self.tmp / "broken"
        (broken / "sub").mkdir(parents=True)
        (broken / ".git").mkdir()
        self.nothing_made(self.start_in("a", folder=broken / "sub"), "git cannot read", folder=broken / "sub")
        sub = self.demo.repositories["orders"] / "sub"
        sub.mkdir()
        ran = self.start_in("a", folder=sub)
        self.assertEqual(1, ran.returncode)
        self.assertIn("inside the repository", ran.stderr)
        nobody = {k: "" for k in ("GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL")}
        for key in nobody:
            del self.env[key]
        self.nothing_made(self.start_in("a"), "Forma's projects folder")

    def test_what_intake_needs_is_asked_before_anything_is_made(self):
        self.nothing_made(self.start_in("a", env={"CENTURION": str(self.tmp / "none")}), "needs Centurion", code=3)
        standin.programs(self.bin, None)  # a Centurion with no folders of workflows
        self.nothing_made(self.start_in("a"), "forma project start", code=3)
        standin.programs(self.bin, str(self.folder))
        self.nothing_made(self.start_in("a", env={"CENTURION_CLAUDE": str(self.tmp / "none")}), "Claude Code", code=3)

    def test_a_repository_is_used_and_its_name_made_one_forma_takes(self):
        folder = self.tmp / "my app"
        folder.mkdir()
        self.git(folder, "init", "-q")
        ran = self.start_in("a", folder=folder)
        self.assertEqual(1, ran.returncode)
        self.assertIn("--name", ran.stderr)
        _, _, said = self.intake("a", "--name", "app", folder=folder)
        self.assertNotIn("made an empty", said)
        self.assertEqual(["my-app"], [r["name"] for r in self.projects()["app"]["repositories"]])


class TestAgain(Start):
    def test_the_same_prompt_goes_on_and_another_is_refused(self):
        run, _, _ = self.intake("a till")
        again = self.start_in("a till")
        self.assertIn("is already active", again.stdout, again.stderr)
        self.assertEqual([run], list(self.daemon.runs))
        self.assertEqual(1, len(self.inbox("desk")))
        other = self.start_in("a bar")
        self.assertEqual(1, other.returncode)
        self.assertIn("the first prompt was added to it", other.stderr)
        command = "forma drop --commit " + self.projects()["desk"]["folder"] + " -"
        self.assertIn(command, other.stderr)
        self.demo.run(*command.split()[1:], stdin="a bar")
        self.assertEqual(2, len(self.inbox("desk")))
        self.clean("desk")
        named = self.start_in("a till", "--name", "other")
        self.assertIn("without --name", named.stderr)

    def test_a_prompt_that_was_not_kept_may_be_replaced_and_one_that_was_is_committed_first(self):
        folder = self.tmp / "a"
        folder.mkdir()
        # Stopped after the project is made and before the drop is.
        ran = self.start_in("first", folder=folder, env=self.stopping("commit --quiet"))
        self.assertEqual(1, ran.returncode, ran.stdout + ran.stderr)
        self.assertEqual([], self.inbox("a"))
        self.intake("second", folder=folder)
        drop, = self.inbox("a")
        self.assertEqual(b"second", self.text("a", drop["id"]))
        folder = self.tmp / "b"
        folder.mkdir()
        # Killed before the drop is committed.
        self.start_in("first", folder=folder, env=self.stopping("Drop: prompt", "SIGKILL"))
        other = self.start_in("second", folder=folder)
        self.assertEqual(1, other.returncode, other.stdout + other.stderr)
        self.assertIn("the first prompt was added to it", other.stderr)
        self.clean("b")
        drop, = self.inbox("b")
        self.assertEqual(b"first", self.text("b", drop["id"]))

    def test_another_text_under_the_drop_s_name_is_not_taken_for_the_prompt(self):
        folder = self.tmp / "a"
        folder.mkdir()
        self.start_in("first", folder=folder, env=self.stopping("commit --quiet"))
        made = self.projects()["a"]["folder"]
        self.demo.run("drop", "--commit", "--name", "prompt", made, "-", stdin="by hand")
        ran = self.start_in("first", folder=folder)
        self.assertEqual(1, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("holds another text as the drop prompt", ran.stderr)
        self.assertEqual({}, self.daemon.runs)

    def test_a_linked_worktree_counts_as_its_repository_and_another_letter_case_as_the_folder(self):
        main = self.tmp / "app"
        main.mkdir()
        self.git(main, "init", "-q", "-b", "main")
        self.git(main, "commit", "-q", "--allow-empty", "-m", "x")
        self.git(main, "worktree", "add", "-q", str(self.tmp / "linked"), "-b", "other")
        self.intake("a", folder=self.tmp / "linked")
        self.assertEqual([str(main)], [r["path"] for r in self.projects()["app"]["repositories"]])
        upper = self.tmp / "DESK"
        if upper.exists():  # a disk that does not tell letter case apart
            self.intake("a")
            self.assertIn("is already active", self.start_in("a", folder=upper).stdout)

    def test_joining_an_active_intake_tells_that_run_s_limit_and_not_this_command_s(self):
        _, _, said = self.intake("a till")
        self.assertIn("intake of it starts: it costs at most 10.00 USD", said)
        self.assertIn("It costs at most 10.00 USD.", said.split("waits for your answer")[1])
        again = self.start_in("a till", "--max-cost", "2")
        self.assertEqual(4, again.returncode, again.stdout + again.stderr)
        self.assertIn("is already active: joining it", again.stdout)
        self.assertIn("the active intake costs at most 10.00 USD: the --max-cost of 2.00 USD given here does not apply", again.stdout)
        self.assertNotIn("at most 2.00", again.stdout)
        self.assertNotIn("intake of it starts", again.stdout)
        self.assertIn("It costs at most 10.00 USD.", again.stdout.split("waits for your answer")[1])
        plain = self.start_in("a till")
        self.assertIn("the active intake costs at most 10.00 USD", plain.stdout)
        self.assertNotIn("does not apply", plain.stdout)
        self.assertNotIn("intake of it starts", plain.stdout)

    def propose(self, project):
        """Draw the change set of the project's prompt, as intake does."""
        folder = self.projects()[project]["folder"]
        read = json.loads(self.demo.run("intake", folder, "prompt"))
        product, = [n for n in read["nodes"] if json.loads(n["manifest"])["kind"] == "product"]
        edits = dict(DRAFT["first"], graph=read["graph"])
        edits["edits"][0]["manifest"] = dict(edits["edits"][0]["manifest"], parent=product["id"])
        made = subprocess.run([self.demo.forma, "propose", "--edits", "-", "--from", read["drop"]["id"], "--json"], cwd=folder,
                              env=self.demo.env, input=json.dumps(edits), capture_output=True, text=True, timeout=60)
        self.assertEqual(0, made.returncode, made.stdout + made.stderr)
        return json.loads(made.stdout)["id"], folder

    def test_a_prompt_that_is_proposed_or_accepted_is_said_to_be_and_no_intake_starts(self):
        run, _, _ = self.intake("a till for the shop")
        self.daemon.end(run, "cancelled")
        proposal, folder = self.propose("desk")
        for says in ("the prompt is already proposed as the change set a-till, which waits for your decision: forma queue --project desk",
                     "the prompt was accepted already, as the change set a-till"):
            ran = self.start_in("a till for the shop")
            self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
            self.assertIn(says, ran.stdout)
            self.assertNotIn("in the inbox", ran.stdout)
            self.assertNotIn("at most", ran.stdout)
            self.assertEqual([run], list(self.daemon.runs))
            self.demo.run("record", str(Path(folder) / "graph"), proposal, "accepted") if "proposed" in says else None

    def test_every_refusal_that_made_nothing_says_so(self):
        folder = self.tmp / "shut"
        folder.mkdir()
        folder.chmod(0o500)
        self.addCleanup(folder.chmod, 0o700)
        self.nothing_made(self.start_in("a", folder=folder), "nothing was made", folder=folder)

    def test_the_help_says_how_to_give_a_prompt_that_starts_with_a_dash(self):
        ran = self.start_in("- a till\n- a shop")
        self.assertEqual(2, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("starts with a dash", ran.stderr)
        self.assertIn("--file", ran.stderr)

    def test_a_repository_of_another_project_is_refused(self):
        orders = self.demo.repositories["orders"]
        ran = self.start_in("a", folder=orders)
        self.assertEqual(1, ran.returncode)
        self.assertIn("is in project demo; nothing was made", ran.stderr)
        self.assertIn("forma drop --commit", ran.stderr)
        self.assertEqual({}, self.daemon.runs)

    def test_a_stop_at_each_step_starts_nothing_and_the_next_run_goes_on(self):
        for at, how in (("init --quiet", "SIGINT"), ("init --quiet -b", "SIGTERM"), ("rev-parse --path-format", "SIGHUP"),
                        ("Drop: prompt", "SIGINT"), ("Drop: prompt", "SIGKILL"), ("init --quiet", "SIGKILL")):
            with self.subTest(at=at, how=how):
                if at == "init --quiet -b":
                    at = "commit --quiet"  # the project folder's first commit
                folder = self.tmp / "s" / how / at.replace(" ", "-").replace(":", "")
                folder.mkdir(parents=True, exist_ok=True)
                name = "n%d" % len(list(self.projects()))
                before = set(self.daemon.runs)
                ran = self.start_in("a", "--name", name, folder=folder, env=self.stopping(at, how))
                self.assertTrue((self.tmp / "stopped").exists(), ran.stdout + ran.stderr)
                if how != "SIGKILL":
                    self.assertEqual(1, ran.returncode, ran.stdout + ran.stderr)
                    self.assertIn("stopped", ran.stderr)
                self.assertEqual(before, set(self.daemon.runs))
                self.intake("a", folder=folder)
                drop, = self.inbox(name)
                self.clean(name)

    def test_one_start_at_a_time_works_on_a_folder(self):
        lock = self.demo.home / "start" / (hashlib.sha256(str(self.desk).encode()).hexdigest() + ".json.lock")
        lock.parent.mkdir(parents=True)
        with lock.open("w") as held:
            fcntl.flock(held, fcntl.LOCK_EX)
            ran = self.start_in("a")
        self.nothing_made(ran, "another forma project start is at work in this folder")
        self.intake("a")
        self.assertEqual({"demo", "desk"}, set(self.projects()))


class OnCenturion(WithCenturion):
    """The whole start on the Centurion that CENTURION names, with the stand-in model: it ends at intake's first gate."""
    record = intake_record

    def setUp(self):
        if not os.environ.get("CENTURION"):
            self.skipTest("set CENTURION to a centurion program to start a project end to end")
        super().setUp()
        self.tmp = Path(tempfile.mkdtemp(prefix="ps-", dir="/tmp")).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)
        env = offline.offline_env(self.tmp, intake_record.FAKE)
        listed = subprocess.run([self.program, "grant", "list", "--help"], env=env, capture_output=True, text=True, timeout=60)
        if listed.returncode or "grant list" not in listed.stdout:
            self.skipTest("the Centurion at %s has no list of what a run may be granted" % self.program)
        self.demo = record_of("extract").Demo(self.tmp, env)
        fake = str(self.stand_in(lambda saved: saved["drops"].update(prompt=DRAFT)))
        self.database = self.tmp / "c.db"
        self.env = dict(self.demo.env, CENTURION=self.program, CENTURION_DATABASE=str(self.database), CENTURION_CLAUDE=fake,
                        CENTURION_CODEX=fake)
        written = json.loads(self.demo.run("workflows", "--json"))
        config = Path(self.env["CENTURION_HOME"]) / "config.toml"
        config.parent.mkdir(parents=True, exist_ok=True)
        config.write_text('[workflow_folder."forma"]\npath = %s\n' % json.dumps(written["path"]))
        # The daemon that forma starts for this database is this test's to stop.
        self.addCleanup(subprocess.run, [self.program, "--database", str(self.database), "serve", "stop"], env=self.env,
                        capture_output=True, timeout=60)

    def test_a_prompt_ends_at_intake_s_first_gate(self):
        desk = self.tmp / "desk"
        desk.mkdir()
        screen = Terminal([self.demo.forma, "project", "start", "a till for the shop"], desk, self.env)
        self.addCleanup(screen.close)
        screen.wait_for("reading or changing files elsewhere")
        screen.approve()
        screen.wait_for("Change set a-till, from the drop prompt")
        screen.send("\x03")
        screen.wait_for("Intake goes on.")
        screen.wait_for("It costs at most 10.00 USD.")
        self.assertEqual(0, screen.exit())
        stopped = subprocess.run([self.demo.forma, "intake", "--stop", "--project", "desk"], env=self.env, cwd=self.tmp,
                                 capture_output=True, text=True, timeout=60)
        self.assertEqual(0, stopped.returncode, stopped.stderr)


del Project  # the tests of the other module are its own

if __name__ == "__main__":
    unittest.main()
