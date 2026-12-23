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


def failed(result, case=CASE):
    return {c["name"] for c in backlog.grade(result, case)[0] if not c["ok"]}


def detail(result, name, case=CASE):
    return next(c["detail"] for c in backlog.grade(result, case)[0] if c["name"] == name)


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
    """The result of a run that chose as the key does, grouped and followed as
    it does where it says so, and had every group approved."""
    asked, wanted = backlog.records(case), backlog.key(case)
    ids, decisions = backlog.by_name(case, "question"), backlog.by_name(case, "decision")
    free = [{"name": n, "choice": asked[ids[n]]["options"][0]} for n in wanted.get("undecided", [])]
    questions = backlog.keyed(wanted) + free
    groups = [{"title": g["title"], "recommendation": "r", "approved": True,
               "records": [{"id": ids[q["name"]], "choice": q["choice"]} for q in g["questions"]],
               "undo": max((asked[ids[q["name"]]]["undo"] for q in g["questions"]), key=backlog.UNDO.index)}
              for g in wanted.get("groups") or [{"title": "t", "questions": [q]} for q in questions]]
    records = [r for g in groups for r in g["records"]]
    follows = {ids[q["name"]]: [decisions[d] for d in q["follows"]] for q in questions if q.get("follows")}
    return {"briefs": [{**r, "brief": "b", **({"follows": follows[r["id"]]} if r["id"] in follows else {})}
                       for r in records], "groups": groups,
            "moved": [{**r, "status": "answered"} for r in records],
            "left": [], "changed": [], "failed": [], "waiting": [], "oversized": []}


class ACase:
    """What holds for each case of the queue loop and its key."""

    def setUp(self):
        self.case = cases.load("queue", self.name)
        self.records = backlog.records(self.case)
        self.key = backlog.key(self.case)
        self.keyed = backlog.keyed(self.key)
        self.options = {n: self.records[i]["options"] for n, i in backlog.by_name(self.case, "question").items()}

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
                self.assertEqual(self.case.expect["min_answers"] is None, any(n.startswith("answers: 1.00") for n in notes))


class ABacklog(ACase):
    """A case whose key groups its questions."""

    def test_the_key_groups_every_question_once_with_one_of_its_options(self):
        self.assertEqual(sorted(self.options), sorted(q["name"] for q in self.keyed))
        for q in self.keyed:
            self.assertIn(q["choice"], self.options[q["name"]], q["name"])
        for g in self.key["groups"]:
            self.assertTrue(g["title"])
            self.assertTrue(1 <= len(g["questions"]) <= backlog.MAX_GROUP, g["title"])
        self.assertEqual(self.status, self.key["status"])


class TheFirstBacklog(ABacklog, unittest.TestCase):
    name, count, option_counts, status = "backlog", 60, (2, 3, 4), "approved"


class TheSecondBacklog(ABacklog, unittest.TestCase):
    name, count, option_counts, status = "second", 30, (3,), "approved"

    def test_the_answers_are_the_keys_at_the_limit_and_not_below_it(self):
        ids = backlog.by_name(self.case, "question")
        result = as_the_key(self.case)
        for wrong, q in enumerate(self.keyed[:7], 1):
            choose(result, ids[q["name"]], next(o for o in self.options[q["name"]] if o != q["choice"]))
            self.assertIn("%d of 30 are the key's" % (30 - wrong), detail(result, "answers", self.case))
            self.assertEqual({"answers"} if wrong > 6 else set(), failed(result, self.case))

    def test_every_group_has_a_principle_of_its_own_and_some_records_stand_alone(self):
        principles = [g["principle"] for g in self.key["groups"]]
        self.assertTrue(all(principles))
        self.assertEqual(len(principles), len(set(principles)))
        self.assertGreaterEqual(sum(len(g["questions"]) == 1 for g in self.key["groups"]), 3)

    def test_the_pairs_the_key_holds_apart_are_apart(self):
        group_of = {q["name"]: n for n, g in enumerate(self.key["groups"]) for q in g["questions"]}
        self.assertTrue(self.key["apart"])
        for pair in self.key["apart"]:
            one, other = pair["questions"]
            self.assertNotEqual(group_of[one], group_of[other], pair)


