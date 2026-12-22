"""The queue loop's case and its grader: the backlog and the key fit each
other, and a saved result passes or fails for the reasons it should."""
import contextlib
import copy
import io
import json
import os
import statistics
import unittest

from . import __main__ as command
from . import backlog, cases, grade, tools

FIXTURES = os.path.join(os.path.dirname(os.path.abspath(__file__)), "fixtures")
CASE = cases.load("queue", "backlog")


def saved(name):
    with open(os.path.join(FIXTURES, name + ".json"), encoding="utf-8") as f:
        return json.load(f)


def failed(result):
    return {c["name"] for c in backlog.grade(result, CASE)[0] if not c["ok"]}


class TheCase(unittest.TestCase):
    def setUp(self):
        self.records = backlog.records(CASE)
        self.groups = backlog.key(CASE)["groups"]

    def test_the_graph_lints(self):
        errors, _, text = tools.lint(CASE.project_dir())
        self.assertEqual(0, errors, text)

    def test_every_question_can_be_judged_and_none_gives_its_answer_away(self):
        self.assertEqual(60, len(self.records))
        for ident, m in self.records.items():
            with self.subTest(question=m["name"]):
                self.assertNotIn("recommend", m)
                self.assertIn(len(m["options"]), (2, 3, 4))
                self.assertEqual(len(m["options"]), len(set(m["options"])))
                self.assertTrue(m["about"])
                self.assertIn(m["undo"], backlog.UNDO[1:])
                text = "".join(tools.listed_files(CASE.project_dir(), ident).values())
                self.assertGreater(len(text.split()), 25)

    def test_the_key_groups_every_question_once_with_one_of_its_options(self):
        keyed = [q for g in self.groups for q in g["questions"]]
        options = {m["name"]: m["options"] for m in self.records.values()}
        self.assertEqual(sorted(options), sorted(q["name"] for q in keyed))
        for q in keyed:
            self.assertIn(q["choice"], options[q["name"]], q["name"])
        for g in self.groups:
            self.assertTrue(g["title"])
            self.assertTrue(1 <= len(g["questions"]) <= backlog.MAX_GROUP, g["title"])
        self.assertEqual("approved", backlog.key(CASE)["status"])

    def test_the_place_of_the_chosen_option_varies(self):
        options = {m["name"]: m["options"] for m in self.records.values()}
        places = [options[q["name"]].index(q["choice"]) for g in self.groups for q in g["questions"]]
        for place in range(3):
            self.assertGreater(places.count(place), 15)

    def test_the_length_of_an_option_does_not_give_the_answer_away(self):
        # A model that takes the longest option would match the key without weighing the options.
        options = {m["name"]: m["options"] for m in self.records.values()}
        longest = shortest = 0
        ratios = []
        for q in (q for g in self.groups for q in g["questions"]):
            chosen = len(q["choice"])
            others = [len(o) for o in options[q["name"]] if o != q["choice"]]
            longest += chosen > max(others)
            shortest += chosen < min(others)
            ratios.append(chosen / statistics.mean(others))
        for count in (longest, shortest):
            self.assertTrue(15 <= count <= 25, "longest in %d, shortest in %d" % (longest, shortest))
        self.assertTrue(0.9 <= statistics.median(ratios) <= 1.1, statistics.median(ratios))


class SavedResults(unittest.TestCase):
    def test_the_passing_result_passes_and_is_not_the_key(self):
        checks, notes = backlog.grade(saved("queue-pass"), CASE)
        self.assertTrue(grade.passed(checks), checks)
        self.assertLess(float(next(c for c in checks if c["name"] == "recall")["detail"].split(",")[0]), 1)
        self.assertIn("choices: 58 of 60", notes[0])

    def test_records_grouped_by_the_node_they_are_about_fail(self):
        self.assertEqual({"briefs", "undo", "precision", "recall"}, failed(saved("queue-fail")))

    def test_the_command_says_which_failed(self):
        def run(name):
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                code = command.main(["queue", os.path.join(FIXTURES, name + ".json")])
            return code, out.getvalue()
        code, text = run("queue-pass")
        self.assertEqual(0, code)
        self.assertIn("INFO choices", text)
        code, text = run("queue-fail")
        self.assertEqual(1, code)
        self.assertRegex(text, r"FAIL precision +0\.\d\d, at least 0\.80")


class Agreement(unittest.TestCase):
    def test_pairs_are_what_is_counted(self):
        self.assertEqual((1.0, 1.0), backlog.agreement([["a", "b"], ["c"]], [["c"], ["b", "a"]]))
        self.assertEqual((1 / 3, 1.0), backlog.agreement([["a", "b", "c"]], [["a", "b"], ["c"]]))
        self.assertEqual((1.0, 1 / 3), backlog.agreement([["a", "b"], ["c"]], [["a", "b", "c"]]))

    def test_joining_nothing_finds_nothing(self):
        self.assertEqual((1.0, 0.0), backlog.agreement([["a"], ["b"]], [["a", "b"]]))


