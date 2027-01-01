"""forma queue and forma intake, which start the queue and intake workflows of
the folder Forma writes, and the skill text those read, against a stand-in
Centurion (standin_centurion.py). No Centurion is needed and no model is called.
"""
import hashlib
import json
import re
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

from loop_runs import ROOT, WithCenturion, record_of  # noqa: E402
from evals import tools  # noqa: E402
import offline  # noqa: E402
import standin_centurion as standin  # noqa: E402
from terminal import Terminal  # noqa: E402

record = record_of("extract")
queue = record_of("queue")
# What Centurion says when a run waits for folders or programs that are not listed yet.
NOT_HELD = "does not stop a program from reading or changing files elsewhere"
PLUGIN = ROOT / "plugins/forma"


class Project(unittest.TestCase):
    """The Forma project "demo", with a graph, in a Forma home of its own."""

    def setUp(self):
        # A short path: a socket's is limited to about 100 bytes.
        self.tmp = Path(tempfile.mkdtemp(prefix="lc-", dir="/tmp")).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)
        self.demo = record.Demo(self.tmp, offline.offline_env(self.tmp, record.FAKE))
        self.bin = self.tmp / "bin"
        self.folder = self.demo.home.resolve() / "workflows"
        self.program = os.path.realpath(self.demo.forma)
        standin.programs(self.bin, str(self.folder))
        self.database = self.tmp / "c.db"
        self.env = dict(self.demo.env, CENTURION=str(self.bin / "centurion"), CENTURION_DATABASE=str(self.database))
        # A graph beside its code, which is no project folder.
        self.beside = self.tmp / "beside"
        shutil.copytree(self.demo.folder / "graph", self.beside / "graph")
        self.daemon = None

    def serve(self):
        self.daemon = standin.Daemon(self.database)
        self.addCleanup(self.daemon.stop)
        return self.daemon

    def forma(self, *args, cwd=None):
        """Without a terminal."""
        return subprocess.run([self.demo.forma, *args], cwd=cwd or self.demo.repositories["orders"], env=self.env,
                              stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=60)

    def start(self, *args, cwd=None):
        """Run a command until its run asks something, and give the run, its input and what was printed."""
        before = set(self.daemon.runs)
        running = subprocess.Popen([self.demo.forma, *args], cwd=cwd or self.demo.repositories["orders"], env=self.env,
                                   stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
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
        given = self.daemon.runs[run]["input"]
        return run, json.loads(given) if isinstance(given, str) else given, out


class Start(Project):
    def test_queue_starts_one_registration_for_whichever_project(self):
        daemon = self.serve()
        _, mine, out = self.start("queue")
        # A project folder, where a move is a commit: the run is given the name and the email.
        who, = json.loads(mine.pop("git")).items()
        self.assertEqual(str(self.demo.folder), who[0])
        self.assertEqual({"project": str(self.demo.folder), "forma": self.program}, mine)
        self.assertIn("Queue waits for your answer.", out)
        _, other, _ = self.start("queue", "--project", str(self.beside))
        self.assertEqual({"project": str(self.beside), "forma": self.program}, other)
        started = daemon.asked("run.start_bundle")
        self.assertEqual(["forma/queue"] * 2, [s["bundle"] for s in started])
        self.assertEqual(1, len({s["version"] for s in started}), "one registration serves both")
        installed = [c for c in (self.bin / "commands").read_text().splitlines() if '"install"' in c]
        self.assertIn('["workflow", "install", "forma/queue", "forma/queue-brief", "forma/queue-group"]', installed)

    def test_intake_without_an_item_starts_the_loop_with_the_name_and_email(self):
        daemon = self.serve()
        _, given, _ = self.start("intake")
        who, = json.loads(given.pop("git")).items()
        self.assertEqual(str(self.demo.folder), who[0])
        self.assertEqual({"Demo", "demo@example.test"}, set(who[1].values()), "the name and the email, and nothing else")
        self.assertEqual({"project": str(self.demo.folder), "forma": self.program, "options": {"max_cost_usd": 10}}, given)
        self.assertEqual("forma/intake", daemon.asked("run.start_bundle")[0]["bundle"])
        _, beside, _ = self.start("intake", "--max-cost", "3", cwd=self.beside)
        self.assertEqual({"project": str(self.beside), "forma": self.program, "options": {"max_cost_usd": 3}}, beside)

    def test_the_project_is_named_by_name_id_or_folder(self):
        self.serve()
        for named in ("demo", self.demo.id, str(self.demo.folder)):
            with self.subTest(named):
                run, given, _ = self.start("queue", "--project", named, cwd=self.tmp)
                self.assertEqual(str(self.demo.folder), given["project"])
                self.daemon.end(run, "completed", result={})

    def test_an_active_run_of_the_project_is_joined_and_stopped_and_no_others(self):
        daemon = self.serve()
        mine, _, _ = self.start("queue")
        other, _, _ = self.start("queue", "--project", str(self.beside))
        again = self.forma("queue", "--project", "demo")
        self.assertEqual(4, again.returncode, again.stdout + again.stderr)
        self.assertIn("A queue of %s is already active: joining it." % "demo", again.stdout)
        self.assertEqual(2, len(daemon.asked("run.start_bundle")))
        stopped = self.forma("queue", "--stop")
        self.assertEqual(0, stopped.returncode, stopped.stderr)
        self.assertEqual("cancelled", daemon.runs[mine]["status"])
        self.assertEqual("waiting_user", daemon.runs[other]["status"])

    def test_one_folder_named_another_way_is_the_same_run(self):
        daemon = self.serve()
        link = self.tmp / "link"
        link.symlink_to(self.beside)
        for command in ("queue", "intake"):
            for spelled in (str(self.beside) + "/", str(link), str(link) + "/"):
                with self.subTest("%s %s" % (command, spelled)):
                    # Named so to forma: the run is told, and granted, the folder's real path.
                    run, given, _ = self.start(command, "--project", spelled)
                    self.assertEqual(str(self.beside), given["project"])
                    daemon.end(run, "completed", result={})
                    # A run that was started by hand, with the folder written so.
                    run, given, _ = self.start(command, "--project", str(self.beside))
                    daemon.runs[run]["input"] = dict(given, project=spelled)
                    before = len(daemon.runs)
                    again = self.forma(command, "--project", str(self.beside))
                    self.assertIn("is already active: joining it.", again.stdout, again.stderr)
                    self.assertEqual(before, len(daemon.runs))
                    stopped = self.forma(command, "--stop", "--project", str(self.beside))
                    self.assertEqual("cancelled", daemon.runs[run]["status"], stopped.stderr)

    def test_on_a_disk_that_ignores_case_another_case_is_the_same_run(self):
        other = self.tmp / "BESIDE"
        if not other.exists():
            self.skipTest("this disk tells the cases apart")
        daemon = self.serve()
        run, _, _ = self.start("queue", "--project", str(self.beside))
        again = self.forma("queue", "--project", str(other))
        self.assertIn("is already active: joining it.", again.stdout, again.stderr)
        self.assertEqual([run], list(daemon.runs))

    def test_the_hint_to_start_over_names_the_project_it_would_stop(self):
        self.serve()
        self.start("intake", "--project", str(self.beside))
        for named in (str(self.beside), "demo"):
            with self.subTest(named):
                if named == "demo":
                    self.start("intake", "--project", "demo")
                again = self.forma("intake", "--project", named, "--max-cost", "3")
                self.assertEqual(4, again.returncode, again.stdout + again.stderr)
                back = "forma intake --project %s" % named
                self.assertIn("To start over: %s --stop, then %s.\n" % (back, back), again.stdout)

    def test_a_printed_command_quotes_the_folder_it_names(self):
        self.serve()
        for name in ("d$(touch${IFS}pwn);e", "it's here", "-x y"):
            with self.subTest(name):
                odd = self.tmp / name
                shutil.copytree(self.beside, odd)
                self.start("intake", "--project", str(odd))
                again = self.forma("intake", "--project", str(odd), "--max-cost", "3")
                printed = again.stdout.split("To start over: ")[1].splitlines()[0]
                stop = printed.split(", then ")[0]
                # What a shell reads of the line: the folder as one word, and nothing run.
                words = subprocess.run(["sh", "-c", "forma() { printf '%s\\0' \"$@\"; }; " + stop], cwd=self.tmp,
                                       capture_output=True, text=True, timeout=60)
                self.assertEqual(["intake", "--project", str(odd), "--stop", ""], words.stdout.split("\0"), stop)
                self.assertFalse((self.tmp / "pwn").exists())

    def test_an_active_run_of_an_earlier_install_is_named_at_the_start(self):
        daemon = self.serve()
        daemon.earlier("forma-queue", str(self.demo.folder), "old-mine")
        daemon.earlier("forma-queue", str(self.beside), "old-theirs")
        daemon.earlier("forma-intake", str(self.demo.folder), "old-intake")
        _, _, out = self.start("queue")
        self.assertIn("An earlier install's queue of demo is still active (run old-mine)", out)
        self.assertIn("centurion run cancel old-mine", out)
        self.assertNotIn("old-theirs", out)
        self.assertNotIn("old-intake", out)

    def at_the_question(self):
        daemon = self.serve()
        daemon.earlier("forma-queue", str(self.demo.folder), "old-mine")
        screen = Terminal([self.demo.forma, "queue"], self.demo.repositories["orders"], self.env)
        self.addCleanup(screen.close)
        screen.wait_for("An earlier install's queue of demo is still active (run old-mine)")
        screen.wait_for("Start a new run? [Enter starts it, n does not]")
        self.assertEqual([], daemon.asked("run.start_bundle"), "started before the answer")
        return daemon, screen

    def test_at_a_terminal_an_earlier_installs_run_is_asked_about_before_the_start(self):
        daemon, screen = self.at_the_question()
        # The question holds nothing that another command waits for.
        self.start("queue", "--project", str(self.beside))
        screen.send("\r")
        deadline = time.monotonic() + 30
        while len(daemon.asked("run.start_bundle")) < 2 and time.monotonic() < deadline:
            screen.pause(0.1)
        self.assertEqual(2, len(daemon.asked("run.start_bundle")))
        screen.send("\x03")
        self.assertEqual(0, screen.exit())

    def test_at_the_question_no_starts_nothing(self):
        for keys in ("n\r", "no\r", "q\r", "\x04", "\x03"):
            with self.subTest(repr(keys)):
                self.setUp()
                daemon, screen = self.at_the_question()
                if keys == "\x03":
                    # This terminal controls no process group, so the signal Ctrl-C makes is sent to the program.
                    screen.process.send_signal(signal.SIGINT)
                else:
                    screen.send(keys)
                screen.wait_for("nothing was started")
                self.assertEqual(1, screen.exit())
                self.assertEqual([], daemon.asked("run.start_bundle"))

    def test_a_daemon_slow_to_say_what_is_installed_for_an_earlier_run_does_not_hold_the_start(self):
        daemon = self.serve()
        daemon.earlier("forma-queue", str(self.demo.folder), "old-mine")
        daemon.silent.add("bundle.get")
        began = time.monotonic()
        _, _, out = self.start("queue")
        self.assertLess(time.monotonic() - began, 12)
        self.assertNotIn("earlier install", out)

    def test_start_input_takes_its_argument_as_a_folder(self):
        # A folder with the name of a project is the folder, as --start-input [dir] says.
        other = self.tmp / "demo"
        shutil.copytree(self.beside, other)
        ran = self.forma("intake", "--start-input", "demo", cwd=self.tmp)
        self.assertEqual(0, ran.returncode, ran.stderr)
        self.assertEqual(str(other), json.loads(ran.stdout)["project"])
        named = self.forma("intake", "--start-input", "--project", "demo", cwd=self.tmp)
        self.assertEqual(str(self.demo.folder), json.loads(named.stdout)["project"], named.stderr)
        refused = self.forma("intake", "--start-input", "demo")
        self.assertEqual(1, refused.returncode, refused.stdout)
        self.assertIn("--project", refused.stderr)

    def test_start_input_prints_what_a_run_started_by_hand_needs(self):
        for folder, extra in ((self.demo.folder, {"git"}), (self.beside, set())):
            ran = self.forma("intake", "--start-input", str(folder))
            self.assertEqual(0, ran.returncode, ran.stderr)
            given = json.loads(ran.stdout)
            self.assertEqual({"project", "forma"} | extra, set(given))
            self.assertEqual(str(folder), given["project"])

    def test_a_folder_with_no_graph_is_refused(self):
        self.serve()
        for args in (("queue",), ("intake", "--project", str(self.tmp / "code"))):
            ran = self.forma(*args, cwd=self.tmp)
            self.assertEqual(1, ran.returncode, ran.stdout + ran.stderr)
            self.assertIn("--project", ran.stderr)
        self.assertEqual({}, self.daemon.runs)

    def test_a_centurion_without_the_list_of_folders_is_too_old(self):
        standin.programs(self.bin, str(self.folder), no_list=True)
        for command in ("queue", "intake"):
            ran = self.forma(command)
            self.assertEqual(3, ran.returncode, ran.stdout + ran.stderr)
            self.assertIn("needs a Centurion newer than 0.4.0", ran.stderr)
        self.assertNotIn('"install"', (self.bin / "commands").read_text())

    def test_a_limit_outside_its_bounds_is_refused(self):
        for value in ("0.01", "51"):
            ran = self.forma("intake", "--max-cost", value)
            self.assertEqual(2, ran.returncode, ran.stdout + ran.stderr)
            self.assertIn("--max-cost is from 0.05 to 50", ran.stderr)

    def test_workflows_as_json_gives_the_hash_of_every_file_of_each_workflow(self):
        written = json.loads(self.forma("workflows", "--json").stdout)
        for workflow in written["workflows"]:
            folder = Path(written["path"]) / workflow["name"].split("/")[1]
            self.assertEqual([{"path": p.name, "sha256": hashlib.sha256(p.read_bytes()).hexdigest()}
                              for p in sorted(folder.iterdir())], workflow["files"])

    def test_the_launcher_that_started_forma_is_the_program_a_run_is_granted(self):
        launcher = self.tmp / "bin" / "forma"
        launcher.write_text('#!/bin/sh\nexec "%s" "$@"\n' % self.demo.forma)
        launcher.chmod(0o755)
        self.env["FORMA_LAUNCHER"] = str(launcher)
        written = self.forma("workflows", "--json")
        self.assertEqual(0, written.returncode, written.stderr)
        self.assertIn(str(launcher), (self.folder / "extract/bundle.json").read_text())
        self.assertNotIn(self.demo.forma, (self.folder / "extract/bundle.json").read_text())
        self.serve()
        _, given, _ = self.start("queue")
        self.assertEqual(str(launcher), given["forma"])
        # After an update, another program behind the same launcher: the same versions, so nothing new is asked.
        updated = self.tmp / "updated-forma"
        shutil.copy2(self.demo.forma, updated)
        after = subprocess.run([updated, "workflows", "--json"], env=self.env, capture_output=True, text=True, timeout=60)
        self.assertEqual(json.loads(written.stdout), json.loads(after.stdout))

    def test_a_launcher_that_is_not_forma_is_not_what_a_run_is_granted(self):
        other = self.tmp / "other-program" / "forma"
        other.parent.mkdir()
        other.symlink_to("/bin/echo")
        self.env["FORMA_LAUNCHER"] = str(other)
        self.serve()
        _, given, _ = self.start("queue")
        self.assertEqual(self.program, given["forma"])


def turn(outcome, reason=None):
    return {"outcome": outcome, **({"reason": reason} if reason else {})}


class ModelFailed(Project):
    """What a command says, and how it ends, when its run tells of a model turn that gave nothing."""

    def shown(self, command, result, cost_line, code=1):
        self.serve()
        self.daemon.runs["r"] = {"bundle": command, "input": {}, "status": "running", "gates": [], "events": [],
                                 "result": None, "error": None, "step": None}
        self.daemon.end("r", "completed", result=result)
        ran = self.forma(*command.split("/"), "--run", "r")
        self.assertEqual(code, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn(cost_line, ran.stdout)
        return ran

    def intake_result(self, **more):
        return {"change_sets": [], "not_committed": [], "left": [], "waiting": [], "cost_usd": 3, "max_cost_usd": 3, **more}

    def test_an_intake_whose_host_failed_says_why_what_next_and_that_the_cost_is_unknown(self):
        ran = self.shown("intake", self.intake_result(unknown_usd=3, model_failed=turn("invalid_output", "invalid_stdout")),
                         "Cost: unknown, at most 3.00 USD of at most 3.00.")
        self.assertIn("Intake ended, and a model turn failed.", ran.stdout)
        self.assertNotIn("Intake is done", ran.stdout)
        self.assertIn("forma: intake failed: the model's program ended with an error, and nothing usable came back.", ran.stderr)
        self.assertIn("Check that Claude Code is signed in and answers, then run the command again.", ran.stderr)

    def test_what_was_reported_is_told_beside_what_was_not(self):
        self.shown("intake", self.intake_result(cost_usd=2.5, unknown_usd=2, model_failed=turn("backend_unavailable",
                   "claude_not_found")), "Cost: unknown: 0.50 USD was reported, at most 2.50 USD in all of at most 3.00.")

    def test_an_unknown_cost_is_said_to_be_when_no_turn_failed(self):
        ran = self.shown("intake", self.intake_result(unknown_usd=1), "Cost: unknown: 2.00 USD was reported", code=0)
        self.assertEqual("", ran.stderr)

    def test_each_reason_is_told(self):
        for number, (outcome, reason, says) in enumerate((
                ("vendor_failed", "nonzero_exit", "the model's program ended with an error"),
                ("backend_unavailable", "claude_not_found", "the model's program could not be started"),
                ("deadline_exceeded", None, "the model did not answer in time"),
                ("rate_limited", None, "rate limit"),
                ("invalid_output", "schema_unmet", "the model's replies could not be used"),
                ("completed", None, "the model's replies could not be used"),
                ("lost", None, "the turn was lost"))):
            with self.subTest(outcome):
                self.setUp()
                ran = self.shown("intake", self.intake_result(model_failed=turn(outcome, reason)), "Cost: 3.00 USD")
                self.assertIn(says, ran.stderr)
                # Signing in is advised only where the program itself failed: a model that answered is signed in.
                advised = "signed in" in ran.stderr
                self.assertEqual(outcome in ("vendor_failed", "backend_unavailable"), advised, ran.stderr)
                self.assertIn("run the command again." if advised else "Run the command again.", ran.stderr)

    def test_repair_catch_up_and_onboarding_say_the_same(self):
        for command in ("repair", "catch-up", "project/onboard"):
            with self.subTest(command):
                self.setUp()
                result = {"result": {"summary": "Nothing was changed.", "cost_usd": 2, "unknown_usd": 2,
                                     "model_failed": turn("invalid_output", "invalid_stdout")}, "logs": []}
                ran = self.shown(command, result, "Cost: unknown, at most 2.00 USD.")
                self.assertIn("failed: the model's program ended with an error", ran.stderr)

    def test_a_result_of_an_earlier_version_reads_as_before(self):
        ran = self.shown("intake", self.intake_result(), "Cost: 3.00 USD of at most 3.00.", code=0)
        self.assertIn("Intake is done.", ran.stdout)

    def test_an_intake_says_one_command_to_go_on_which_keeps_the_limit(self):
        ran = self.shown("intake", self.intake_result(cost_usd=2, unknown_usd=2, max_cost_usd=5,
                                                      project=str(self.demo.folder), model_failed=turn("lost")),
                         "Cost: unknown, at most 2.00 USD of at most 5.00.")
        self.assertIn("forma: intake failed: the turn was lost", ran.stderr)
        self.assertIn("To go on: forma intake --project demo --max-cost 3.00\n", ran.stderr)
        self.assertNotIn("the command again", ran.stderr)

    def test_a_limit_that_is_used_up_is_said_to_be(self):
        ran = self.shown("intake", self.intake_result(unknown_usd=3, project=str(self.demo.folder),
                                                      model_failed=turn("lost")), "at most 3.00 USD")
        self.assertIn("The limit of 3.00 USD is used up. To go on with a new one: "
                      "forma intake --project demo --max-cost 3.00\n", ran.stderr)

    def test_a_started_intake_ends_with_1_and_project_start_says_how_to_go_on(self):
        daemon = self.serve()
        running = subprocess.Popen([self.demo.forma, "project", "start", "a till"], cwd=self.desk(), env=self.env,
                                   stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        self.addCleanup(running.kill)
        deadline = time.monotonic() + 30
        while not daemon.runs and running.poll() is None and time.monotonic() < deadline:
            time.sleep(0.05)
        run, = daemon.runs
        made = next(p for p in (self.tmp / "forma-home/projects").iterdir() if p.name == "desk")
        daemon.end(run, "completed", result=self.intake_result(
            cost_usd=2, unknown_usd=2, max_cost_usd=10, project=str(made),
            model_failed=turn("invalid_output", "invalid_stdout")))
        out, errors = running.communicate(timeout=60)
        self.assertEqual(1, running.returncode, out + errors)
        self.assertIn("forma: intake failed: the model's program ended with an error", errors)
        # Both lines name the one command, with what is left of the limit.
        command = "forma intake --project desk --max-cost 8.00\n"
        self.assertEqual(2, errors.count(command), errors)
        self.assertNotIn("run the command again", errors)

    def desk(self):
        folder = self.tmp / "desk"
        folder.mkdir()
        return folder

    def test_the_commands_named_are_ones_that_run_here(self):
        # What installed Forma keeps a launcher that is not on PATH, and its Centurion is not there either.
        launcher = self.tmp / "install" / "forma"
        launcher.parent.mkdir()
        launcher.write_text('#!/bin/sh\nexec "%s" "$@"\n' % self.demo.forma)
        launcher.chmod(0o755)
        self.env["FORMA_LAUNCHER"] = str(launcher)
        daemon = self.serve()
        daemon.earlier("forma-queue", str(self.demo.folder), "old-mine")
        _, _, out = self.start("queue")
        self.assertIn("In a terminal, run: %s queue --run " % launcher, out)
        self.assertIn("%s run cancel old-mine" % (self.bin / "centurion"), out)
        # On PATH, the short names are the ones that run.
        self.env["PATH"] = os.pathsep.join([str(launcher.parent), str(self.bin), self.env["PATH"]])
        again = self.forma("queue")
        self.assertIn("In a terminal, run: forma queue --run ", again.stdout, again.stderr)
        self.env["CENTURION"] = str(self.tmp / "none")
        self.env["PATH"] = self.env["PATH"].replace(str(launcher.parent) + os.pathsep, "")
        self.assertIn("then run %s queue again" % launcher, self.forma("queue").stderr)


class AfterIntake(Project):
    """What comes next is told when an intake ends."""

    def ended(self, folder, **more):
        if not getattr(self, "daemon", None):
            self.serve()
        self.daemon.runs["r"] = {"bundle": "intake", "input": {}, "status": "running", "gates": [], "events": [],
                                 "result": None, "error": None, "step": None}
        self.daemon.end("r", "completed", result={"change_sets": [], "not_committed": [], "left": [], "waiting": [],
                                                  "cost_usd": 0.1, "max_cost_usd": 3, "project": str(folder), **more})
        ran = self.forma("intake", "--run", "r", cwd=self.tmp)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        return ran.stdout

    def test_a_move_that_was_refused_is_named_with_the_command_that_keeps_the_answer(self):
        self.serve()
        self.daemon.runs["r"] = {"bundle": "queue", "input": {}, "status": "running", "gates": [], "events": [],
                                 "result": None, "error": None, "step": None}
        folder = str(self.demo.folder)
        self.daemon.end("r", "completed", result={
            "moved": [], "left": [], "changed": [], "waiting": [], "oversized": [], "not_committed": [],
            "specs_left": [], "project": folder, "failed": [
                {"id": "Q-1", "error": "a merge is in progress", "status": "answered", "choice": "a year's worth",
                 "hash": "abc123"}]})
        ran = self.forma("queue", "--run", "r", cwd=self.tmp)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("forma record --commit --if-hash abc123 --answer 'a year'\\''s worth' %s Q-1 answered" % folder,
                      ran.stdout)

    def open_questions(self, folder):
        return sum(m["kind"] == "question" and m.get("status") == "open" for m in tools.manifests(str(folder)).values())

    def ask(self, folder):
        product = next(i for i, m in tools.manifests(str(folder)).items() if m["kind"] == "product")
        question = self.tmp / "question.json"
        question.write_text(json.dumps({"name": "one-more", "about": [product],
                                        "options": ["Yes.", "No."], "undo": "cheap", "text": "Is it so?"}))
        self.demo.run("ask", str(folder), str(question))

    def test_the_open_questions_and_where_the_design_is(self):
        folder = self.demo.folder
        said = self.ended(folder)
        count = self.open_questions(folder)
        if count == 0:
            self.ask(folder)
            count, said = 1, self.ended(folder)
        self.assertIn("%d open question%s in the design. To answer %s: forma queue --project demo\n" %
                      ((count, "", "it") if count == 1 else (count, "s", "them")), said)
        self.assertIn("The design: forma project open demo, or the folder %s\n" % (folder / "graph"), said)

    def test_what_keeps_the_design_from_being_green_is_said_with_the_command_that_closes_it(self):
        folder = self.demo.folder
        product = next(i for i, m in tools.manifests(str(folder)).items() if m["kind"] == "product")
        self.bare_library(folder, product)
        said = self.ended(folder)
        self.assertIn("Specs that are missing or stale. To write them: forma spec --commit %s\n" % folder, said)
        self.assertIn("To list them: forma green %s\n" % folder, said)
        self.assertIn("forma:gap-check", said)
        self.assertNotIn("The design is green", said)
        self.demo.run("spec", str(folder))
        self.assertNotIn("forma spec", self.ended(folder))

    def bare_library(self, folder, product):
        """A library with nothing to check it, the gap no-evals, and with no spec written."""
        system, library = "SYS-01a27f60-0000-7000-8000-0000000000f1", "LIB-01a27f60-0000-7000-8000-0000000000f2"
        for ident, kind, name, parent in ((system, "system", "bare", product), (library, "library", "part", system)):
            (folder / "graph" / ident).mkdir()
            (folder / "graph" / ident / "node.json").write_text(json.dumps(
                {"forma": "node", "version": 1, "id": ident, "kind": kind, "name": name, "parent": parent, "files": []}))

    def test_the_parts_with_no_check_are_named(self):
        folder = self.demo.folder
        product = next(i for i, m in tools.manifests(str(folder)).items() if m["kind"] == "product")
        self.bare_library(folder, product)
        said = self.ended(folder)
        line, = [line for line in said.split("\n") if line.strip().startswith("Parts with no check:")]
        for words in ("bare", "bare.part", "forma:gap-check"):
            self.assertIn(words, line)

    def test_a_spec_a_person_wrote_is_named(self):
        folder = self.demo.folder
        mine = folder / "generated/specs/my-notes.md"
        mine.parent.mkdir(parents=True, exist_ok=True)
        mine.write_text("my notes\n")
        said = self.ended(folder, specs_left=["generated/specs/my-notes.md"])
        self.assertIn("generated/specs/my-notes.md", said)
        # No command that is named writes over or removes the file: the person moves it first.
        self.assertIn("Move it out of generated/specs to keep it; then forma spec --commit %s writes what is "
                      "missing.\n" % folder, said)
        self.assertNotIn("writes over", said)
        for command in re.findall(r"forma spec [^\n]*?%s" % re.escape(str(folder)), said):
            self.assertIn("--commit", command)

    def test_queue_ends_with_the_same_and_says_that_an_answer_binds_no_build(self):
        self.serve()
        folder = self.demo.folder
        self.daemon.runs["q"] = {"bundle": "queue", "input": {}, "status": "running", "gates": [], "events": [],
                                 "result": None, "error": None, "step": None}
        self.daemon.end("q", "completed", result={
            "moved": [{"id": "Q-1", "status": "answered"}], "left": [], "changed": [], "failed": [], "waiting": [],
            "oversized": [], "not_committed": ["x is answered and may not be committed: why"], "specs_left": [],
            "project": str(folder)})
        ran = self.forma("queue", "--run", "q", cwd=self.tmp)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("NOT COMMITTED: x is answered", ran.stdout)
        self.assertIn("only a decision binds what is built; the forma:steer skill writes one.", ran.stdout)
        self.assertIn("The design: forma project open demo", ran.stdout)

    def test_a_graph_beside_code_is_named_by_its_folder(self):
        said = self.ended(self.beside)
        if self.open_questions(self.beside):
            self.assertIn("forma queue --project %s\n" % self.beside, said)
        self.assertIn("The design: the folder %s\n" % (self.beside / "graph"), said)
        self.assertNotIn("forma project open", said)


class Skill(Project):
    def test_skill_show_prints_the_plugins_own_bytes(self):
        for args, path in ((("queue",), "skills/queue/SKILL.md"), (("queue", "questions.json"), "skills/queue/questions.json"),
                           (("steer",), "skills/steer/SKILL.md"), (("author",), "skills/author/SKILL.md"),
                           (("steer", "references/graph-format.md"), "references/graph-format.md")):
            with self.subTest(args):
                want = (PLUGIN / path).read_bytes()
                ran = subprocess.run([self.demo.forma, "skill", "show", *args], env=self.env, capture_output=True, timeout=60)
                self.assertEqual((0, want), (ran.returncode, ran.stdout), ran.stderr)
                ran = self.forma("skill", "show", "--json", *args)
                self.assertEqual({"content": want.decode(), "sha256": hashlib.sha256(want).hexdigest()},
                                 json.loads(ran.stdout))

    def test_it_gives_no_other_file(self):
        for args in (("nobody",), ("queue", "nothing.md"), ("queue", "../steer/SKILL.md"), ("queue", "/etc/hosts"),
                     ("..",), ("queue", "references/../plugin.json"), ("queue", "../../plugin.json")):
            with self.subTest(args):
                ran = self.forma("skill", "show", *args)
                self.assertNotEqual(0, ran.returncode)
                self.assertEqual("", ran.stdout)


class FirstStart(WithCenturion):
    """The whole of a first and a second start on the Centurion that CENTURION names, with its list of the folders and
    programs a run may be granted and the stand-in model."""
    record = queue

    def setUp(self):
        if not os.environ.get("CENTURION"):
            self.skipTest("set CENTURION to a centurion program to run queue end to end")
        super().setUp()
        self.tmp = Path(tempfile.mkdtemp(prefix="lf-", dir="/tmp")).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)
        env = offline.offline_env(self.tmp, queue.FAKE)
        listed = subprocess.run([self.program, "grant", "list", "--help"], env=env, capture_output=True, text=True, timeout=60)
        if listed.returncode or "grant list" not in listed.stdout:
            self.skipTest("the Centurion at %s has no list of what a run may be granted" % self.program)
        self.demo = record.Demo(self.tmp, env)
        fake = str(self.stand_in())
        self.database = self.tmp / "c.db"
        self.env = dict(self.demo.env, CENTURION=self.program, CENTURION_DATABASE=str(self.database), CENTURION_CLAUDE=fake,
                        CENTURION_CODEX=fake)
        self.graphs = [self.tmp / name for name in ("one", "two")]
        for graph in self.graphs:
            shutil.copytree(queue.PROPOSALS / "graph", graph / "graph")
        written = json.loads(self.demo.run("workflows", "--json"))
        self.config = Path(self.env["CENTURION_HOME"]) / "config.toml"
        self.config.parent.mkdir(parents=True, exist_ok=True)
        # Only the folder of workflows is listed, so the first start of each project asks.
        self.config.write_text('[workflow_folder."forma"]\npath = %s\n' % json.dumps(written["path"]))
        # The daemon that forma starts for this database is this test's to stop.
        self.addCleanup(subprocess.run, [self.program, "--database", str(self.database), "serve", "stop"], env=self.env,
                        capture_output=True, timeout=60)

    def queue(self, graph):
        screen = Terminal([self.demo.forma, "queue", "--project", str(graph)], self.tmp, self.env)
        self.addCleanup(screen.close)
        return screen

    def at_the_gate_then_stopped(self, screen, graph):
        screen.wait_for("Approving takes the recommended option")
        screen.send("\x03")
        screen.wait_for("Queue goes on.")
        self.assertEqual(0, screen.exit())
        stopped = subprocess.run([self.demo.forma, "queue", "--stop", "--project", str(graph)], env=self.env, cwd=self.tmp,
                                 capture_output=True, text=True, timeout=60)
        self.assertEqual(0, stopped.returncode, stopped.stderr)

    def test_the_first_start_of_a_project_asks_and_no_later_one_does(self):
        one, two = self.graphs
        program = os.path.realpath(self.demo.forma)
        for graph in (one, two):
            screen = self.queue(graph)
            screen.wait_for(NOT_HELD)
            self.assertIn(str(graph), screen.text)
            # The question says which workflow asks.
            self.assertRegex(screen.text, r"forma/queue@\d+")
            screen.approve()
            self.at_the_gate_then_stopped(screen, graph)
        listed = self.config.read_text()
        for path in (one, two, program):
            self.assertEqual(1, listed.count('path = "%s"' % path), listed)
        screen = self.queue(one)
        self.at_the_gate_then_stopped(screen, one)
        self.assertNotIn("reading or changing files elsewhere", screen.text)


if __name__ == "__main__":
    unittest.main()