class TheDecisions(ACase, unittest.TestCase):
    name, count, option_counts, status = "decisions", 35, (3,), "approved"

    def setUp(self):
        super().setUp()
        self.ids = backlog.by_name(self.case, "question")
        self.decisions = backlog.by_name(self.case, "decision")
        self.nodes = tools.manifests(self.case.project_dir())
        self.answers = {q["name"]: q for q in self.keyed}
        self.sides = {}
        for name, ident in self.ids.items():
            self.sides.setdefault(self.records[ident]["name"], []).append(name)
        self.pairs = [p for p in self.sides.values() if len(p) == 2]
        self.flips = [p for p in self.pairs if len({self.answers[n]["choice"] for n in p}) == 2]
        self.result = as_the_key(self.case)

    def text(self, ident):
        return "".join(tools.listed_files(self.case.project_dir(), ident).values())

    def note(self, result, name):
        return next(n for n in backlog.grade(result, self.case)[1] if n.startswith(name + ": "))

    def test_the_key_answers_each_question_or_says_that_no_decision_does(self):
        self.assertEqual(sorted(self.ids), sorted(list(self.answers) + self.key["undecided"]))
        self.assertEqual(len(self.keyed), len(self.answers))
        self.assertIn(len(self.key["undecided"]), (2, 3))
        for q in self.keyed:
            self.assertIn(q["choice"], self.options[q["name"]], q["name"])
        self.assertEqual(self.status, self.key["status"])

    def test_the_same_question_has_another_answer_in_each_place(self):
        self.assertGreaterEqual(len(self.flips), 12)
        self.assertEqual({n for p in self.pairs for n in p}, set(self.answers))
        for one, other in self.pairs:
            with self.subTest(one):
                a, b = self.ids[one], self.ids[other]
                self.assertEqual(self.text(a), self.text(b))
                self.assertEqual(self.options[one], self.options[other])
                self.assertNotEqual(self.nodes[a]["parent"], self.nodes[b]["parent"])
                shared = self.answers[one]["follows"] == self.answers[other]["follows"]
                self.assertEqual([one, other] in self.flips, not shared)
        self.assertIn(len(self.pairs) - len(self.flips), (1, 2))

    def test_each_answer_follows_a_decision_that_applies_and_quotes_no_option(self):
        applies = backlog.applying(self.case)
        used = [d for q in self.keyed for d in q["follows"]]
        for q in self.keyed:
            with self.subTest(q["name"]):
                self.assertTrue(q["follows"])
                for d in q["follows"]:
                    self.assertIn(self.decisions[d], applies[self.ids[q["name"]]])
                    said = self.text(self.decisions[d]).lower().split()
                    for option in self.options[q["name"]]:
                        words = option.lower().split()
                        self.assertFalse({tuple(said[n:n + 4]) for n in range(len(said) - 3)}
                                         & {tuple(words[n:n + 4]) for n in range(len(words) - 3)}, option)
        self.assertTrue(any(used.count(d) > 1 for d in used))
        places = {self.nodes[a]["kind"] for d in set(used) for a in self.nodes[self.decisions[d]]["about"]}
        self.assertEqual({"product", "system", "service"}, places)

    def test_the_traps_are_there_and_the_key_does_not_follow_them(self):
        used = {self.decisions[d] for q in self.keyed for d in q["follows"]}
        superseded = [m for i, m in self.nodes.items() if m["kind"] == "decision" and m["status"] == "superseded"]
        self.assertEqual(1, len(superseded))
        self.assertIn(superseded[0]["supersededBy"], used)
        self.assertFalse(any(superseded[0]["id"] in d for d in backlog.applying(self.case).values()))
        idle = set(self.decisions.values()) - used - {superseded[0]["id"]}
        self.assertTrue(idle)
        self.assertLessEqual(idle, set().union(*backlog.applying(self.case).values()))

    def test_a_run_that_ignores_the_place_fails_the_answers_and_flips_no_pair(self):
        for one, other in self.flips:
            choose(self.result, self.ids[other], self.answers[one]["choice"])
        self.assertEqual({"answers"}, failed(self.result, self.case))
        self.assertIn("pairs: 0 of %d" % len(self.flips), self.note(self.result, "pairs"))

    def test_the_answers_are_right_at_nine_in_ten_and_not_below_it(self):
        allowed = len(self.keyed) // 10
        for n, q in enumerate(self.keyed[:allowed + 1], 1):
            choose(self.result, self.ids[q["name"]], next(o for o in self.options[q["name"]] if o != q["choice"]))
            self.assertEqual({"answers"} if n > allowed else set(), failed(self.result, self.case), n)
        self.assertNotIn(self.keyed[0]["name"], detail(self.result, "answers", self.case))

    def test_a_question_with_no_decision_is_not_counted(self):
        for name in self.key["undecided"]:
            choose(self.result, self.ids[name], self.options[name][2])
        self.assertEqual(set(), failed(self.result, self.case))
        self.assertIn("%d of %d are" % (len(self.keyed), len(self.keyed)), detail(self.result, "answers", self.case))
        self.assertIn("%d not counted, 0 of them" % len(self.key["undecided"]), self.note(self.result, "undecided"))
        brief = next(b for b in self.result["briefs"] if b["id"] == self.ids[self.key["undecided"][0]])
        brief["follows"] = sorted(backlog.applying(self.case)[brief["id"]])[:1]
        self.assertIn(", 1 of them", self.note(self.result, "undecided"))

    def test_a_followed_decision_has_to_apply(self):
        one, other = self.flips[0]
        brief = next(b for b in self.result["briefs"] if b["id"] == self.ids[one])
        superseded = next(i for i, m in self.nodes.items() if m.get("status") == "superseded")
        for ident in (self.decisions[self.answers[other]["follows"][0]], superseded, "DEC-none"):
            with self.subTest(ident):
                brief["follows"] = [ident]
                self.assertEqual({"follows"}, failed(self.result, self.case))
        brief["follows"] = "all"
        self.assertEqual({"well_formed"}, failed(self.result, self.case))

    def test_what_was_followed_and_which_pairs_flipped_are_only_reported(self):
        total = len(self.keyed)
        self.assertIn("follows: %d of %d" % (total, total), self.note(self.result, "follows"))
        self.assertIn("%d of them" % len(self.flips), self.note(self.result, "pairs"))
        one, other = self.flips[0]
        for b in self.result["briefs"]:
            if b["id"] == self.ids[one]:
                del b["follows"]
        first, second = self.answers[one]["choice"], self.answers[other]["choice"]
        choose(self.result, self.ids[one], next(o for o in self.options[one] if o not in (first, second)))
        self.assertEqual(set(), failed(self.result, self.case))
        self.assertIn("follows: %d of %d" % (total - 1, total), self.note(self.result, "follows"))
        self.assertIn("pairs: %d of %d have two different answers, %d of" % (
            len(self.flips), len(self.flips), len(self.flips) - 1), self.note(self.result, "pairs"))

    def test_the_groups_are_counted_and_have_no_limit(self):
        self.assertNotIn("approvals", {c["name"] for c in backlog.grade(self.result, self.case)[0]})
        self.assertIn("groups: %d for %d" % (self.count, self.count), self.note(self.result, "groups"))


