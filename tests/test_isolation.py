"""No test reaches the person's own Forma home or Planar."""

import os
import sys
import tempfile
import unittest
from pathlib import Path
from unittest import mock

ROOT = Path(__file__).resolve().parents[1]
sys.path[:0] = [str(ROOT), str(ROOT / "loops" / "testdata")]

from evals import intake, tools  # noqa: E402
import offline  # noqa: E402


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


if __name__ == "__main__":
    unittest.main()