class OneChange(unittest.TestCase):
    """The passing result, changed one way."""

    def setUp(self):
        self.result = copy.deepcopy(saved("queue-pass"))
        self.groups = self.result["groups"]
        self.approved = next(g for g in self.groups if g["approved"] and len(g["records"]) > 2)

    def test_a_brief_is_missing_extra_or_empty(self):
        for change in (lambda b: b.pop(), lambda b: b.append({"id": "Q-none", "brief": "x"}),
                       lambda b: b.append(dict(b[0])), lambda b: b[0].update(brief=" ")):
            result = copy.deepcopy(self.result)
            change(result["briefs"])
            self.assertEqual({"briefs"}, failed(result))

    def test_a_malformed_result_fails_and_does_not_raise(self):
        for field, value in (("waiting", 5), ("waiting", [["Q-1"]]), ("briefs", None), ("moved", "all"), ("left", {}),
                             ("groups", [3]), ("briefs", [{"id": ["Q-1"], "brief": "x"}]),
                             ("groups", [{"title": "t", "recommendation": "r", "undo": "cheap", "records": 1}]),
                             ("groups", [{"title": 1, "recommendation": None, "undo": [], "records": []}]),
                             ("groups", [{"title": "t", "recommendation": "r", "undo": "cheap",
                                          "records": [{"id": {}, "choice": []}]}])):
            with self.subTest(field=field, value=value):
                self.assertIn("well_formed", failed({**self.result, field: value}))
        for result in ({}, {"waiting": 5}, [], None, 5, "x"):
            with self.subTest(result=result):
                self.assertIn("well_formed", failed(result))

    def test_a_record_is_in_two_groups(self):
        other = next(g for g in self.groups if g is not self.approved and g["approved"] and g["undo"] == "costly")
        cheap = next(r for r in self.approved["records"]
                     if backlog.records(CASE)[r["id"]]["undo"] != "one-way")
        other["records"].append(dict(cheap))
        self.assertIn("grouped_once", failed(self.result))

    def test_a_record_is_in_no_group(self):
        self.approved["records"].pop()
        self.assertIn("grouped_once", failed(self.result))

    def test_a_group_has_no_title_or_no_recommendation(self):
        for field in ("title", "recommendation"):
            result = copy.deepcopy(self.result)
            result["groups"][0][field] = ""
            self.assertEqual({"recommended"}, failed(result))

    def test_an_undo_is_wrong(self):
        self.approved["undo"] = "unstated"
        self.assertEqual({"undo"}, failed(self.result))

    def test_a_choice_is_reworded(self):
        ident = self.approved["records"][0]["id"]
        for r in [self.approved["records"][0]] + [m for m in self.result["moved"] if m["id"] == ident]:
            r["choice"] = r["choice"].upper()
        self.assertEqual({"choices"}, failed(self.result))

    def test_another_option_than_the_keys_is_only_noted(self):
        first = self.approved["records"][0]
        other = next(o for o in backlog.records(CASE)[first["id"]]["options"] if o != first["choice"])
        for r in [first] + [m for m in self.result["moved"] if m["id"] == first["id"]]:
            r["choice"] = other
        self.assertEqual(set(), failed(self.result))

    def test_everything_in_large_groups_is_imprecise(self):
        records = [r for g in self.groups for r in g["records"]]
        undo = {i: m["undo"] for i, m in backlog.records(CASE).items()}
        self.result["groups"] = [
            {"title": "t", "recommendation": "r", "approved": True, "records": records[n:n + 12],
             "undo": max((undo[r["id"]] for r in records[n:n + 12]), key=backlog.UNDO.index)}
            for n in range(0, len(records), 12)]
        self.assertIn("precision", failed(self.result))

    def test_a_group_of_each_record_recalls_nothing(self):
        undo = {i: m["undo"] for i, m in backlog.records(CASE).items()}
        self.result["groups"] = [{**g, "undo": undo[r["id"]], "records": [r]} for g in self.groups for r in g["records"]]
        self.assertEqual({"recall"}, failed(self.result))

    def test_a_group_is_too_large(self):
        self.groups[0]["records"] = [r for g in self.groups for r in g["records"]][:13]
        self.assertIn("group_sizes", failed(self.result))

    def test_a_record_of_a_rejected_group_moved(self):
        rejected = next(g for g in self.groups if not g["approved"])
        first = rejected["records"][0]
        self.result["left"].remove(first["id"])
        self.result["moved"].append({**first, "status": "answered"})
        self.assertEqual({"settled"}, failed(self.result))

    def test_a_moved_question_is_not_answered(self):
        self.result["moved"][0]["status"] = "accepted"
        self.assertEqual({"settled"}, failed(self.result))

    def test_a_record_moved_with_another_choice_than_its_groups(self):
        moved = self.result["moved"][0]
        moved["choice"] = next(o for o in backlog.records(CASE)[moved["id"]]["options"] if o != moved["choice"])
        self.assertEqual({"settled"}, failed(self.result))

    def test_a_record_of_an_approved_group_is_left(self):
        self.result["left"].append(self.result["moved"].pop()["id"])
        self.assertEqual({"settled"}, failed(self.result))

    def test_a_record_of_a_rejected_group_changed_or_failed(self):
        for field in ("changed", "failed"):
            with self.subTest(field=field):
                result = copy.deepcopy(self.result)
                ident = result["left"].pop()
                result[field].append(ident if field == "changed" else {"id": ident, "error": "exit 1"})
                self.assertEqual({"settled"}, failed(result))

    def test_a_record_is_in_no_list(self):
        self.result["moved"].pop()
        self.assertEqual({"settled"}, failed(self.result))

    def test_a_record_forma_could_not_move_is_settled(self):
        ident = self.result["moved"].pop()["id"]
        self.result["failed"].append({"id": ident, "error": "exit 2"})
        self.assertEqual(set(), failed(self.result))

    def test_a_record_that_waits_is_neither_briefed_nor_grouped(self):
        ident = self.approved["records"][-1]["id"]
        self.result["waiting"].append(ident)
        self.assertEqual({"briefs", "grouped_once", "settled"}, failed(self.result))
        self.approved["records"].pop()
        for field in ("briefs", "moved"):
            self.result[field] = [x for x in self.result[field] if x["id"] != ident]
        self.result["changed"] = [i for i in self.result["changed"] if i != ident]
        self.assertEqual(set(), failed(self.result) - {"undo"})


if __name__ == "__main__":
    unittest.main()
