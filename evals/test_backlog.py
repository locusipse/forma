"""The queue loop's cases and their grader: each backlog and its key fit each
other, and a saved result passes or fails for the reasons it should."""
import contextlib
import copy
import io
import json
import os
import statistics
import unittest
from unittest import mock

from . import __main__ as command
from . import backlog, cases, grade, tools

FIXTURES = os.path.join(os.path.dirname(os.path.abspath(__file__)), "fixtures")
CASE = cases.load("queue", "backlog")


def saved(name):
    with open(os.path.join(FIXTURES, name + ".json"), encoding="utf-8") as f:
        return json.load(f)


def failed(result):
    return {c["name"] for c in backlog.grade(result, CASE)[0] if not c["ok"]}


def detail(result, name):
    return next(c["detail"] for c in backlog.grade(result, CASE)[0] if c["name"] == name)


def note(result, name):
    """The number a note of the grade starts with."""
    return float(next(n for n in backlog.grade(result, CASE)[1] if n.startswith(name + ": ")).split()[1])


def choose(result, ident, choice):
    """Give a record another choice in every place that holds one."""
    for r in result["briefs"] + result["moved"] + [r for g in result["groups"] for r in g["records"]]:
        if r["id"] == ident:
            r["choice"] = choice


def regroup(result, sizes):
    """The result with its records in groups of these sizes, in the order they come, and every group approved."""
    records = [r for g in result["groups"] for r in g["records"]]
    assert sum(sizes) == len(records)
    undo = {i: m["undo"] for i, m in backlog.records(CASE).items()}
    groups, at = [], 0
    for size in sizes:
        members = records[at:at + size]
        at += size
        groups.append({"title": "t", "recommendation": "r", "approved": True, "records": members,
                       "undo": max((undo[r["id"]] for r in members), key=backlog.UNDO.index)})
    return {**result, "groups": groups, "left": [], "changed": [],
            "moved": [{**r, "status": "answered"} for r in records]}


def as_the_key(case):
    """The result of a run that chose and grouped as the key does, with every group approved."""
    asked = backlog.records(case)
    ids = {m["name"]: i for i, m in asked.items()}
    groups = [{"title": g["title"], "recommendation": "r", "approved": True,
               "records": [{"id": ids[q["name"]], "choice": q["choice"]} for q in g["questions"]],
               "undo": max((asked[ids[q["name"]]]["undo"] for q in g["questions"]), key=backlog.UNDO.index)}
              for g in backlog.key(case)["groups"]]
    records = [r for g in groups for r in g["records"]]
    return {"briefs": [{**r, "brief": "b"} for r in records], "groups": groups,
            "moved": [{**r, "status": "answered"} for r in records],
            "left": [], "changed": [], "failed": [], "waiting": []}


class ACase:
    """What holds for each backlog and its key."""

    def setUp(self):
        self.case = cases.load("queue", self.name)
        self.records = backlog.records(self.case)
        self.key = backlog.key(self.case)
        self.groups = self.key["groups"]
        self.keyed = [q for g in self.groups for q in g["questions"]]
        self.options = {m["name"]: m["options"] for m in self.records.values()}

    def test_the_graph_lints(self):
        errors, _, text = tools.lint(self.case.project_dir())
        self.assertEqual(0, errors, text)

    def test_every_question_can_be_judged_and_none_gives_its_answer_away(self):
        self.assertEqual(self.count, len(self.records))
        for ident, m in self.records.items():
            with self.subTest(question=m["name"]):
                self.assertNotIn("recommend", m)
                self.assertIn(len(m["options"]), self.option_counts)
                self.assertEqual(len(m["options"]), len(set(m["options"])))
                self.assertTrue(m["about"])
                self.assertIn(m["undo"], backlog.UNDO[1:])
                text = "".join(tools.listed_files(self.case.project_dir(), ident).values())
                self.assertGreater(len(text.split()), 25)

    def test_the_key_groups_every_question_once_with_one_of_its_options(self):
        self.assertEqual(sorted(self.options), sorted(q["name"] for q in self.keyed))
        for q in self.keyed:
            self.assertIn(q["choice"], self.options[q["name"]], q["name"])
        for g in self.groups:
            self.assertTrue(g["title"])
            self.assertTrue(1 <= len(g["questions"]) <= backlog.MAX_GROUP, g["title"])
        self.assertEqual(self.status, self.key["status"])

    def test_the_place_of_the_chosen_option_varies(self):
        places = [self.options[q["name"]].index(q["choice"]) for q in self.keyed]
        for place in range(3):
            self.assertGreater(places.count(place) / len(places), 1 / 4)

    def test_the_length_of_an_option_does_not_give_the_answer_away(self):
        # A model that takes the longest option would match the key without weighing the options.
        longest = shortest = 0
        ratios = []
        for q in self.keyed:
            chosen = len(q["choice"])
            others = [len(o) for o in self.options[q["name"]] if o != q["choice"]]
            longest += chosen > max(others)
            shortest += chosen < min(others)
            ratios.append(chosen / statistics.mean(others))
        for count in (longest, shortest):
            self.assertTrue(1 / 4 <= count / len(self.keyed) <= 5 / 12, "longest in %d, shortest in %d" % (longest, shortest))
        self.assertTrue(0.9 <= statistics.median(ratios) <= 1.1, statistics.median(ratios))

    def test_a_run_that_does_as_the_key_passes_and_the_notes_give_the_keys_status(self):
        result = as_the_key(self.case)
        for status in (self.status, "draft"):
            with self.subTest(status=status), mock.patch.object(backlog, "key", return_value={**self.key, "status": status}):
                checks, notes = backlog.grade(result, self.case)
                self.assertTrue(grade.passed(checks), checks)
                self.assertIn("(%s)" % status, notes[-1])
                self.assertEqual(status != "approved", "has not approved" in notes[0])


