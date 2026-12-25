"""The terminal screen of forma . as a person has it, in a pseudo-terminal, with
its handovers to the web viewer, extract and build, and the plain overview
without a terminal. Centurion is the stand-in and the browser a program of the
test's own: no model is called and no browser is opened.
"""
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import tempfile
import time
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

from loop_runs import record_of  # noqa: E402
import offline  # noqa: E402
import standin_centurion as standin  # noqa: E402
from terminal import Terminal  # noqa: E402

record = record_of("extract")


class Screen(unittest.TestCase):
    def setUp(self):
        # A short path: a socket's is limited to about 100 bytes.
        self.tmp = Path(tempfile.mkdtemp(prefix="fs-", dir="/tmp")).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)
        self.demo = record.Demo(self.tmp, offline.offline_env(self.tmp, record.FAKE))
        bin = self.tmp / "bin"
        standin.programs(bin, str(self.demo.home.resolve() / "workflows"))
        # The only openers of a browser that are found first.
        self.opened = self.tmp / "opened"
        for name in ("open", "xdg-open"):
            (bin / name).write_text('#!/bin/sh\necho "$1" >> "%s"\n' % self.opened)
            (bin / name).chmod(0o755)
        self.page = self.tmp / "page"
        self.page.mkdir()
        (self.page / "index.html").write_text("a page")
        self.database = self.tmp / "c.db"
        self.env = dict(self.demo.env, PATH=str(bin) + ":" + self.demo.env["PATH"],
                        CENTURION=str(bin / "centurion"), CENTURION_DATABASE=str(self.database))

    def screen(self, *args):
        screen = Terminal([self.demo.forma, *args], self.demo.repositories["orders"], self.env)
        self.addCleanup(screen.close)
        return screen

    def plain(self, *args):
        return subprocess.run([self.demo.forma, *args], cwd=self.demo.repositories["orders"], env=self.env,
                              stdin=subprocess.DEVNULL, capture_output=True, text=True, timeout=60)

    def confirm(self, screen, key, words):
        screen.send(key)
        screen.wait_for(words)
        screen.pause()
        screen.send("y")

    def test_without_a_terminal_it_prints_the_overview_and_opens_nothing(self):
        for args in ((".",), ("project", "open", "demo"), (".", "--page", str(self.page))):
            ran = self.plain(*args)
            self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
            self.assertIn("Project demo\n", ran.stdout)
            self.assertNotIn("\x1b", ran.stdout)
            self.assertEqual("", ran.stderr)
        self.assertFalse(self.opened.exists())

    def test_the_screen_hands_over_to_the_viewer_extract_and_build(self):
        daemon = standin.Daemon(self.database)
        self.addCleanup(daemon.stop)
        screen = self.screen(".", "--page", str(self.page), "--port", "0")
        for words in ("forma: demo", "Thread", "Decisions", "web viewer", "extract", "build"):
            screen.wait_for(words)
            screen.seen = 0
        screen.send("\t")
        screen.send("\t")
        screen.wait_for("Never built or stale (0)")

        screen.send("o")
        screen.wait_for("serving at http://127.0.0.1:")
        deadline = time.monotonic() + 30
        while not self.opened.exists():
            self.assertLess(time.monotonic(), deadline, "nothing was opened")
            screen.pause(0.1)
        self.assertIn("http://127.0.0.1:", self.opened.read_text())
        screen.process.send_signal(signal.SIGINT)  # as Ctrl-C does to the program this test started
        screen.wait_for("Press Enter to return to the screen.")
        screen.send("\r")
        screen.wait_for("Never built or stale (0)")

        screen.pause()  # keys just after a handover are not taken
        self.confirm(screen, "e", "It starts an extract of demo")
        deadline = time.monotonic() + 30
        while not daemon.runs:
            self.assertLess(time.monotonic(), deadline, "nothing was started")
            screen.pause(0.1)
        run = next(iter(daemon.runs))
        daemon.ask(run, "gate-1", "To read: 7 files. Approve to start.")
        screen.wait_for("To read: 7 files.")
        self.assertEqual([], daemon.asked("centurion.gate.answer"), "the screen answers no approval")
        screen.approve()
        screen.wait_for("Answer sent for prompt gate-1.")
        daemon.end(run, "completed", result={
            "project": self.demo.id, "state": "done", "added": [], "questions": [], "applied": [], "rejected": [],
            "failed": [], "notes": [], "left_out": [], "code_changes": [], "cost_usd": 0.5, "max_cost_usd": 10})
        screen.wait_for("Extract is done.")
        screen.wait_for("Press Enter to return to the screen.")
        screen.send("\r")
        screen.wait_for("Never built or stale (0)")

        screen.pause()
        self.confirm(screen, "b", "It starts a build of demo")
        screen.wait_for("Nothing to build")
        screen.wait_for("Press Enter to return to the screen.")
        screen.send("\r")
        screen.wait_for("Never built or stale (0)")

        screen.pause()
        screen.send("q")
        self.assertEqual(0, screen.exit())

    def test_an_action_that_cannot_work_says_why(self):
        self.env.pop("CENTURION")
        (self.tmp / "bin" / "centurion").unlink()  # nor is one found on the PATH
        self.env["CENTURION_HOME"] = str(self.tmp / "no-centurion")
        screen = self.screen("project", "open", "demo")
        screen.wait_for("forma: demo")
        screen.pause()
        screen.send("e")
        screen.wait_for("extract needs Centurion, which is not installed")
        screen.send("q")
        self.assertEqual(0, screen.exit())
        self.assertFalse((self.tmp / "no-centurion").exists())


if __name__ == "__main__":
    unittest.main()
