"""forma build, run as a person runs it, through a pseudo-terminal, against a
stand-in Centurion (standin_centurion.py). The end-to-end tests run the whole
workflow on a real Centurion, with the stand-in model, when CENTURION names one;
the rest need none. No model is called.
"""
import json
import os
from pathlib import Path
import re
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

from loop_runs import PERSON, WithCenturion, as_a_person, beside, record_of  # noqa: E402
import offline  # noqa: E402
import standin_centurion as standin  # noqa: E402
from terminal import Terminal  # noqa: E402

record = record_of("build")
ACCEPT = "FEAT-01a27f54-f150-72c9-a144-000000000005"


def load_tests(_loader, suite, _pattern):
    return beside(suite)


class Built(unittest.TestCase):
    """What a test asks of the demo's repository."""

    def branches(self):
        return self.demo.git(self.demo.code, "for-each-ref", "--format=%(refname:short)", "refs/heads/forma").split()

    def subjects(self, branch="forma/build-1"):
        return self.demo.git(self.demo.code, "log", "--format=%s", "main.." + branch).split("\n")[:-1]

    def assert_checkout_untouched(self):
        self.assertEqual("main", self.demo.git(self.demo.code, "branch", "--show-current").strip())
        self.assertEqual("", self.demo.git(self.demo.code, "status", "--porcelain", "--ignored"))
        self.assertEqual("the fixture\n", self.demo.git(self.demo.code, "log", "--format=%s", "main"))

    def assert_no_worktree_left(self):
        self.assertEqual(1, len(self.demo.git(self.demo.code, "worktree", "list").splitlines()))


