"""The turns of a build in loops/build/: the eval's cases hold what forma gives,
and with a Centurion the eval passes on the recordings and each scorer fails a
reply that has its fault. No model is called.
"""
import json
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

from loop_runs import LOOPS, WithCenturion, beside, record_of  # noqa: E402
import offline  # noqa: E402

record = record_of("build")


def load_tests(_loader, suite, _pattern):
    return beside(suite)


class EvalCases(unittest.TestCase):
    def test_the_cases_hold_what_forma_gives_and_every_one_is_run(self):
        cases = record.eval_cases()
        self.assertEqual(sorted(cases), sorted(p.stem for p in record.CASES.iterdir()))
        listed = (LOOPS / "build/turn/turn_eval.lua").read_text(encoding="utf-8")
        for name, case in cases.items():
            with self.subTest(name):
                self.assertEqual(case, json.loads((record.CASES / (name + ".json")).read_text(encoding="utf-8")),
                                 "run loops/build/testdata/record.py")
                self.assertIn('"cases/%s.json"' % name, listed)

    def test_the_recordings_hold_the_text_of_the_turn(self):
        turn = (LOOPS / "build/turn/turn.lua").read_text(encoding="utf-8")
        recorded = LOOPS / "build/turn/testdata/turn_eval/recordings.jsonl"
        for line in recorded.read_text(encoding="utf-8").splitlines():
            # The system text is two texts of the turn around the one they share.
            for part in json.loads(line)["input"]["system"].split("\n\n"):
                self.assertIn(part.strip(), turn, "run loops/build/testdata/record.py")


class Eval(WithCenturion):
    record = record

    def test_the_eval_passes_replayed(self):
        ran = offline.evaluate(self.program, self.tmp, record.FAKE, "build")
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("1 eval, 5 cases: 5 passed", ran.stdout)

    def test_each_scorer_fails_a_reply_that_has_its_fault(self):
        def faults(saved):
            saved["model"]["first"]["read"] = ["nothing.txt"]
            saved["search"]["repair"]["write"][0]["path"] = "../search.txt"

        fake = self.stand_in(faults)
        text = fake.read_text(encoding="utf-8")
        fake.write_text(text.replace('"evidence": seen}', '"evidence": []}'), encoding="utf-8")
        offline.evaluate(self.program, self.tmp, fake, "build", "--live", "--max-usd", "6")
        report = json.loads((self.tmp / "out/report.json").read_text(encoding="utf-8"))
        missed = {c["name"]: {s["name"] for s in c["scores"] if not s["met"]} for e in report["evals"] for c in e["cases"]}
        self.assertIn("reads_what_is_there", missed["build-reads"])
        self.assertIn("writes_inside", missed["build-repairs"])
        self.assertIn("a_verdict_for_each_eval", missed["judge-passes"])


if __name__ == "__main__":
    unittest.main()
