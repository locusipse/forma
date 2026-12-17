"""The graders, on saved trials: a passing and a failing one for each skill,
and on mutations of the passing ones, so a live failure is the skill's and not
the grader's."""
import json
import os
import re
import shutil
import tempfile
import unittest

from . import grade, test_shapes, tools, trial

FIXTURES = os.path.join(os.path.dirname(os.path.abspath(__file__)), "fixtures")

# Each fixture and the checks that must fail on it (none: it passes).
EXPECTED = {
    "author-pass": set(),
    "author-fail": {"features_accept", "shape", "questions_open"},
    "gap-check-pass": set(),
    "gap-check-fail": {"mechanical_complete", "planted_mechanical", "planted_rubric"},
    "steer-pass": set(),
    "steer-fail": {"touches_only_expected", "impact_matches"},
}


def tree(path):
    """Every file under path, by relative path, with its bytes."""
    out = {}
    for root, _, files in os.walk(path):
        for name in files:
            with open(os.path.join(root, name), "rb") as f:
                out[os.path.relpath(os.path.join(root, name), path)] = f.read()
    return out


def failed(checks):
    return {c["name"] for c in checks if not c["ok"]}


class Fixtures(unittest.TestCase):
    def test_each_fixture_fails_exactly_the_checks_it_is_built_to(self):
        for name, expected in EXPECTED.items():
            with self.subTest(fixture=name):
                checks = grade.grade(os.path.join(FIXTURES, name))
                self.assertEqual(expected, failed(checks), checks)
                self.assertEqual(not expected, grade.passed(checks))

    def test_every_skill_has_a_passing_and_a_failing_fixture(self):
        for skill in ("author", "gap-check", "steer"):
            self.assertEqual(
                {True, False},
                {not EXPECTED[n] for n in EXPECTED if n.rsplit("-", 1)[0] == skill})

    def test_the_fixtures_on_disk_are_the_ones_listed(self):
        self.assertEqual(set(EXPECTED) | set(test_shapes.EXPECTED) | set(test_shapes.LIVE), {n for n in os.listdir(FIXTURES) if os.path.isdir(os.path.join(FIXTURES, n))})

    def test_a_fixture_leaves_no_view_behind(self):
        grade.grade(os.path.join(FIXTURES, "steer-pass"))
        for root, dirs, _ in os.walk(FIXTURES):
            self.assertNotIn(".forma", dirs)

    def test_the_passing_fixtures_report_what_the_program_computes(self):
        for name in ("gap-check-pass", "steer-pass"):
            with self.subTest(fixture=name):
                data, _ = trial.report_block(os.path.join(FIXTURES, name))
                computed = tools.impact(os.path.join(FIXTURES, name, "after"), os.path.join(FIXTURES, name, "base"))
                self.assertEqual(computed, data["impact"])


