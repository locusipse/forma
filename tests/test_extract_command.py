"""forma extract, run as a person runs it, through a pseudo-terminal, against a
stand-in Centurion (standin_centurion.py). The last test runs the whole
workflow on a real Centurion, with the stand-in model, when CENTURION names one;
the rest need none. No model is called.
"""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import time
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

from loop_runs import PERSON, WithCenturion, as_a_person, beside, granted, record_of, tree  # noqa: E402
from evals import tools  # noqa: E402
import offline  # noqa: E402
import standin_centurion as standin  # noqa: E402
from terminal import Terminal  # noqa: E402

record = record_of("extract")


def load_tests(_loader, suite, _pattern):
    return beside(suite)


def snapshot(folder):
    """Every file under folder, with its bytes."""
    return {p.relative_to(folder).as_posix(): p.read_bytes() for p in folder.rglob("*") if p.is_file()}


class Command(unittest.TestCase):
    def setUp(self):
        # A short path: a socket's is limited to about 100 bytes.
        self.tmp = Path(tempfile.mkdtemp(prefix="fx-", dir="/tmp")).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)
        self.demo = record.Demo(self.tmp, offline.offline_env(self.tmp, record.FAKE))
        self.bin = self.tmp / "bin"
        self.folder = self.demo.home.resolve() / "workflows"
        standin.programs(self.bin, str(self.folder))
        self.database = self.tmp / "c.db"
        self.env = dict(self.demo.env, CENTURION=str(self.bin / "centurion"), CENTURION_DATABASE=str(self.database))
        self.daemon = None

    def serve(self, **options):
        self.daemon = standin.Daemon(self.database, **options)
        self.addCleanup(self.daemon.stop)
        return self.daemon

    def forma(self, *args, cwd=None):
        """Without a terminal."""
        return subprocess.run([self.demo.forma, "extract", *args], cwd=cwd or self.demo.repositories["orders"], env=self.env,
                              stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=60)

    def terminal(self, *args):
        screen = Terminal([self.demo.forma, "extract", *args], self.demo.repositories["orders"], self.env)
        self.addCleanup(screen.close)
        return screen

    def refused(self, *words):
        """It cannot be used: one sentence with what to do, and nothing of Forma's changed."""
        before = snapshot(self.demo.home)
        ran = self.forma()
        self.assertEqual(3, ran.returncode, ran.stdout + ran.stderr)
        for each in words:
            self.assertIn(each, ran.stderr)
        self.assertEqual("", ran.stdout)
        self.assertEqual(before, snapshot(self.demo.home))
        return ran.stderr

    def started(self):
        deadline = time.monotonic() + 30
        while not self.daemon.runs:
            self.assertLess(time.monotonic(), deadline, "nothing was started")
            time.sleep(0.05)
        return next(iter(self.daemon.runs))

    def test_no_centurion_changes_nothing(self):
        self.env.pop("CENTURION")
        self.env["CENTURION_HOME"] = str(self.tmp / "no-centurion")
        said = self.refused("extract needs Centurion, which is not installed: install it")
        self.assertEqual(1, said.count("\n"))
        self.assertFalse((self.tmp / "no-centurion").exists())

    def test_a_centurion_without_workflow_folders_is_too_old(self):
        standin.programs(self.bin)
        self.refused("needs a Centurion newer than 0.4.0")

    def test_a_centurion_before_the_new_manifests_is_told_before_anything_is_installed(self):
        standin.programs(self.bin, str(self.folder), old=True)
        self.refused("needs a Centurion newer than 0.4.0")
        self.assertNotIn('"install"', (self.bin / "commands").read_text())
        # The person is about to update: a daemon of the old one, started now, would go on serving.
        self.assertFalse(Path(str(self.database) + ".serve.log").exists(), "a daemon was started")

    def test_a_folder_that_is_not_listed_is_told_and_the_config_is_not_written(self):
        standin.programs(self.bin, str(self.tmp / "another"))
        config = Path(self.env["CENTURION_HOME"]) / "config.toml"
        said = self.refused("does not list Forma's workflows: add these lines to " + str(config),
                            '[workflow_folder."forma"]\npath = %s\n' % json.dumps(str(self.folder)))
        self.assertIn("then run forma extract again", said)
        self.assertFalse(config.exists())
        self.assertFalse(self.folder.exists())

    def test_a_missing_claude_code_is_told(self):
        self.env["CENTURION_CLAUDE"] = str(self.tmp / "no-claude")
        self.refused("needs Claude Code, which is not installed")

    def test_a_daemon_that_does_not_start_is_told(self):
        self.refused("Centurion's daemon did not start", str(self.database) + ".serve.log")
        self.assertIn("the store is damaged", Path(str(self.database) + ".serve.log").read_text())

    def test_a_daemon_that_lacks_an_operation_is_told_apart_from_the_program(self):
        self.serve(ops=["run.list"])
        said = self.refused("needs a Centurion newer than 0.4.0", "the running Centurion daemon is older",
                            "centurion serve stop")
        self.assertNotIn("update it", said)

    def test_a_run_that_is_active_is_still_joined_when_centurion_is_too_old_to_start_one(self):
        daemon = self.serve()
        running = subprocess.Popen([self.demo.forma, "extract"], cwd=self.demo.repositories["orders"], env=self.env,
                                   stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        self.addCleanup(running.kill)
        run = self.started()
        daemon.ask(run, "gate-1", "Approve to start.")
        running.communicate(timeout=60)
        standin.programs(self.bin, str(self.folder), old=True)
        again = self.forma()
        self.assertEqual(4, again.returncode, again.stdout + again.stderr)
        self.assertIn("already active: joining it", again.stdout)
        self.assertIn("Approve to start.", again.stdout)
        self.assertEqual(1, len(daemon.asked("run.start_bundle")))

    def test_it_asks_planar_where_a_project_is(self):
        calls, planar = self.tmp / "calls", self.tmp / "planar"
        planar.write_text("#!/bin/sh\necho \"$*\" >> '%s'\nexit 1\n" % calls, encoding="utf-8")
        planar.chmod(0o755)
        self.env["FORMA_PLANAR"] = str(planar)
        self.serve()
        for command in (("extract", "--stop"), ("units", "demo")):
            calls.unlink(missing_ok=True)
            subprocess.run([self.demo.forma, *command], cwd=self.demo.repositories["orders"], env=self.env,
                           stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=60)
            self.assertTrue(calls.exists(), command)

    def test_with_no_git_identity_it_says_so_and_starts_no_run(self):
        for name in ("GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL"):
            self.env.pop(name, None)
        self.serve()
        ran = self.forma()
        self.assertEqual(1, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("git has no identity to commit with", ran.stderr)
        self.assertEqual({}, self.daemon.runs)

    def settings(self, text):
        self.demo.home.mkdir(parents=True, exist_ok=True)
        (self.demo.home / "config.toml").write_text(text, encoding="utf-8")

    def test_the_centurion_setting_names_the_program_that_is_run(self):
        self.env.pop("CENTURION")
        self.env["CENTURION_HOME"] = str(self.tmp / "no-centurion")
        self.settings('centurion = "%s"\n' % (self.bin / "centurion"))
        # The named program's daemon does not start: forma got as far as it.
        ran = self.forma()
        self.assertIn("Centurion's daemon did not start", ran.stderr)
        self.assertIn('"workflow"', (self.bin / "commands").read_text())

    def test_the_extract_settings_are_what_an_extract_is_started_with(self):
        self.settings('[extract]\nmax_cost = 3\ndepth = "parts"\nmax_read = 9000\n')
        daemon = self.serve()
        running = subprocess.Popen([self.demo.forma, "extract"], cwd=self.demo.repositories["orders"], env=self.env,
                                   stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        self.addCleanup(running.kill)
        run = self.started()
        daemon.ask(run, "gate-1", "Approve to start.")
        running.communicate(timeout=60)
        given = daemon.runs[run]["input"]
        given = json.loads(given) if isinstance(given, str) else given
        self.assertEqual({"depth": "parts", "max_cost_usd": 3, "max_read_bytes": 9000}, given["options"])

    def test_without_a_terminal_it_starts_says_how_to_answer_and_answers_nothing(self):
        daemon = self.serve()
        running = subprocess.Popen([self.demo.forma, "extract", "--max-cost", "3", "--depth", "parts"],
                                   cwd=self.demo.repositories["orders"], env=self.env, stdin=subprocess.DEVNULL,
                                   stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        self.addCleanup(running.kill)
        run = self.started()
        daemon.ask(run, "gate-1", "To read: 7 files.\nApprove to start.")
        out, errors = running.communicate(timeout=60)
        self.assertEqual(4, running.returncode, out + errors)
        for words in ("run " + run, "approval needed gate-1:", "To read: 7 files.", "forma extract --run " + run,
                      "Extract waits for your answer."):
            self.assertIn(words, out)
        self.assertNotIn("workflow", out)
        self.assertEqual([], daemon.asked("centurion.gate.answer"))
        self.assertEqual([], daemon.asked("daemon.hold"), "no screen is open")
        start, = daemon.asked("run.start_bundle")
        git = json.loads(start["input"].pop("git"))
        self.assertEqual({str(self.demo.folder), *map(str, self.demo.repositories.values())}, set(git))
        self.assertEqual("demo@example.test", git[str(self.demo.folder)]["author_email"])
        self.assertEqual({"project": self.demo.id, "options": {"depth": "parts", "max_cost_usd": 3, "max_read_bytes": 60000}},
                         start["input"])
        self.assertEqual(86400000, start["budget"]["run_deadline_ms"])
        self.assertTrue((self.folder / "extract/bundle.json").is_file())
        commands = (self.bin / "commands").read_text()
        self.assertIn('["workflow", "install", "forma/extract", "forma/extract-draft"]', commands)

        again = self.forma("demo", "--max-cost", "9")
        self.assertEqual(4, again.returncode, again.stdout + again.stderr)
        self.assertIn("already active: joining it", again.stdout)
        self.assertIn("keeps the options it was started with", again.stdout)
        self.assertIn("To start over: forma extract demo --stop, then forma extract demo.\n", again.stdout)
        self.assertIn("approval needed gate-1:", again.stdout)
        self.assertEqual(1, len(daemon.asked("run.start_bundle")), "a second extract was started")

        stopped = self.forma("--stop")
        self.assertEqual(0, stopped.returncode, stopped.stderr)
        self.assertEqual("cancelled", daemon.runs[run]["status"])
        self.assertEqual(1, self.forma("--stop").returncode)
        shown = self.forma("--run", run)
        self.assertEqual(1, shown.returncode, shown.stdout + shown.stderr)
        self.assertIn("Extract was stopped.", shown.stdout)

    def test_the_screen_follows_through_a_drop_and_a_restart_and_gives_each_answer_once(self):
        daemon = self.serve()
        screen = self.terminal()
        run = self.started()
        daemon.ask(run, "gate-1", "To read: 7 files. Approve to start.")
        screen.wait_for("To read: 7 files.")
        daemon.lose_replies = 1
        screen.approve()
        screen.wait_for("Answer sent for prompt gate-1.")
        sent = daemon.asked("centurion.gate.answer")
        self.assertEqual(2, len(sent), "the answer whose reply was lost is sent again")
        self.assertEqual(sent[0], sent[1], "with the same request key")
        self.assertEqual("approve", sent[0]["decision"])

        daemon.drop()
        daemon.ask(run, "gate-2", "Which systems should be drawn further?", kind="question")
        screen.wait_for("Which systems should be drawn further?")
        screen.answer("all")
        screen.wait_for("Answer sent for prompt gate-2.")

        daemon.stop()
        screen.wait_for("reconnecting")
        daemon.start()
        daemon.ask(run, "gate-3", "The atlas: + orders (system)")
        screen.wait_for("The atlas: + orders (system)")
        screen.reject("Call it the register")
        screen.wait_for("Answer sent for prompt gate-3.")
        self.assertEqual("Call it the register", daemon.asked("centurion.gate.answer")[-1]["reason"])
        self.assertEqual("reject", daemon.asked("centurion.gate.answer")[-1]["decision"])
        follows = daemon.asked("run.follow")
        self.assertGreaterEqual(len(follows), 3)
        self.assertEqual(sorted(f["after_sequence"] for f in follows), [f["after_sequence"] for f in follows])
        self.assertGreater(follows[-1]["after_sequence"], follows[0]["after_sequence"])
        self.assertGreaterEqual(len(daemon.asked("daemon.hold")), 3)

        daemon.end(run, "completed", result={
            "project": self.demo.id, "state": "done", "added": [{"name": "orders", "kind": "system"}], "questions": ["offline"],
            "applied": ["PROP-1"], "rejected": ["parts of orders"], "failed": [], "notes": [], "left_out": ["a: 3 files"],
            "code_changes": [], "cost_usd": 0.5, "max_cost_usd": 10})
        for words in ("Extract is done.", "Drawn: orders (system)", "open questions in the graph: offline",
                      "Left out by you: parts of orders", "Not all of the code was read: a: 3 files",
                      "Cost: 0.50 USD of at most 10.00.", "Look: forma project open demo"):
            screen.wait_for(words)
        self.assertEqual(0, screen.exit())

    def test_leaving_keeps_it_going_and_coming_back_shows_the_same_prompt(self):
        daemon = self.serve()
        screen = self.terminal()
        run = self.started()
        daemon.ask(run, "gate-1", "The atlas: + orders (system)")
        screen.wait_for("The atlas")
        screen.send("q")
        screen.wait_for("Extract goes on. To come back: forma extract demo")
        screen.wait_for("It ends a day after it started")
        self.assertEqual(0, screen.exit())
        self.assertEqual("waiting_user", daemon.runs[run]["status"])

        back = self.terminal()
        back.wait_for("already active: joining it")
        back.wait_for("The atlas")
        daemon.settle(run)
        back.wait_for("Settled elsewhere")
        daemon.end(run, "failed", error={"code": "nothing_drawn", "message": "nothing could be drawn: the atlas: no reply"})
        back.wait_for("Extract failed: nothing could be drawn: the atlas: no reply.")
        back.wait_for("forma: extract failed (exit code 1)")
        self.assertEqual(1, back.exit())
        self.assertEqual(1, len(daemon.asked("run.start_bundle")))
        self.assertEqual([], daemon.asked("centurion.gate.answer"))

    def test_an_answer_to_a_prompt_that_is_settled_is_not_used(self):
        daemon = self.serve()
        screen = self.terminal()
        run = self.started()
        daemon.ask(run, "gate-1", "The atlas: + orders (system)")
        screen.wait_for("The atlas")
        screen.pause()
        screen.send("a")
        screen.send("\r")
        with daemon.lock:  # answered elsewhere, with no event yet
            daemon.runs[run]["gates"] = []
        screen.send("y")
        screen.wait_for("Settled")
        screen.send("q")
        self.assertEqual(0, screen.exit())
        self.assertEqual({}, daemon.answers)

    def test_a_directory_no_project_claims_is_asked_about_as_forma_dot_asks(self):
        self.serve()
        other = self.tmp / "code" / "other"
        other.mkdir()
        self.demo.git(other, "init", "-q")
        ran = self.forma(cwd=other)
        self.assertEqual(1, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("no project claims this repository", ran.stderr)
        self.assertEqual({}, self.daemon.runs)


class EndToEnd(WithCenturion):
    """The whole workflow on the Centurion that CENTURION names, with the stand-in model, driven by forma extract alone."""
    record = record

    def setUp(self):
        if not os.environ.get("CENTURION"):
            self.skipTest("set CENTURION to a centurion program to run extract end to end")
        super().setUp()
        self.tmp = Path(tempfile.mkdtemp(prefix="fx-", dir="/tmp")).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)
        listed = subprocess.run([self.program, "workflow", "list", "--help"], env=offline.offline_env(self.tmp, record.FAKE),
                                capture_output=True, text=True, timeout=60)
        if listed.returncode:
            self.skipTest("the Centurion at %s loads no workflow folder" % self.program)
        self.demo = record.Demo(self.tmp, offline.offline_env(self.tmp, record.FAKE))
        fake = str(self.stand_in())
        self.database = self.tmp / "c.db"
        # The run commits as the person does, so it has no fixed date.
        self.env = {k: v for k, v in self.demo.env.items() if not k.endswith("_DATE")}
        self.env.update(CENTURION=self.program, CENTURION_DATABASE=str(self.database), CENTURION_CLAUDE=fake, CENTURION_CODEX=fake)
        as_a_person(self.env)
        folder = json.loads(self.demo.run("workflows", "--json"))
        config = Path(self.env["CENTURION_HOME"])
        config.mkdir(parents=True, exist_ok=True)
        (config / "config.toml").write_text('[workflow_folder."forma"]\npath = %s\n' % json.dumps(folder["path"])
                                            + granted(self.program, self.env, folder["path"], self.tmp, self.demo.forma))
        # The daemon that forma starts for this database is this test's to stop.
        self.addCleanup(subprocess.run, [self.program, "--database", str(self.database), "serve", "stop"], env=self.env,
                        capture_output=True, timeout=60)

    def terminal(self, *args):
        screen = Terminal([self.demo.forma, "extract", *args], self.demo.repositories["orders"], self.env)
        self.addCleanup(screen.close)
        return screen

    def names(self):
        return {m["name"] for m in tools.manifests(str(self.demo.folder)).values() if m["kind"] != "proposal"}

    def test_accept_correct_reject_stop_and_continue(self):
        before = tree(self.demo.folder)
        screen = self.terminal()
        screen.wait_for("To read: 7 files")
        screen.approve()
        screen.wait_for("+ till (system)")
        self.assertEqual(before, tree(self.demo.folder), "written before an approval")
        screen.reject("Call the till the register.")
        screen.wait_for("+ register (system)")
        screen.approve()
        screen.wait_for("Which systems should be drawn further?")
        screen.send("q")  # a free text prompt takes it as text
        screen.send("\x03")
        screen.wait_for("Extract goes on.")
        self.assertEqual(0, screen.exit())

        screen = self.terminal()
        screen.wait_for("already active: joining it")
        screen.wait_for("Which systems should be drawn further?")
        screen.answer("orders")
        screen.wait_for("+ store (library)")
        screen.approve()
        screen.wait_for("+ take-an-order (feature, product)")
        screen.send("\x03")
        self.assertEqual(0, screen.exit())
        stopped = subprocess.run([self.demo.forma, "extract", "--stop", "demo"], env=self.env, capture_output=True, text=True,
                                 cwd=self.tmp, timeout=60)
        self.assertEqual(0, stopped.returncode, stopped.stderr)
        accepted = tree(self.demo.folder)

        screen = self.terminal("--depth", "features")
        screen.wait_for("The graph has 2 systems already")
        screen.approve()
        screen.wait_for("Which systems should be drawn further?")
        screen.answer("orders")
        screen.wait_for("+ take-an-order (feature, product)")
        screen.reject("drop")
        screen.wait_for("Extract is done.")
        screen.wait_for("Left out by you: features of orders")
        screen.wait_for("Cost:")
        self.assertEqual(0, screen.exit())
        self.assertLessEqual({"orders", "register", "store", "ordersd"}, self.names())
        self.assertFalse({"till", "take-an-order"} & self.names())
        now = tree(self.demo.folder)
        self.assertEqual(accepted, {path: now[path] for path in accepted}, "a node of the stopped run was rewritten")
        self.assertEqual("", self.demo.git(self.demo.folder, "status", "--porcelain"))
        self.assertEqual(PERSON, self.demo.git(self.demo.folder, "log", "-1", "--format=%an <%ae>").strip())
        for folder in self.demo.repositories.values():
            self.assertEqual("", self.demo.git(folder, "status", "--porcelain", "--ignored"), "written into " + str(folder))


if __name__ == "__main__":
    unittest.main()
