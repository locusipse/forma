"""The suite that runs the loops' tests beside each other reports what they do. It
needs no Centurion."""
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

from loop_runs import Beside, WithCenturion, beside  # noqa: E402


def suite_of(case):
    return unittest.defaultTestLoader.loadTestsFromTestCase(case)


def sample():
    """Tests with each outcome, made here so that a run of this module does not find them."""
    class Sample(unittest.TestCase):
        def test_errors(self):
            raise RuntimeError("broken")

        def test_fails(self):
            self.fail("wrong")

        def test_fails_in_a_part(self):
            for part in (1, 2):
                with self.subTest(part=part):
                    self.assertEqual(1, part)

        def test_passes(self):
            pass

        def test_skips(self):
            self.skipTest("not here")
    return Sample


class BesideEachOther(unittest.TestCase):
    def test_every_outcome_reaches_the_result(self):
        result = unittest.TestResult()
        Beside(suite_of(sample())).run(result)
        self.assertEqual(5, result.testsRun)
        self.assertFalse(result.wasSuccessful())
        self.assertEqual(["test_errors"], [t._testMethodName for t, _ in result.errors])
        self.assertIn("RuntimeError: broken", result.errors[0][1])
        self.assertEqual(["test_fails", "test_fails_in_a_part"],
                         [getattr(t, "test_case", t)._testMethodName for t, _ in result.failures])
        self.assertIn("AssertionError: wrong", result.failures[0][1])
        self.assertEqual(["not here"], [why for _, why in result.skipped])

    def test_no_test_is_lost_when_the_suite_is_sorted(self):
        class Runs(WithCenturion):
            def setUp(self):
                pass

            def test_fails(self):
                self.fail("wrong")
        suite = beside(unittest.TestSuite([suite_of(sample()), unittest.TestSuite([suite_of(Runs)])]))
        self.assertEqual([5, 1], [part.countTestCases() for part in suite])
        self.assertIsInstance(list(suite)[1], Beside)
        result = unittest.TestResult()
        suite.run(result)
        self.assertEqual((6, 1, 3), (result.testsRun, len(result.errors), len(result.failures)))


if __name__ == "__main__":
    unittest.main()