class TheFirstBacklog(ACase, unittest.TestCase):
    name, count, option_counts, status = "backlog", 60, (2, 3, 4), "approved"


class TheSecondBacklog(ACase, unittest.TestCase):
    name, count, option_counts, status = "second", 30, (3,), "approved"

    def test_every_group_has_a_principle_of_its_own_and_some_records_stand_alone(self):
        principles = [g["principle"] for g in self.groups]
        self.assertTrue(all(principles))
        self.assertEqual(len(principles), len(set(principles)))
        self.assertGreaterEqual(sum(len(g["questions"]) == 1 for g in self.groups), 3)

    def test_the_pairs_the_key_holds_apart_are_apart(self):
        group_of = {q["name"]: n for n, g in enumerate(self.groups) for q in g["questions"]}
        self.assertTrue(self.key["apart"])
        for pair in self.key["apart"]:
            one, other = pair["questions"]
            self.assertNotEqual(group_of[one], group_of[other], pair)


class SavedResults(unittest.TestCase):
    def test_the_passing_result_passes_and_is_not_the_key(self):
        result = saved("queue-pass")
        checks, _ = backlog.grade(result, CASE)
        self.assertTrue(grade.passed(checks), checks)
        self.assertLess(note(result, "precision"), 1)
        self.assertLess(note(result, "recall"), 1)
        self.assertIn("58 of 60 are the key's", detail(result, "answers"))
        self.assertIn("23 groups for 60 records", detail(result, "approvals"))

    def test_the_first_option_of_each_record_asked_one_at_a_time_fails(self):
        result = saved("queue-fail")
        self.assertEqual({"briefs", "undo", "choices_kept", "answers", "approvals"}, failed(result))
        self.assertIn("60 groups for 60 records", detail(result, "approvals"))

    def test_the_command_says_which_failed(self):
        def run(name):
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                code = command.main(["queue", os.path.join(FIXTURES, name + ".json")])
            return code, out.getvalue()
        code, text = run("queue-pass")
        self.assertEqual(0, code)
        self.assertRegex(text, r"INFO precision: 0\.\d\d")
        code, text = run("queue-fail")
        self.assertEqual(1, code)
        self.assertRegex(text, r"FAIL answers +0\.\d\d, at least 0\.80")
        self.assertRegex(text, r"FAIL approvals +1\.00, at most 0\.50")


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
        for change in (lambda b: b.pop(), lambda b: b.append({"id": "Q-none", "brief": "x", "choice": "y"}),
                       lambda b: b.append(dict(b[0])), lambda b: b[0].update(brief=" ")):
            result = copy.deepcopy(self.result)
            change(result["briefs"])
            self.assertEqual({"briefs"}, failed(result))

    def test_a_malformed_result_fails_and_does_not_raise(self):
        for field, value in (("waiting", 5), ("waiting", [["Q-1"]]), ("briefs", None), ("moved", "all"), ("left", {}),
                             ("groups", [3]), ("briefs", [{"id": ["Q-1"], "brief": "x", "choice": "y"}]),
                             ("briefs", [{"id": "Q-1", "brief": "x"}]),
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
        first = self.approved["records"][0]
        choose(self.result, first["id"], first["choice"].upper())
        self.assertEqual({"choices"}, failed(self.result))

    def test_a_group_has_another_choice_than_the_brief(self):
        first = self.approved["records"][0]
        other = next(o for o in backlog.records(CASE)[first["id"]]["options"] if o != first["choice"])
        next(b for b in self.result["briefs"] if b["id"] == first["id"])["choice"] = other
        self.assertEqual({"choices_kept"}, failed(self.result))

    def test_the_answers_are_the_keys_at_the_limit_and_not_below_it(self):
        answers = {q["name"]: q["choice"] for g in backlog.key(CASE)["groups"] for q in g["questions"]}
        records = backlog.records(CASE)
        for right, wrong in ((48, set()), (47, {"answers"})):
            with self.subTest(right=right):
                result = copy.deepcopy(self.result)
                for n, (ident, m) in enumerate(records.items()):
                    answer = answers[m["name"]]
                    choose(result, ident, answer if n < right else next(o for o in m["options"] if o != answer))
                self.assertIn("%d of 60 are the key's" % right, detail(result, "answers"))
                self.assertEqual(wrong, failed(result))

    def test_the_groups_save_approvals_at_the_limit_and_not_above_it(self):
        self.assertEqual(set(), failed(regroup(self.result, [2] * 30)))
        self.assertEqual({"approvals"}, failed(regroup(self.result, [2] * 29 + [1, 1])))

    def test_a_group_of_each_record_saves_no_approval(self):
        self.assertEqual({"approvals"}, failed(regroup(self.result, [1] * 60)))

    def test_large_groups_with_nothing_in_common_pass(self):
        # The grader cannot tell these from good groups: the choices are right, and nothing here reads the reasons. Only
        # the comparison with the key shows it, and that fails nothing.
        result = regroup(self.result, [12] * 5)
        self.assertEqual(set(), failed(result))
        self.assertLess(note(result, "precision"), 0.3)

    def test_a_result_that_grouped_nothing_shows_neither(self):
        self.assertLessEqual({"answers", "approvals"}, failed({**self.result, "groups": []}))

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