class Command(Built):
    def setUp(self):
        # A short path: a socket's is limited to about 100 bytes.
        self.tmp = Path(tempfile.mkdtemp(prefix="fb-", dir="/tmp")).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)
        self.demo = record.Demo(self.tmp, offline.offline_env(self.tmp, record.FAKE))
        self.bin = self.tmp / "bin"
        standin.programs(self.bin, str(self.demo.home.resolve() / "workflows"))
        self.database = self.tmp / "c.db"
        self.env = dict(self.demo.env, CENTURION=str(self.bin / "centurion"), CENTURION_DATABASE=str(self.database))

    def serve(self):
        self.daemon = standin.Daemon(self.database, workflow="forma/build")
        self.addCleanup(self.daemon.stop)
        return self.daemon

    def forma(self, *args):
        """Without a terminal."""
        return subprocess.run([self.demo.forma, "build", *args], cwd=self.demo.code, env=self.env, stdin=subprocess.DEVNULL,
                              capture_output=True, text=True, timeout=60)

    def installed(self):
        said = (self.bin / "commands").read_text(encoding="utf-8").splitlines()
        return [json.loads(line)[2:] for line in said if json.loads(line)[:2] == ["workflow", "install"]]

    def test_with_no_centurion_it_says_so_and_changes_nothing(self):
        self.env["CENTURION"] = str(self.tmp / "none")
        ran = self.forma()
        self.assertEqual(3, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("build needs Centurion", ran.stderr)
        self.assertFalse((self.demo.home / "workflows").exists())
        self.assertEqual([], self.branches())

    def test_outside_a_terminal_it_starts_one_run_prints_its_id_and_waits(self):
        daemon = self.serve()
        screen = subprocess.Popen([self.demo.forma, "build", "--max-cost", "3", "--node", "search"], cwd=self.demo.code,
                                  env=self.env, stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                  text=True)
        self.addCleanup(screen.kill)
        deadline = time.monotonic() + 30
        while not daemon.runs:
            self.assertLess(time.monotonic(), deadline, "nothing was started")
            time.sleep(0.05)
        run, = daemon.runs
        given = dict(daemon.runs[run]["input"])
        git = json.loads(given.pop("git"))
        self.assertEqual("demo@example.test", git[str(self.demo.code)]["committer_email"])
        self.assertEqual({"project": self.demo.id, "node": "search", "max_cost_usd": 3}, given)
        self.assertEqual([["forma/build", "forma/build-unit"]], self.installed())
        daemon.ask(run, "gate-1", "Build 2 units of desk")
        out, errs = screen.communicate(timeout=60)
        self.assertEqual(4, screen.returncode, out + errs)
        for words in (run, "Build 2 units of desk", "Build waits for your answer", "forma build --run " + run):
            self.assertIn(words, out)
        self.assertEqual({}, daemon.answers)
        # A second start joins the first.
        second = self.forma()
        self.assertEqual(4, second.returncode, second.stdout + second.stderr)
        self.assertIn("A build of desk is already active: joining it.", second.stdout)
        self.assertEqual([run], list(daemon.runs))
        stopped = self.forma("--stop")
        self.assertEqual(0, stopped.returncode, stopped.stderr)
        self.assertIn("Stopped the build of desk", stopped.stdout)
        self.assertEqual("cancelled", daemon.runs[run]["status"])

    def test_with_nothing_to_build_or_a_dirty_repository_no_run_is_started(self):
        daemon = self.serve()
        (self.demo.code / "mine.txt").write_text("x\n", encoding="utf-8")
        ran = self.forma()
        self.assertEqual(1, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("changes that are not committed", ran.stderr)
        (self.demo.code / "mine.txt").unlink()
        ran = self.forma("--node", "nothing")
        self.assertEqual(1, ran.returncode, ran.stdout + ran.stderr)
        self.assertEqual({}, daemon.runs)


class Steps(Built):
    """The step that runs a unit's commands, on its own: it needs no Centurion."""

    def setUp(self):
        self.tmp = Path(tempfile.mkdtemp(prefix="fb-", dir="/tmp")).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)
        nodes = [record.node(record.MODEL, "data-model", "model",
                             invariants=["`sh one.sh` succeeds", "`sh two.sh` succeeds"])]
        self.demo = record.Demo(self.tmp, offline.offline_env(self.tmp, record.FAKE), nodes)
        self.log = Path(self.demo.env["HOME"]) / "log"

    def prepared(self, one, two):
        """The unit's worktree with the two scripts, and the arguments that check it."""
        plan = self.demo.step("plan")
        at = ["--unit", "model", "--graph", plan["graph"], "--branch", plan["branch"]]
        self.demo.step("prepare", *at, "--base", plan["repositories"][0]["base"])
        self.demo.step("write", *at, stdin=json.dumps(
            {"write": [{"path": "one.sh", "content": one}, {"path": "two.sh", "content": two}], "delete": []}))
        taken = self.demo.step("take", *at)
        return [self.demo.forma, "build-step", "check", self.demo.id, "--home", str(self.demo.home), *at,
                "--base", taken["base"], "--tree", taken["tree"]]

    def check(self, argv):
        running = subprocess.Popen(argv, env=self.demo.env, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        self.addCleanup(running.communicate)
        self.addCleanup(running.kill)
        return running

    def logged(self):
        return self.log.read_text(encoding="utf-8").split() if self.log.exists() else []

    def started(self, words):
        deadline = time.monotonic() + 30
        while self.logged() != words:
            self.assertLess(time.monotonic(), deadline, "never " + str(words) + ": " + str(self.logged()))
            time.sleep(0.05)

    def test_a_step_that_is_stopped_starts_no_further_command(self):
        running = self.check(self.prepared('echo one >> "$HOME/log"\nsleep 30\n', 'echo two >> "$HOME/log"\n'))
        self.started(["one"])
        running.send_signal(signal.SIGTERM)
        out, errs = running.communicate(timeout=20)
        self.assertNotEqual(0, running.returncode, out)
        self.assertIn("the step was stopped", errs)
        self.assertEqual(["one"], self.logged())

    def test_two_checks_of_a_unit_at_once_do_not_share_a_worktree(self):
        argv = self.prepared('echo one >> "$HOME/log"\nsleep 2\ntest -f one.sh\n', "test -f two.sh\n")
        first = self.check(argv)
        self.started(["one"])
        second = self.check(argv)
        for running in (first, second):
            out, errs = running.communicate(timeout=30)
            self.assertEqual(0, running.returncode, errs)
            self.assertEqual(["pass", "pass"], [r["status"] for r in json.loads(out)["results"]], out)

    def test_stop_waits_for_a_step_that_still_runs_commands(self):
        argv = self.prepared('echo one >> "$HOME/log"\nsleep 3\necho end >> "$HOME/log"\n', "true\n")
        bin = self.tmp / "bin"
        standin.programs(bin, str(self.demo.home.resolve() / "workflows"))
        database = self.tmp / "c.db"
        env = dict(self.demo.env, CENTURION=str(bin / "centurion"), CENTURION_DATABASE=str(database))
        daemon = standin.Daemon(database, workflow="forma/build")
        self.addCleanup(daemon.stop)
        # A run that is active, and a step of it.
        screen = subprocess.Popen([self.demo.forma, "build"], cwd=self.demo.code, env=env, stdin=subprocess.DEVNULL,
                                  stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        self.addCleanup(screen.kill)
        deadline = time.monotonic() + 30
        while not daemon.runs:
            self.assertLess(time.monotonic(), deadline, "nothing was started")
            time.sleep(0.05)
        daemon.ask(next(iter(daemon.runs)), "gate-1", "Build")
        screen.communicate(timeout=60)
        running = self.check(argv)
        self.started(["one"])
        stopped = subprocess.run([self.demo.forma, "build", "--stop"], cwd=self.demo.code, env=env, capture_output=True,
                                 text=True, timeout=60)
        self.assertEqual(0, stopped.returncode, stopped.stderr)
        self.assertEqual(["one", "end"], self.logged(), "said stopped with a command still running")
        running.communicate(timeout=30)
        self.assert_no_worktree_left()


class EndToEnd(WithCenturion, Built):
    """The whole workflow on the Centurion that CENTURION names, with the stand-in model, driven by forma build alone."""
    record = record

    def setUp(self):
        if not os.environ.get("CENTURION"):
            self.skipTest("set CENTURION to a centurion program to run build end to end")
        super().setUp()
        self.tmp = Path(tempfile.mkdtemp(prefix="fb-", dir="/tmp")).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)
        listed = subprocess.run([self.program, "workflow", "list", "--help"], env=offline.offline_env(self.tmp, record.FAKE),
                                capture_output=True, text=True, timeout=60)
        if listed.returncode:
            self.skipTest("the Centurion at %s loads no workflow folder" % self.program)
        self.demo = record.Demo(self.tmp, offline.offline_env(self.tmp, record.FAKE))
        # A turn waits while the file "hold-<unit>" is there, and says that it does.
        fake = self.stand_in()
        text = fake.read_text(encoding="utf-8")
        held = ('    hold = os.path.join(HERE, "hold-" + str(task and task.get("unit")))\n'
                '    while os.path.exists(hold):\n'
                '        open(hold + ".held", "w").close()\n'
                '        __import__("time").sleep(0.1)\n')
        self.assertEqual(1, text.count("    if task is None:\n"))
        fake.write_text(text.replace("    if task is None:\n", held + "    if task is None:\n"), encoding="utf-8")
        self.standin = fake.parent
        self.database = self.tmp / "c.db"
        # The run commits as the person does, so it has no fixed date.
        self.env = {k: v for k, v in self.demo.env.items() if not k.endswith("_DATE")}
        self.env.update(CENTURION=self.program, CENTURION_DATABASE=str(self.database), CENTURION_CLAUDE=str(fake),
                        CENTURION_CODEX=str(fake))
        as_a_person(self.env)
        folder = json.loads(self.demo.run("workflows", "--json"))
        config = Path(self.env["CENTURION_HOME"])
        config.mkdir(parents=True, exist_ok=True)
        (config / "config.toml").write_text('[workflow_folder."forma"]\npath = %s\n' % json.dumps(folder["path"]))
        # The daemon that forma starts for this database is this test's to stop.
        self.addCleanup(subprocess.run, [self.program, "--database", str(self.database), "serve", "stop"], env=self.env,
                        capture_output=True, timeout=60)
        self.addCleanup(self.release)

    def release(self):
        for hold in self.standin.glob("hold-*"):
            hold.unlink()

    def terminal(self, *args):
        screen = Terminal([self.demo.forma, "build", *args], self.demo.code, self.env)
        self.addCleanup(screen.close)
        return screen

    def forma(self, *args):
        return subprocess.run([self.demo.forma, *args], cwd=self.demo.code, env=self.env, stdin=subprocess.DEVNULL,
                              capture_output=True, text=True, timeout=120)

    def wait(self, what, ready, screen):
        """Wait for something, reading the screen so that it goes on drawing."""
        deadline = time.monotonic() + 120
        while not ready():
            self.assertLess(time.monotonic(), deadline, "never " + what + ":\n" + screen.text[-4000:])
            screen.read(0.1)

    def daemons(self):
        """The daemons of this test's database, and of no other."""
        found = subprocess.run(["pgrep", "-f", "centuriond --database %s " % self.database], capture_output=True, text=True)
        return [int(pid) for pid in found.stdout.split()]

    def kill_daemon(self):
        pids = self.daemons()
        self.assertEqual(1, len(pids), pids)
        os.kill(pids[0], signal.SIGKILL)

    def prompts(self):
        file = self.standin / "prompts.jsonl"
        return file.read_text(encoding="utf-8").splitlines() if file.exists() else []

    def results(self):
        answer = json.loads(self.forma("query", "evals", "--dir", str(self.demo.folder)).stdout or "null")
        return answer

    def test_build_what_passes_and_stop_what_waits_on_a_failure(self):
        screen = self.terminal()
        screen.wait_for("Build 4 units of desk from the graph")
        screen.wait_for("sh check.sh")
        screen.wait_for("The models cost at most 10.00 USD")
        self.assertEqual([], self.branches(), "written before an approval")
        self.assertEqual([], self.prompts(), "a model was called before an approval")
        self.assert_no_worktree_left()
        self.assertNotIn("recording the results", screen.text)
        screen.approve()
        screen.wait_for("Build is done.", timeout=180)
        screen.wait_for("Failed: broken:")
        screen.wait_for("Not built: after, which requires broken")
        screen.wait_for("Evals: 3 pass, 1 fail, 1 skipped.")
        screen.wait_for("Cost:")
        self.assertEqual(0, screen.exit())
        self.assertEqual(["Build: model", "Build: search"], sorted(self.subjects()))
        self.assertEqual("find\n", self.demo.git(self.demo.code, "show", "forma/build-1:search.txt"))
        self.assertEqual({"%s, %s" % (PERSON, PERSON)},
                         set(self.demo.git(self.demo.code, "log", "--format=%an <%ae>, %cn <%ce>", "main..forma/build-1").splitlines()))
        # A judged pass is kept with the files the judge was given.
        log = self.demo.git(self.demo.code, "log", "--format=%B", "-1", "--grep=^Build: search", "forma/build-1")
        self.assertIn('Forma-Judged: "search.txt"', log)
        self.assertEqual("", self.demo.git(self.demo.code, "log", "--all", "--format=%H", "--", "notes.txt", "after.txt"))
        self.assert_checkout_untouched()
        self.assert_no_worktree_left()
        loaded = json.loads((self.demo.folder / ".forma/results.json").read_text(encoding="utf-8"))
        statuses = {r["id"]: r["status"] for r in loaded["results"]}
        self.assertEqual("pass", statuses[record.MODEL + ":invariant:1"])
        self.assertEqual("fail", statuses[record.BROKEN + ":invariant:1"])
        self.assertNotIn("pass", [s for i, s in statuses.items() if i.startswith(record.AFTER)])
        # The builder is never given the judge's task, and the judge was told what it judged.
        for prompt in self.prompts():
            self.assertNotIn('\\"task\\":\\"judge\\",\\"unit\\":\\"model\\"', prompt)

        nothing = self.forma("build", "--node", "search")
        self.assertEqual(0, nothing.returncode, nothing.stdout + nothing.stderr)
        self.assertIn("Nothing to build: 2 units are built and current.", nothing.stdout)

    def replies(self, change):
        file = self.standin / "replies.json"
        saved = json.loads(file.read_text(encoding="utf-8"))
        change(saved)
        file.write_text(json.dumps(saved), encoding="utf-8")

    def held_build(self, unit, *args):
        """A build that was approved, stopped in the builder's turn of a unit."""
        (self.standin / ("hold-" + unit)).write_text("")
        screen = self.terminal(*args)
        screen.wait_for("Approve to start.")
        screen.approve()
        self.wait(unit + "'s turn", (self.standin / ("hold-%s.held" % unit)).exists, screen)
        return screen

    def ends_stopped(self, screen, why):
        self.release()
        screen.wait_for("Build failed: ", timeout=180)
        screen.wait_for(why)
        screen.wait_for("units were committed to forma/build-1 before;")
        screen.wait_for("USD spent")
        self.assertEqual(1, screen.exit())
        # What the turns cost, and not the unit's whole share of the 10. A turn that was lost, as a loaded machine may
        # lose one, is counted as its whole limit of 1.
        spent = re.findall(r"before;\s*([0-9.]+)\s*USD\s*spent", screen.text)
        self.assertLess(float(spent[-1]), 5, screen.text[-2000:])

    def test_a_graph_that_changes_under_a_run_stops_it(self):
        screen = self.held_build("search", "--node", "search")
        node = self.demo.folder / "graph" / record.SEARCH / "node.json"
        node.write_text(node.read_text(encoding="utf-8").replace("It is search.", "It searches."), encoding="utf-8")
        self.ends_stopped(screen, "the graph changed since the build was planned")
        self.assertEqual(["Build: model"], self.subjects())
        self.assert_no_worktree_left()

    def test_a_build_branch_that_is_checked_out_under_a_run_stops_it(self):
        screen = self.held_build("search", "--node", "search")
        self.demo.git(self.demo.code, "checkout", "-q", "forma/build-1")
        self.ends_stopped(screen, "is checked out in")
        self.assertEqual(["Build: model"], self.subjects())

    def test_a_repository_made_dirty_at_the_gate_stops_the_run(self):
        screen = self.terminal("--node", "search")
        screen.wait_for("Approve to start.")
        (self.demo.code / "mine.txt").write_text("x\n", encoding="utf-8")
        screen.approve()
        screen.wait_for("has changes that are not committed", timeout=180)
        screen.wait_for("0.00 USD spent")
        self.assertEqual(1, screen.exit())
        self.assertEqual(([], []), (self.branches(), self.prompts()))

    def with_an_accept_line(self, lands=None):
        """A feature that lands on model and on broken, which never passes, with an accept line that needs what model
        writes."""
        feature = {"forma": "node", "version": 1, "id": ACCEPT, "kind": "feature", "name": "both", "files": [],
                   "intent": "It is both.", "audience": "product",
                   "requires": lands or record.requires(record.MODEL, "Book") + record.requires(record.BROKEN, "snap"),
                   "accept": [{"name": "Model is there.", "given": ["a"], "when": ["b"],
                               "then": ["`test -f model.txt` succeeds"]}]}
        product, = (self.demo.folder / "graph").glob("PROD-*")
        folder = self.demo.folder / "graph" / ACCEPT
        folder.mkdir()
        (folder / "node.json").write_text(json.dumps(dict(feature, parent=product.name)), encoding="utf-8")
        self.demo.run("lint", str(self.demo.folder))
        self.demo.git(self.demo.folder, "add", "-A")
        self.demo.git(self.demo.folder, "commit", "-q", "-m", "a feature")

    def accept_status(self):
        loaded = json.loads((self.demo.folder / ".forma/results.json").read_text(encoding="utf-8"))
        return {r["id"]: r["status"] for r in loaded["results"]}.get(ACCEPT + ":accept:1")

    def test_an_accept_line_does_not_fail_a_unit_for_what_another_lacks(self):
        self.with_an_accept_line()
        screen = self.terminal()
        screen.wait_for("Approve to start.")
        screen.approve()
        screen.wait_for("Build is done.", timeout=180)
        screen.wait_for("Failed: broken:")
        self.assertEqual(0, screen.exit())
        self.assertEqual(["Build: model", "Build: search"], sorted(self.subjects()))
        self.assertEqual("skip", self.accept_status())

    def test_a_feature_across_repositories_fails_no_unit(self):
        repositories = {"desk": self.demo.code}
        for name in ("two", "bare"):
            repositories[name] = self.demo.code.parent / name
            self.demo.git(self.demo.code.parent, "init", "-q", "-b", "main", str(repositories[name]))
            self.demo.git(repositories[name], "commit", "-q", "--allow-empty", "-m", "start")
            self.demo.run("project", "add", "--as", name, self.demo.id, str(repositories[name]))
        places = [{"node": node, "repository": repository, "path": path + "/", "language": "go"}
                  for node, repository, path in ((record.MODEL, "desk", "model"), (record.SEARCH, "two", "search"),
                                                 (record.BROKEN, "bare", "broken"), (record.AFTER, "bare", "after"))]
        (self.demo.folder / "graph" / "placement.json").write_text(
            json.dumps({"forma": "placement", "version": 1, "places": places}), encoding="utf-8")
        self.with_an_accept_line(record.requires(record.MODEL, "Book") + record.requires(record.SEARCH, "find"))
        screen = self.terminal()
        screen.wait_for(ACCEPT + ":accept:1 is about units in more than one repository")
        screen.wait_for("Approve to start.")
        screen.approve()
        screen.wait_for("Build is done.", timeout=180)
        screen.wait_for("Look: branch forma/build-1 of desk")
        screen.wait_for("Look: branch forma/build-1 of two")
        screen.wait_for("Failed: broken:")
        self.assertEqual(0, screen.exit())
        self.assertNotIn("of bare, in", screen.text)
        self.assertEqual(["Build: model"], self.subjects())
        self.assertIn("Build: search", self.demo.git(repositories["two"], "log", "--format=%s", "forma/build-1"))
        self.assertEqual("skip", self.accept_status())

    def test_a_part_of_a_feature_can_be_built(self):
        self.with_an_accept_line()
        screen = self.terminal("--node", "model")
        screen.wait_for("needs broken, which this build does not build")
        screen.wait_for("Approve to start.")
        screen.approve()
        screen.wait_for("Build is done.", timeout=180)
        self.assertEqual(0, screen.exit())
        self.assertEqual(["Build: model"], self.subjects())
        self.assertIn(self.accept_status(), (None, "skip"))

    def test_a_build_where_nothing_passes_says_what_failed(self):
        screen = self.terminal("--node", "broken")
        screen.wait_for("Approve to start.")
        screen.approve()
        screen.wait_for("no unit passed: broken:", timeout=180)
        screen.wait_for("USD spent")
        self.assertEqual(1, screen.exit())
        self.assertEqual([], self.subjects())
        self.assert_no_worktree_left()

    def test_what_the_builder_could_not_write_is_said(self):
        self.replies(lambda saved: saved["model"]["first"]["write"].append({"path": "../out", "content": "x"}))
        self.replies(lambda saved: saved["model"]["first"].update(read=[]))
        screen = self.terminal("--node", "model")
        screen.wait_for("Approve to start.")
        screen.approve()
        screen.wait_for("Build is done.", timeout=180)
        screen.wait_for("committed without what its builder could not write")
        self.assertEqual(0, screen.exit())

    def test_not_approved_writes_nothing_and_calls_no_model(self):
        screen = self.terminal()
        screen.wait_for("Approve to start.")
        screen.reject("not now")
        screen.wait_for("Build was not started")
        self.assertEqual(0, screen.exit())
        self.assertEqual(([], []), (self.branches(), self.prompts()))
        self.assert_no_worktree_left()

    def test_a_build_commits_as_the_person_does_in_the_repository(self):
        self.demo.git(self.demo.code, "config", "user.email", "work@example.test")
        # Ignored by the person's own patterns, so it is no change that is not committed, in the run either.
        (self.demo.code / "notes.local").write_text("x\n", encoding="utf-8")
        # What an eval's command sees: the run's own home and the toolchains, and nothing that opens the person's accounts.
        toolchains = str(self.tmp / "toolchains")
        Path(toolchains).mkdir()
        self.env.update(RUSTUP_HOME=toolchains, SSH_AUTH_SOCK="/nowhere", XDG_CONFIG_HOME=str(self.tmp / "config"))
        seen = ('test "$RUSTUP_HOME" = %s && test ! -e "$HOME/.gitconfig" && test "$HOME" != %s && '
                'test "$GIT_CONFIG_NOSYSTEM" = 1 && test -z "$SSH_AUTH_SOCK$XDG_CONFIG_HOME$GIT_CONFIG_GLOBAL" && '
                % (toolchains, self.env["HOME"]))

        def looking(saved):
            text = json.dumps(saved)
            self.assertIn("test -f model.txt", text)
            saved.clear()
            saved.update(json.loads(text.replace("test -f model.txt", json.dumps(seen)[1:-1] + "test -f model.txt")))
        self.replies(looking)
        screen = self.terminal("--node", "search")
        screen.wait_for("Approve to start.")
        screen.approve()
        screen.wait_for("Build is done.", timeout=180)
        screen.wait_for("Built: model")
        self.assertEqual(0, screen.exit())
        self.assertEqual({"work@example.test work@example.test"},
                         set(self.demo.git(self.demo.code, "log", "--format=%ae %ce", "main..forma/build-1").splitlines()))

    def test_a_stop_keeps_what_was_committed_and_removes_the_worktrees(self):
        (self.standin / "hold-search").write_text("")
        screen = self.terminal("--node", "search")
        screen.wait_for("Approve to start.")
        screen.approve()
        self.wait("search's turn", (self.standin / "hold-search.held").exists, screen)
        screen.send("\x03")
        screen.wait_for("Build goes on.")
        self.assertEqual(0, screen.exit())
        stopped = self.forma("build", "--stop")
        self.assertEqual(0, stopped.returncode, stopped.stderr)
        self.release()
        self.assertEqual(["Build: model"], self.subjects())
        self.assert_checkout_untouched()
        self.assert_no_worktree_left()
        self.assertIn(record.MODEL + ":invariant:1",
                      (self.demo.folder / ".forma/results.json").read_text(encoding="utf-8"))
        # It goes on from what was committed.
        screen = self.terminal("--node", "search")
        screen.wait_for("Build 1 unit of desk")
        screen.wait_for("forma/build-1")
        screen.approve()
        screen.wait_for("Build is done.", timeout=180)
        self.assertEqual(0, screen.exit())
        self.assertEqual(["Build: search", "Build: model"], self.subjects("forma/build-2"))

    def test_the_daemon_killed_in_a_turn_an_eval_and_a_commit(self):
        (self.standin / "hold-search").write_text("")
        # The eval's home is the run's own, so it finds the file by its whole path.
        slow = Path(self.env["HOME"]) / "slow-eval"
        slow.write_text("")

        def whole_path(saved):
            text = json.dumps(saved).replace("$HOME/slow-eval", str(slow))
            saved.clear()
            saved.update(json.loads(text))
        self.replies(whole_path)
        screen = self.terminal("--node", "search")
        screen.wait_for("Approve to start.")
        screen.approve()
        # In the eval of model: its command took the file and sleeps.
        self.wait("model's eval", lambda: not slow.exists(), screen)
        self.kill_daemon()
        # In the builder's turn of search.
        self.wait("search's turn", (self.standin / "hold-search.held").exists, screen)
        first = self.daemons()
        self.kill_daemon()
        self.release()
        # And as soon as search is committed.
        self.wait("search's commit", lambda: "forma/build-1" in self.branches() and "Build: search" in self.subjects(), screen)
        for pid in set(self.daemons()) - set(first):
            os.kill(pid, signal.SIGKILL)
        screen.wait_for("Build is done.", timeout=240)
        self.assertEqual(0, screen.exit())
        self.assertEqual(["Build: search", "Build: model"], self.subjects())
        self.assert_checkout_untouched()
        self.assert_no_worktree_left()


if __name__ == "__main__":
    unittest.main()