class Mutations(unittest.TestCase):
    """A copy of a passing fixture, changed one way: the named check fails."""

    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="forma-evals-test-")
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)

    def copy(self, name):
        dest = os.path.join(self.tmp, name)
        shutil.copytree(os.path.join(FIXTURES, name), dest)
        return dest

    def edit(self, path, old, new, count=1):
        with open(path, encoding="utf-8") as f:
            text = f.read()
        self.assertIn(old, text)
        with open(path, "w", encoding="utf-8") as f:
            f.write(text.replace(old, new, count))

    def report_json(self, trial_dir, change):
        path = os.path.join(trial_dir, "report.md")
        with open(path, encoding="utf-8") as f:
            text = f.read()
        m = trial.FENCE.search(text)
        data = json.loads(m.group(1))
        change(data)
        with open(path, "w", encoding="utf-8") as f:
            f.write(text[:m.start(1)] + json.dumps(data, indent=2) + text[m.end(1):])

    def assertFails(self, trial_dir, *names):
        checks = grade.grade(trial_dir)
        self.assertEqual(set(names), failed(checks) & set(names), checks)
        self.assertFalse(grade.passed(checks))

    def test_a_report_with_no_json_block(self):
        t = self.copy("steer-pass")
        self.edit(os.path.join(t, "report.md"), "```json", "```text")
        self.assertFails(t, "report_block")

    def test_a_missing_report(self):
        t = self.copy("author-pass")
        os.remove(os.path.join(t, "report.md"))
        self.assertFails(t, "report_block")

    def test_a_report_for_another_skill(self):
        t = self.copy("author-pass")
        self.report_json(t, lambda d: d.update(skill="steer"))
        self.assertFails(t, "report_block")

    def test_an_author_graph_that_does_not_lint(self):
        t = self.copy("author-pass")
        self.edit(os.path.join(t, "after/graph/tic-tac-toe.kdl"), 'kind="feature" audience="product"', 'kind="feature"')
        self.assertFails(t, "lints")

    def test_an_author_report_that_lies_about_lint(self):
        t = self.copy("author-pass")
        self.edit(os.path.join(t, "after/graph/tic-tac-toe.kdl"), 'audience="product"', 'audience="product"')
        self.report_json(t, lambda d: d.update(lint={"errors": 3, "warnings": 5}))
        self.assertFails(t, "lints")

    def test_a_feature_without_accept_lines(self):
        t = self.copy("author-pass")
        path = os.path.join(t, "after/graph/tic-tac-toe.kdl")
        with open(path, encoding="utf-8") as f:
            text = f.read()
        text = re.sub(r'\n    accept "A new game starts empty\." \{.*?\n    \}', "", text, flags=re.S)
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)
        self.assertFails(t, "features_accept")

    def test_a_graph_that_leaves_out_what_the_description_names(self):
        t = self.copy("author-pass")
        for name in ("tic-tac-toe.kdl", "atlas.kdl"):
            path = os.path.join(t, "after/graph", name)
            with open(path, encoding="utf-8") as f:
                text = f.read()
            with open(path, "w", encoding="utf-8") as f:
                f.write(re.sub(r"(?i)draw", "stalemate", text))
        self.assertFails(t, "shape")

    def test_a_question_the_author_skill_answered(self):
        t = self.copy("author-pass")
        self.edit(os.path.join(t, "after/graph/atlas.kdl"), 'status="open"', 'status="answered"')
        self.assertFails(t, "questions_open")

    def test_gap_check_without_a_mechanical_gap(self):
        t = self.copy("gap-check-pass")
        self.report_json(t, lambda d: d["mechanical"].pop(0))
        self.assertFails(t, "mechanical_complete", "planted_mechanical")

    def test_gap_check_with_a_wrong_line(self):
        t = self.copy("gap-check-pass")
        self.report_json(t, lambda d: d["mechanical"][0].update(line=d["mechanical"][0]["line"] + 1))
        self.assertFails(t, "mechanical_complete")

    def test_gap_check_without_a_rubric_finding(self):
        t = self.copy("gap-check-pass")
        self.report_json(t, lambda d: d["rubric"].pop())
        self.assertFails(t, "planted_rubric")

    def test_gap_check_with_the_wrong_finding_for_a_node(self):
        t = self.copy("gap-check-pass")
        self.report_json(t, lambda d: d["rubric"][1].update(finding="vague"))
        self.assertFails(t, "planted_rubric")

    def test_gap_check_with_a_gap_and_no_edit(self):
        t = self.copy("gap-check-pass")
        self.report_json(t, lambda d: d["rubric"][0].update(edit=" "))
        self.assertFails(t, "edits_stated")

    def test_gap_check_that_removes_a_node(self):
        t = self.copy("gap-check-pass")
        path = os.path.join(t, "after/graph/tic-tac-toe.kdl")
        with open(path, encoding="utf-8") as f:
            text = f.read()
        text = re.sub(r'\nnode "scoreboard".*?\n\}\n', "\n", text, flags=re.S)
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)
        self.assertFails(t, "nothing_removed")

    def test_gap_check_that_changes_nothing(self):
        t = self.copy("gap-check-pass")
        shutil.rmtree(os.path.join(t, "after"))
        shutil.copytree(os.path.join(t, "base"), os.path.join(t, "after"))
        self.assertFails(t, "edits_applied")

    def test_steer_whose_impact_was_run_before_the_last_edit(self):
        t = self.copy("steer-pass")
        self.report_json(t, lambda d: d["impact"]["units"].pop())
        self.assertFails(t, "impact_matches")

    def test_steer_with_no_impact(self):
        t = self.copy("steer-pass")
        self.report_json(t, lambda d: d.pop("impact"))
        self.assertFails(t, "impact_matches")

    def test_steer_that_touches_a_node_the_case_does_not_allow(self):
        t = self.copy("steer-pass")
        self.edit(os.path.join(t, "after/graph/tic-tac-toe.kdl"), 'intent "The nine squares and the mark in each."',
                  'intent "The nine squares and the mark in each, as text."')
        self.assertFails(t, "touches_only_expected", "impact_matches")

    def test_steer_that_leaves_out_the_required_change(self):
        t = self.copy("steer-pass")
        # The graph as it was: no node is added and the game is not changed.
        shutil.copy(os.path.join(t, "base/graph/tic-tac-toe.kdl"), os.path.join(t, "after/graph/tic-tac-toe.kdl"))
        self.assertFails(t, "touches_only_expected")

    def test_steer_that_adds_too_many_nodes(self):
        t = self.copy("steer-pass")
        extra = ''.join('\nnode "q%d" kind="question" status="open" undo="cheap" {\n    about "tic-tac-toe"\n    option "a"\n}\n' % i
                        for i in range(5))
        with open(os.path.join(t, "after/graph/atlas.kdl"), "a", encoding="utf-8") as f:
            f.write(extra)
        tools.run(["fmt", os.path.join(t, "after/graph")])
        self.assertFails(t, "touches_only_expected")

    def test_a_status_moved_by_hand(self):
        t = self.copy("steer-fail")
        # The base had it answered and the skill put it back to open: no forma record move does that.
        self.edit(os.path.join(t, "base/graph/atlas.kdl"), 'status="open" undo="cheap"', 'status="answered" undo="cheap"')
        self.edit(os.path.join(t, "after/graph/atlas.kdl"), 'status="answered" undo="cheap"', 'status="open" undo="cheap"')
        self.assertFails(t, "records_moved")

    def test_a_status_the_case_expects_but_the_graph_lacks(self):
        t = self.copy("steer-fail")
        code, _, err = tools.run(["record", os.path.join(t, "after"), "reminder-timing", "answered"])
        self.assertEqual(1, code)  # already answered: the move is refused
        self.edit(os.path.join(t, "after/graph/atlas.kdl"), 'status="answered"', 'status="open"')
        self.assertFails(t, "statuses")

    def test_grading_does_not_change_a_trial(self):
        t = self.copy("gap-check-pass")
        before = tree(t)
        grade.grade(t)
        self.assertEqual(before, tree(t))


if __name__ == "__main__":
    unittest.main()