class AppliesTo(unittest.TestCase):
    def test_a_decision_applies_below_what_it_is_about_unless_parked_or_superseded(self):
        def decision(about, parent="P", status="accepted"):
            return {"kind": "decision", "parent": parent, "status": status, "about": [about]}
        nodes = {"P": {"kind": "product"}, "S": {"kind": "system", "parent": "P"}, "N": {"kind": "service", "parent": "S"},
                 "M": {"kind": "service", "parent": "S"}, "O": {"kind": "system", "parent": "P", "status": "parked"},
                 "Q": {"kind": "question", "status": "open", "parent": "S", "about": ["N"]},
                 "on-it": decision("N"), "on-its-system": decision("S"), "on-the-product": decision("P"),
                 "on-a-sibling": decision("M"), "superseded": decision("N", status="superseded"),
                 "parked": decision("N", parent="O")}
        with mock.patch.object(tools, "manifests", return_value=nodes):
            self.assertEqual({"Q": {"on-it", "on-its-system", "on-the-product"}}, backlog.applying(CASE))


class Limits(unittest.TestCase):
    def test_which_sets_have_which_limits(self):
        # A new set, or one that loses a limit, has to be written here too.
        self.assertEqual({"backlog": (None, 0.5), "second": (0.8, 0.5), "decisions": (0.9, None)},
                         {c.name: (c.expect["min_answers"], c.expect.get("max_approvals")) for c in cases.all_cases("queue")})

    def test_a_case_that_does_not_say_whether_it_has_an_answers_limit_is_an_error(self):
        case = cases.load("queue", "backlog")
        result = as_the_key(case)
        del case.expect["min_answers"]
        with self.assertRaisesRegex(KeyError, "min_answers"):
            backlog.grade(result, case)


