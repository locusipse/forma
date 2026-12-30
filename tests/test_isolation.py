"""No test reaches the person's own Forma home or Planar."""

import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[1]
sys.path[:0] = [str(ROOT), str(ROOT / "loops" / "testdata"), str(ROOT / "tests")]

from evals import intake, tools  # noqa: E402
import offline  # noqa: E402
import trap  # noqa: E402


class Isolation(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.tmp = Path(temporary.name).resolve()

    def test_the_forma_that_tests_run_asks_no_planar_and_has_a_home_of_its_own(self):
        calls = self.tmp / "calls"
        spy = self.tmp / "bin" / "planar"
        spy.parent.mkdir()
        spy.write_text('#!/bin/sh\necho "$@" >> "%s"\nexit 1\n' % calls)
        spy.chmod(0o755)
        tools.forma_path()  # building it needs the person's Go settings
        person = self.tmp / "person"
        person.mkdir()
        with mock.patch.dict(os.environ, {"PATH": str(spy.parent) + os.pathsep + os.environ["PATH"],
                                          "HOME": str(person)}):
            tools.run(["project", "list"])
            intake.forma(self.tmp, "project", "list")
        self.assertFalse(calls.exists(), "planar was called")
        self.assertFalse((person / ".forma").exists())
        self.assertNotEqual(Path(os.environ.get("FORMA_HOME", "~/.forma")).expanduser(), Path("~/.forma").expanduser())

    def test_an_offline_run_has_planar_off(self):
        env = offline.offline_env(self.tmp, self.tmp / "fake")
        self.assertEqual("off", env["FORMA_PLANAR"])
        self.assertTrue(Path(env["PLANAR_HOME"]).is_relative_to(self.tmp))

    def test_the_record_scripts_leave_the_home_they_are_started_in_alone(self):
        tools.forma_path()
        for loop, run in (("queue", "record.skill(f); record.rows(f, record.BACKLOG)"),
                          ("extract", "pass"), ("intake", "pass")):
            # The script is imported and nothing else is: it must see to its own environment.
            script = ("import os, subprocess, sys; sys.path.insert(0, %r); import record; f = os.environ['FORMA']; "
                      "%s; subprocess.run([f, 'project', 'list'], check=True)"
                      % (str(ROOT / "loops" / loop / "testdata"), run))
            person = self.tmp / loop
            person.mkdir()
            trap.plant(person)
            before = trap.held(person)
            env = {k: v for k, v in os.environ.items() if not k.startswith(("FORMA_", "PLANAR_", "CENTURION_"))}
            env.update(HOME=str(person), FORMA=tools.forma_path())
            with self.subTest(loop):
                ran = subprocess.run([sys.executable, "-c", script], cwd=ROOT, env=env, capture_output=True, text=True)
                self.assertEqual(0, ran.returncode, ran.stderr)
                self.assertEqual(before, trap.held(person))


if __name__ == "__main__":
    unittest.main()