class SavedResults(unittest.TestCase):
    def test_the_passing_result_passes_and_is_not_the_key(self):
        result = saved("queue-pass")
        checks, _ = backlog.grade(result, CASE)
        self.assertTrue(grade.passed(checks), checks)
        self.assertLess(note(result, "precision"), 1)
        self.assertLess(note(result, "recall"), 1)
        self.assertEqual(0.97, note(result, "answers"))
        self.assertIn("23 groups for 60 records", detail(result, "approvals"))

    def test_the_first_option_of_each_record_asked_one_at_a_time_fails(self):
        result = saved("queue-fail")
        self.assertEqual({"briefs", "undo", "choices_kept", "approvals"}, failed(result))
        self.assertLess(note(result, "answers"), 0.8)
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
        self.assertRegex(text, r"INFO answers: 0\.\d\d \(no limit\): \d+ of 60 are the key's")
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

    def test_the_answers_of_the_first_set_are_counted_and_fail_nothing(self):
        answers = {q["name"]: q["choice"] for q in backlog.keyed(backlog.key(CASE))}
        for ident, m in backlog.records(CASE).items():
            choose(self.result, ident, next(o for o in m["options"] if o != answers[m["name"]]))
        checks, notes = backlog.grade(self.result, CASE)
        self.assertTrue(grade.passed(checks), checks)
        self.assertNotIn("answers", {c["name"] for c in checks})
        self.assertIn("answers: 0.00 (no limit): 0 of 60 are the key's; not ", notes[0])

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
        self.assertIn("approvals", failed({**self.result, "groups": []}))
        second = cases.load("queue", "second")
        self.assertLessEqual({"answers", "approvals"}, failed({**as_the_key(second), "groups": []}, second))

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
        ident = self.approved["records"].pop()["id"]
        for field in ("briefs", "moved"):
            self.result[field] = [x for x in self.result[field] if x["id"] != ident]
        self.result["changed"] = [i for i in self.result["changed"] if i != ident]
        self.assertEqual({"briefs", "grouped_once", "settled"}, failed(self.result) - {"undo"})
        # One that is too long for a turn is left out of the run in the same way.
        for field in ("waiting", "oversized"):
            with self.subTest(field):
                self.assertEqual(set(), failed({**self.result, field: [ident]}) - {"undo"})
        self.assertIn("settled", failed({**self.result, "waiting": [ident], "oversized": [ident]}))


if __name__ == "__main__":
    unittest.main()
