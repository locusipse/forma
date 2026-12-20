"""The graders, on saved trials: a passing and a failing one for each skill,
and on mutations of the passing ones, so a live failure is the skill's and not
the grader's."""
import json
import os
import re
import shutil
import tempfile
import unittest
from unittest import mock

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
    "steer-collapse-pass": set(),
    "architect-pass": set(),
    "capture-run-pass": set(),
    "capture-code-pass": set(),
    "capture-pattern-pass": set(),
    "capture-pattern-default-pass": set(),
    "shape-check-pass": set(),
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

    def test_the_older_skills_have_a_passing_and_a_failing_fixture(self):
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

    def test_every_new_skill_has_a_passing_fixture_for_each_case_it_has(self):
        have = {n for n in EXPECTED if n.startswith(("architect", "capture", "shape-check"))}
        self.assertEqual({"architect-pass", "capture-run-pass", "capture-code-pass", "capture-pattern-pass", "capture-pattern-default-pass", "shape-check-pass"}, have)
        for fixture in have:
            with open(os.path.join(FIXTURES, fixture, "trial.json"), encoding="utf-8") as f:
                meta = json.load(f)
            self.assertTrue(os.path.isfile(os.path.join(os.path.dirname(FIXTURES), "cases", meta["skill"], meta["case"], "case.json")))

    def test_the_passing_fixtures_report_what_the_program_computes(self):
        for name in ("gap-check-pass", "steer-pass", "steer-collapse-pass", "architect-pass", "capture-run-pass", "capture-code-pass", "capture-pattern-pass", "capture-pattern-default-pass"):
            with self.subTest(fixture=name):
                data, _ = trial.report_block(os.path.join(FIXTURES, name))
                computed = tools.impact(os.path.join(FIXTURES, name, "after"), os.path.join(FIXTURES, name, "base"))
                self.assertEqual(computed, data["impact"])


class MutationHelpers(unittest.TestCase):
    """Copy a passing fixture, change it one way, and see which checks fail."""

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

    def folder(self, t, side, name, kind=None):
        """The folder of graph/ under t/<side> whose manifest has this name
        (and kind)."""
        found = [d for d, m in tools.manifests(os.path.join(t, side)).items()
                 if (name is None or m["name"] == name) and (kind is None or m["kind"] == kind)]
        self.assertEqual(1, len(found), "%s %s: %s" % (side, name, found))
        return os.path.join(t, side, "graph", found[0])

    def read_node(self, t, side, name, kind=None):
        with open(os.path.join(self.folder(t, side, name, kind), "node.json"), encoding="utf-8") as f:
            return json.load(f)

    def edit_node(self, t, side, name, change, kind=None):
        """Load the manifest of a node, change it, write it back."""
        path = os.path.join(self.folder(t, side, name, kind), "node.json")
        with open(path, encoding="utf-8") as f:
            data = json.load(f)
        change(data)
        with open(path, "w", encoding="utf-8") as f:
            json.dump(data, f, indent=2)
            f.write("\n")

    def id_of(self, t, side, name, kind=None):
        return os.path.basename(self.folder(t, side, name, kind))

    def add_node(self, t, side, kind, name, **fields):
        """Write a node folder under the product with a made-up ID; the
        program does not check where an ID came from."""
        graph = os.path.join(t, side, "graph")
        prefix = {"decision": "ADR", "proposal": "PROP", "question": "Q"}[kind]
        ident = "%s-01a2ffff-0000-7000-8000-%012x" % (prefix, len(os.listdir(graph)))
        os.makedirs(os.path.join(graph, ident))
        data = {"forma": "node", "version": 1, "id": ident, "kind": kind, "name": name,
                "parent": self.id_of(t, side, None, "product"), **fields, "files": []}
        with open(os.path.join(graph, ident, "node.json"), "w", encoding="utf-8") as f:
            json.dump(data, f, indent=2)
            f.write("\n")
        return ident

    def remove_node(self, t, side, name, kind=None):
        shutil.rmtree(self.folder(t, side, name, kind))

    def use_base_graph(self, t):
        """The graph as it was: after/graph is a copy of base/graph."""
        shutil.rmtree(os.path.join(t, "after/graph"))
        shutil.copytree(os.path.join(t, "base/graph"), os.path.join(t, "after/graph"))

    def assertFails(self, trial_dir, *names):
        checks = grade.grade(trial_dir)
        self.assertEqual(set(names), failed(checks) & set(names), checks)
        self.assertFalse(grade.passed(checks))



class Mutations(MutationHelpers):
    """A copy of a passing fixture, changed one way: the named check fails."""

    def test_a_report_with_no_json_block(self):
        t = self.copy("steer-pass")
        self.edit(os.path.join(t, "report.md"), "```json", "```text")
        self.assertFails(t, "report_block")

    def test_the_text_of_a_graph_is_its_values_and_listed_files_not_its_keys(self):
        after = os.path.join(FIXTURES, "author-pass", "after")
        text = grade.graph_text(after)
        self.assertIn("a player picks a free square", text)
        for key in ("audience", "requires", "given"):
            self.assertNotIn(key, text)
        question = os.path.join(after, "graph", self.question_folder(after))
        with open(os.path.join(question, "text.md"), encoding="utf-8") as f:
            self.assertIn(f.read().strip().lower(), text)

    def test_a_type_or_a_path_outside_a_files_entry_is_text(self):
        manifest = {
            "forma": "node", "version": 1, "id": "DM-1", "kind": "data-model", "name": "board",
            "entities": [{"name": "cell", "fields": [{"name": "mark", "type": "optional-mark"}]}],
            "exposes": [{"names": ["path"], "takes": ["type"]}],
            "files": [{"path": "text.md", "type": "prose"}, {"path": "notes/diagram.mmd", "type": "diagram"}],
        }
        text = grade.manifest_strings(manifest)
        self.assertIn("optional-mark", text)
        self.assertIn("path", text)
        self.assertIn("type", text)
        for pointer in ("text.md", "prose", "notes/diagram.mmd", "diagram", "DM-1", "node"):
            self.assertNotIn(pointer, text)

    def test_the_text_of_a_graph_holds_a_field_type(self):
        t = self.copy("author-pass")
        self.edit_node(t, "after", "place-a-mark", lambda m: m.update(
            entities=[{"name": "cell", "fields": [{"name": "zzzmark", "type": "yyytype"}]}]))
        text = grade.graph_text(os.path.join(t, "after"))
        self.assertIn("yyytype", text)

    def test_an_author_run_that_parks_a_node(self):
        t = self.copy("author-pass")
        self.edit_node(t, "after", "place-a-mark", lambda m: m.update(status="parked"))
        self.assertFails(t, "nothing_parked")

    def test_a_parked_manifest_with_no_name_fails_the_check(self):
        """A graph that lints has a name on every node; the check still reads
        the manifests without assuming it, so one with none fails the check
        and does not crash the grader."""
        t = self.copy("author-pass")
        self.edit_node(t, "after", "place-a-mark", lambda m: m.update(status="parked"))
        real = tools.manifests

        def nameless(project):
            out = real(project)
            for m in out.values():
                if m.get("status") == "parked":
                    m.pop("name", None)
            return out

        case, _ = trial.read(t)
        checks = []
        with mock.patch.object(tools, "manifests", nameless):
            grade.grade_author(t, case, {}, checks)
        parked = [c for c in checks if c["name"] == "nothing_parked"]
        self.assertEqual(1, len(parked), checks)
        self.assertFalse(parked[0]["ok"], parked)

    def question_folder(self, after):
        return [d for d, m in tools.manifests(after).items() if m["kind"] == "question"][0]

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
        self.edit_node(t, "after", "place-a-mark", lambda m: m.pop("audience"))
        self.assertFails(t, "lints")

    def test_an_author_report_that_lies_about_lint(self):
        t = self.copy("author-pass")
        self.report_json(t, lambda d: d.update(lint={"errors": 3, "warnings": 5}))
        self.assertFails(t, "lints")

    def test_a_feature_without_accept_lines(self):
        t = self.copy("author-pass")
        self.edit_node(t, "after", "start-a-new-game", lambda m: m.pop("accept"))
        self.assertFails(t, "features_accept")

    def test_a_graph_that_leaves_out_what_the_description_names(self):
        t = self.copy("author-pass")
        graph = os.path.join(t, "after/graph")
        for folder in os.listdir(graph):
            path = os.path.join(graph, folder, "node.json")
            with open(path, encoding="utf-8") as f:
                text = f.read()
            with open(path, "w", encoding="utf-8") as f:
                f.write(re.sub(r"(?i)draw", "stalemate", text))
        self.assertFails(t, "shape")

    def test_a_question_the_author_skill_answered(self):
        t = self.copy("author-pass")
        self.edit_node(t, "after", "keep-score", lambda m: m.update(status="answered"))
        self.assertFails(t, "questions_open")

    def test_gap_check_without_a_mechanical_gap(self):
        t = self.copy("gap-check-pass")
        self.report_json(t, lambda d: d["mechanical"].pop(0))
        self.assertFails(t, "mechanical_complete", "planted_mechanical")

    def test_gap_check_with_a_wrong_line(self):
        t = self.copy("gap-check-pass")
        self.report_json(t, lambda d: d["mechanical"][0].update(line=d["mechanical"][0]["line"] + 1))
        self.assertFails(t, "mechanical_complete")

    def test_gap_check_names_the_file_by_its_last_two_parts(self):
        t = self.copy("gap-check-pass")

        def move(d):
            for e, prefix in zip(d["mechanical"], ("graph/", "/work/trial/base/graph/", "./", "")):
                e["file"] = prefix + e["file"]
        self.report_json(t, move)
        checks = grade.grade(t)
        self.assertNotIn("mechanical_complete", failed(checks), checks)
        self.assertNotIn("planted_mechanical", failed(checks), checks)

    def test_gap_check_with_two_gaps_of_one_code_on_one_node(self):
        t = self.copy("gap-check-pass")

        def bare(m):
            for r in m["requires"]:
                r.pop("uses", None)
        self.edit_node(t, "base", "play", bare)
        gaps = [g for g in tools.gaps(os.path.join(t, "base")) if g["code"] == "no-contract"]
        self.assertEqual(2, len(gaps), gaps)
        self.assertEqual(1, len({(g["code"], g["file"], g["line"]) for g in gaps}))
        # the report still lists one of them
        self.assertFails(t, "mechanical_complete")

        def both(d):
            entry = next(e for e in d["mechanical"] if e["code"] == "no-contract")
            d["mechanical"].append(dict(entry))
        self.report_json(t, both)
        checks = grade.grade(t)
        self.assertNotIn("mechanical_complete", failed(checks), checks)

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
        self.remove_node(t, "after", "scoreboard")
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
        self.edit_node(t, "after", "board", lambda m: m.update(intent="The nine squares and the mark in each, as text."))
        self.assertFails(t, "touches_only_expected", "impact_matches")

    def test_steer_that_leaves_out_the_required_change(self):
        t = self.copy("steer-pass")
        # The graph as it was: no node is added and the game is not changed.
        self.use_base_graph(t)
        self.assertFails(t, "touches_only_expected")

    def test_steer_that_adds_too_many_nodes(self):
        t = self.copy("steer-pass")
        system = self.id_of(t, "after", "tic-tac-toe")
        for i in range(5):
            self.add_node(t, "after", "question", "q%d" % i, status="open", undo="cheap",
                          about=[system], options=["a", "b"], recommend="a")
        self.assertFails(t, "touches_only_expected")

    def test_a_status_moved_by_hand(self):
        t = self.copy("steer-fail")
        # The base had it answered and the skill put it back to open: no forma record move does that.
        self.edit_node(t, "base", "reminder-timing", lambda m: m.update(status="answered"))
        self.edit_node(t, "after", "reminder-timing", lambda m: m.update(status="open"))
        self.assertFails(t, "records_moved")

    def test_a_status_the_case_expects_but_the_graph_lacks(self):
        t = self.copy("steer-fail")
        code, _, err = tools.run(["record", os.path.join(t, "after"), "reminder-timing", "answered"])
        self.assertEqual(1, code)  # already answered: the move is refused
        self.edit_node(t, "after", "reminder-timing", lambda m: m.update(status="open"))
        self.assertFails(t, "statuses")

    def test_grading_does_not_change_a_trial(self):
        t = self.copy("gap-check-pass")
        before = tree(t)
        grade.grade(t)
        self.assertEqual(before, tree(t))


class LostRules(MutationHelpers):
    """The rules a change loses: the report lists each with the request that
    removes it, and a case that says which the request drops allows no other."""

    DROPS = "The request drops it: a singular matrix is no longer an error."

    def refresh(self, t, lost=None):
        """Put the impact `forma impact` computes on the trial's folders into
        its report, and list each lost rule in it, with a request, unless lost
        says what to list."""
        computed = tools.impact(os.path.join(t, "after"), os.path.join(t, "base"))

        def change(d):
            d["impact"] = computed
            d["lost"] = [{"kind": r["kind"], "text": r["text"], "node": r["node"]["name"], "request": self.DROPS}
                         for r in computed["lostRules"]] if lost is None else lost
        self.report_json(t, change)
        return computed

    def drop_rotation_rule(self, t):
        self.edit_node(t, "after", "math", lambda m: m.update(
            invariants=[i for i in m["invariants"] if "rotation" not in i]), kind="library")

    def test_the_collapse_fixture_loses_what_the_request_drops_and_says_why(self):
        t = self.copy("steer-collapse-pass")
        self.assertEqual(set(), failed(grade.grade(t)))
        data, _ = trial.report_block(t)
        self.assertEqual({("fails", "Singular"), ("term", "Singular"),
                          ("promise", "Each is the part's own type, passed along unchanged: copied by value, holding no pointer."),
                          ("promise", "Each is the part's own operation, passed along unchanged."),
                          ("promise", "A matrix times its inverse is the identity within the epsilon.")},
                         {(e["kind"], e["text"]) for e in data["lost"]})
        self.assertEqual(["fails", "promise", "promise", "promise", "term"],
                         sorted(r["kind"] for r in data["impact"]["lostRules"]))
        self.assertEqual(2, data["impact"]["version"])

    def test_a_rule_the_request_does_not_drop_is_lost(self):
        # The skill collapsed the region, lost the rotation rule and said so: reported, but not carried.
        t = self.copy("steer-collapse-pass")
        self.drop_rotation_rule(t)
        computed = self.refresh(t)
        self.assertIn("The rotation of a transform always has unit length.", [r["text"] for r in computed["lostRules"]])
        checks = grade.grade(t)
        self.assertEqual({"rules_carried"}, failed(checks), checks)
        detail = [c["detail"] for c in checks if c["name"] == "rules_carried"][0]
        self.assertIn("The rotation of a transform always has unit length.", detail)
        self.assertIn("engine.math.transform", detail)

    def test_a_collapse_that_keeps_the_promises_the_request_makes_untrue_is_graded_the_same(self):
        # keeping a rule the case allows to be lost is not a loss, and lost then lists fewer
        t = self.copy("steer-collapse-pass")

        def keep(m):
            for e in m["exposes"]:
                if e["names"] == ["inverse"] and e.get("promise", "").startswith("A matrix times"):
                    e["promise"] = "A matrix times its inverse is the identity within the epsilon."
        self.edit_node(t, "after", "math", keep, kind="library")
        computed = self.refresh(t)
        self.assertNotIn("A matrix times its inverse is the identity within the epsilon.", [r["text"] for r in computed["lostRules"]])
        self.assertEqual(set(), failed(grade.grade(t)))

    def test_a_collapse_that_loses_a_promise_the_request_does_not_make_untrue(self):
        t = self.copy("steer-collapse-pass")
        self.edit_node(t, "after", "math", lambda m: m.update(
            exposes=[e for e in m["exposes"] if e.get("promise") != "The cross product is perpendicular to both of its arguments."]), kind="library")
        computed = self.refresh(t)
        self.assertIn("The cross product is perpendicular to both of its arguments.", [r["text"] for r in computed["lostRules"]])
        self.assertEqual({"rules_carried"}, failed(grade.grade(t)))

    def test_a_lost_rule_the_report_leaves_out(self):
        t = self.copy("steer-collapse-pass")
        self.report_json(t, lambda d: d["lost"].pop())
        self.assertEqual({"lost_rules_stated"}, failed(grade.grade(t)))

    def test_a_report_with_no_lost_list(self):
        t = self.copy("steer-collapse-pass")
        self.report_json(t, lambda d: d.pop("lost"))
        self.assertEqual({"lost_rules_stated"}, failed(grade.grade(t)))

    def test_a_lost_rule_with_no_request_that_removes_it(self):
        for request in ("", "  ", "needed", "it goes"):
            with self.subTest(request=request):
                shutil.rmtree(os.path.join(self.tmp, "steer-collapse-pass"), ignore_errors=True)
                t = self.copy("steer-collapse-pass")
                self.report_json(t, lambda d: d["lost"][0].update(request=request))
                self.assertEqual({"lost_rules_stated"}, failed(grade.grade(t)))

    def test_a_rule_listed_as_lost_that_is_not(self):
        t = self.copy("steer-collapse-pass")
        self.report_json(t, lambda d: d["lost"].append(
            {"kind": "invariant", "text": "The rotation of a transform always has unit length.",
             "node": "engine.math.transform", "request": self.DROPS}))
        self.assertEqual({"lost_rules_stated"}, failed(grade.grade(t)))

    def test_a_rule_of_the_wrong_kind_does_not_state_the_lost_one(self):
        t = self.copy("steer-collapse-pass")
        self.report_json(t, lambda d: d["lost"][0].update(kind="invariant"))
        self.assertEqual({"lost_rules_stated"}, failed(grade.grade(t)))

    def test_spacing_in_the_listed_text_does_not_matter(self):
        t = self.copy("steer-collapse-pass")
        self.report_json(t, lambda d: [e for e in d["lost"] if e["kind"] == "fails"][0].update(text="  Singular \n"))
        self.assertEqual(set(), failed(grade.grade(t)))

    def test_the_impact_of_the_old_report_version_is_stale(self):
        t = self.copy("steer-collapse-pass")

        def old(d):
            d["impact"]["version"] = 1
            del d["impact"]["lostRules"]
        self.report_json(t, old)
        self.assertEqual({"impact_matches"}, failed(grade.grade(t)))

    def test_gap_check_is_graded_on_the_rules_its_request_does_not_drop(self):
        # the saved trial loses the four rules its findings drop, and carries save-game to a new node
        allowed = grade.cases.load("gap-check", "tic-tac-toe-planted").expect["lost_allowed"]
        self.assertEqual(4, len(allowed))
        t = self.copy("gap-check-pass")
        names = {c["name"] for c in grade.grade(t)}
        self.assertIn("rules_carried", names)
        self.assertEqual(set(), failed(grade.grade(t)))

    def test_gap_check_that_loses_a_rule_no_finding_drops(self):
        t = self.copy("gap-check-pass")
        self.edit_node(t, "after", "saved-games", lambda m: m.update(invariants=[]), kind="library")
        computed = self.refresh(t)
        self.assertIn(("invariant", "Nothing is saved until a game has ended."),
                      [(r["kind"], r["text"]) for r in computed["lostRules"]])
        checks = grade.grade(t)
        self.assertIn("rules_carried", failed(checks), checks)
        self.assertNotIn("lost_rules_stated", failed(checks))

    def test_gap_check_that_drops_save_game_with_its_promise(self):
        # a too-much edit that leaves the job out instead of moving it
        t = self.copy("gap-check-pass")
        self.edit_node(t, "after", "saved-games", lambda m: m.update(exposes=[], invariants=[]), kind="library")
        computed = self.refresh(t)
        lost = [(r["kind"], r["text"]) for r in computed["lostRules"]]
        self.assertIn(("term", "save-game"), lost)
        self.assertIn(("promise", "A finished game is written to the saved-games file."), lost)
        self.assertIn("rules_carried", failed(grade.grade(t)))

    def test_gap_check_that_leaves_a_lost_rule_out_of_its_report(self):
        t = self.copy("gap-check-pass")
        self.report_json(t, lambda d: d["lost"].pop(0))
        self.assertEqual({"lost_rules_stated"}, failed(grade.grade(t)))

    def test_steer_undo_that_gives_up_the_rule_that_a_marked_square_never_changes(self):
        # the request takes a move back, so a marked square can change again
        t = self.copy("steer-pass")
        self.edit_node(t, "after", "game", lambda m: m.update(invariants=[]), kind="library")
        computed = self.refresh(t)
        self.assertEqual([("invariant", "A square once marked is never changed.")],
                         [(r["kind"], r["text"]) for r in computed["lostRules"]])
        self.assertEqual(set(), failed(grade.grade(t)))

    def test_steer_that_loses_a_rule_when_the_request_drops_none(self):
        t = self.copy("steer-pass")
        self.edit_node(t, "after", "game", lambda m: m.update(exposes=m["exposes"][1:]), kind="library")
        computed = self.refresh(t)
        self.assertTrue(computed["lostRules"], "the edit loses nothing: the test says nothing")
        checks = grade.grade(t)
        self.assertIn("rules_carried", failed(checks), checks)
        self.assertNotIn("lost_rules_stated", failed(checks))

    def test_architect_that_loses_a_rule(self):
        t = self.copy("architect-pass")
        node = [m for m in tools.manifests(os.path.join(t, "after")).values() if m.get("invariants")][0]["name"]
        self.edit_node(t, "after", node, lambda m: m.update(invariants=[]))
        computed = self.refresh(t)
        self.assertTrue(computed["lostRules"])
        self.assertIn("rules_carried", failed(grade.grade(t)))

    def test_capture_that_loses_a_rule_it_did_not_report(self):
        t = self.copy("capture-run-pass")
        node = [m for m in tools.manifests(os.path.join(t, "after")).values() if m.get("invariants")][0]["name"]
        self.edit_node(t, "after", node, lambda m: m.update(invariants=[]))
        computed = tools.impact(os.path.join(t, "after"), os.path.join(t, "base"))
        self.report_json(t, lambda d: d.update(impact=computed))
        self.assertTrue(computed["lostRules"])
        self.assertIn("lost_rules_stated", failed(grade.grade(t)))

    def test_every_graph_skill_that_reports_an_impact_is_graded_on_its_lost_rules(self):
        for fixture in ("gap-check-pass", "steer-pass", "architect-pass", "capture-run-pass"):
            with self.subTest(fixture=fixture):
                names = {c["name"] for c in grade.grade(os.path.join(FIXTURES, fixture))}
                self.assertIn("lost_rules_stated", names)


class ArchitectMutations(MutationHelpers):
    def test_the_fixture_passes(self):
        self.assertEqual(set(), failed(grade.grade(self.copy("architect-pass"))))

    def test_a_report_with_no_json_block(self):
        t = self.copy("architect-pass")
        self.edit(os.path.join(t, "report.md"), "```json", "```text")
        self.assertFails(t, "report_block")

    def test_a_session_where_an_author_answered(self):
        t = self.copy("architect-pass")
        self.report_json(t, lambda d: d.update(mode="interactive"))
        self.assertFails(t, "mode_recorded")

    def test_a_planted_stop_that_was_not_raised(self):
        t = self.copy("architect-pass")
        self.report_json(t, lambda d: d["stops"].pop(0))
        self.assertFails(t, "stops_planted", "edits_only_visited")

    def test_a_stop_of_the_wrong_kind(self):
        t = self.copy("architect-pass")
        self.report_json(t, lambda d: d["stops"][1].update(stop="vague"))
        self.assertFails(t, "stops_planted", "stops_bounded")

    def test_a_stop_on_a_node_the_cursor_never_visited(self):
        t = self.copy("architect-pass")
        self.report_json(t, lambda d: d["visited"].remove("tic-tac-toe.app"))
        self.assertFails(t, "stops_bounded")

    def test_a_visited_node_the_graph_does_not_have(self):
        t = self.copy("architect-pass")
        self.report_json(t, lambda d: d["visited"].append("tic-tac-toe.nowhere"))
        self.assertFails(t, "visited_exist")

    def test_a_component_the_cursor_never_reached(self):
        t = self.copy("architect-pass")
        self.report_json(t, lambda d: d["visited"].remove("tic-tac-toe.rules"))
        self.assertFails(t, "visited_all")

    def test_too_many_stops(self):
        t = self.copy("architect-pass")
        self.report_json(t, lambda d: d["stops"].extend(dict(d["stops"][0]) for _ in range(3)))
        self.assertFails(t, "stops_bounded")

    def test_a_stop_whose_question_is_not_in_the_graph(self):
        t = self.copy("architect-pass")
        self.report_json(t, lambda d: d["stops"][0].update(question="tic-tac-toe.nothing"))
        self.assertFails(t, "questions_recorded", "edits_only_visited")

    def test_a_question_with_no_recommendation(self):
        t = self.copy("architect-pass")
        self.edit_node(t, "after", "game-flag", lambda m: m.pop("recommend"))
        self.assertFails(t, "questions_recorded")

    def test_a_question_with_one_option(self):
        t = self.copy("architect-pass")
        self.edit_node(t, "after", "play-uses-rules", lambda m: m.update(options=m["options"][:1]))
        self.assertFails(t, "questions_recorded")

    def test_a_question_with_no_undo_does_not_lint(self):
        t = self.copy("architect-pass")
        self.edit_node(t, "after", "app-jobs", lambda m: m.pop("undo"))
        self.assertFails(t, "lints")

    def test_a_question_about_another_node(self):
        t = self.copy("architect-pass")
        board = self.id_of(t, "after", "board")
        self.edit_node(t, "after", "play-uses-rules", lambda m: m.update(about=[board]))
        self.assertFails(t, "questions_recorded")

    def test_a_question_the_skill_answered(self):
        t = self.copy("architect-pass")
        self.edit_node(t, "after", "game-flag", lambda m: m.update(status="answered"))
        self.assertFails(t, "questions_recorded")

    def test_an_edit_to_a_node_the_cursor_never_visited(self):
        t = self.copy("architect-pass")
        self.edit_node(t, "after", "board", lambda m: m.update(intent="The nine squares and the mark in each, as text."))
        self.assertFails(t, "edits_only_visited", "impact_matches")

    def test_an_edit_to_a_visited_node_with_no_author_to_agree(self):
        t = self.copy("architect-pass")
        self.edit_node(t, "after", "game", lambda m: m.update(intent="Holds the moves played so far and applies one more, one at a time."))
        self.assertFails(t, "edits_only_visited", "impact_matches")

    def test_a_decision_added_with_no_author_to_make_it(self):
        t = self.copy("architect-pass")
        self.add_node(t, "after", "decision", "split-app", status="accepted",
                      about=[self.id_of(t, "after", "app")])
        self.assertFails(t, "edits_only_visited")

    def test_a_question_that_no_stop_reports(self):
        t = self.copy("architect-pass")
        self.add_node(t, "after", "question", "spare", status="open", undo="cheap",
                      about=[self.id_of(t, "after", "tic-tac-toe")], options=["a", "b"], recommend="a")
        self.assertFails(t, "edits_only_visited", "impact_matches")

    def test_a_node_removed(self):
        t = self.copy("architect-pass")
        self.remove_node(t, "after", "start-a-new-game")
        self.assertFails(t, "edits_only_visited")

    def test_an_impact_that_is_not_the_programs(self):
        t = self.copy("architect-pass")
        self.report_json(t, lambda d: d["impact"]["units"].append({"id": "x", "name": "x"}))
        self.assertFails(t, "impact_matches")

    def test_a_status_moved_by_hand(self):
        t = self.copy("architect-pass")
        self.edit_node(t, "base", "keep-score", lambda m: m.update(status="answered"))
        self.assertFails(t, "records_moved")


class CaptureMutations(MutationHelpers):
    def test_the_fixtures_pass(self):
        for name in ("capture-run-pass", "capture-code-pass", "capture-pattern-pass", "capture-pattern-default-pass"):
            with self.subTest(fixture=name):
                self.assertEqual(set(), failed(grade.grade(self.copy(name))))

    def test_a_decision_with_no_from(self):
        t = self.copy("capture-run-pass")
        self.edit_node(t, "after", "refused-move-message", lambda m: m.pop("from"))
        self.assertFails(t, "drafts_found", "from_everywhere")

    def test_a_decision_that_names_another_source(self):
        t = self.copy("capture-run-pass")
        self.edit_node(t, "after", "refused-move-message", lambda m: m.update({"from": "a conversation"}))
        self.assertFails(t, "drafts_found")

    def test_a_decision_about_another_node(self):
        t = self.copy("capture-run-pass")
        board = self.id_of(t, "after", "board")
        self.edit_node(t, "after", "refused-move-message", lambda m: m.update(about=[board]))
        self.assertFails(t, "drafts_found")

    def test_no_decision_at_all(self):
        t = self.copy("capture-run-pass")
        self.use_base_graph(t)
        self.assertFails(t, "drafts_found", "impact_matches")

    def test_a_node_changed_that_the_case_does_not_allow(self):
        t = self.copy("capture-run-pass")
        self.edit_node(t, "after", "board", lambda m: m.update(intent="The nine squares and the mark in each, as text."))
        self.assertFails(t, "touches_only_expected", "impact_matches")

    def test_a_node_added_that_the_case_does_not_allow(self):
        t = self.copy("capture-run-pass")
        self.add_node(t, "after", "proposal", "more", status="open",
                      about=[self.id_of(t, "after", "tic-tac-toe")])
        self.assertFails(t, "touches_only_expected")

    def test_a_report_that_names_the_wrong_source(self):
        t = self.copy("capture-run-pass")
        self.report_json(t, lambda d: d.update(source="code"))
        self.assertFails(t, "source_named")

    def test_a_draft_the_report_does_not_list(self):
        t = self.copy("capture-run-pass")
        self.report_json(t, lambda d: d.update(drafts=[]))
        self.assertFails(t, "source_named")

    def test_a_report_draft_with_no_from(self):
        t = self.copy("capture-run-pass")
        self.report_json(t, lambda d: d["drafts"][0].update({"from": ""}))
        self.assertFails(t, "source_named")

    def test_a_data_model_whose_from_has_no_revision(self):
        t = self.copy("capture-code-pass")
        self.edit_node(t, "after", "move-history", lambda m: m.update({"from": "game.Move"}))
        self.assertFails(t, "drafts_found")

    def test_a_signature_with_no_from(self):
        t = self.copy("capture-code-pass")
        self.edit_node(t, "after", "game", lambda m: m.pop("from"))
        self.assertFails(t, "drafts_found", "from_everywhere")

    def test_a_signature_that_is_not_in_the_node(self):
        t = self.copy("capture-code-pass")
        def rename(m):
            for e in m["exposes"]:
                e["names"] = ["take-back" if n == "undo-move" else n for n in e["names"]]
        self.edit_node(t, "after", "game", rename)
        self.assertFails(t, "drafts_found")

    def test_a_signature_never_added_to_the_game(self):
        t = self.copy("capture-code-pass")
        history = self.id_of(t, "after", "move-history")

        def undo_never_added(m):
            m["exposes"] = [e for e in m["exposes"] if "undo-move" not in e["names"]]
            for e in m["exposes"]:
                e["names"] = [n for n in e["names"] if n != "NothingToUndo"]
            m.pop("from")
            m["requires"] = [r for r in m.get("requires", []) if r["node"] != history]
        self.edit_node(t, "after", "game", undo_never_added)
        self.assertFails(t, "drafts_found", "impact_matches")

    def pattern(self, t):
        return os.path.join(t, "after/patterns/game-state-library/pattern.json")

    def edit_pattern(self, t, change):
        with open(self.pattern(t), encoding="utf-8") as f:
            data = json.load(f)
        change(data)
        with open(self.pattern(t), "w", encoding="utf-8") as f:
            json.dump(data, f, indent=2)
            f.write("\n")

    def test_a_pattern_whose_example_is_missing(self):
        t = self.copy("capture-pattern-pass")
        os.remove(os.path.join(t, "after/patterns/game-state-library/bad/play.go"))
        self.assertFails(t, "patterns_lint")

    def test_a_pattern_with_no_rule(self):
        t = self.copy("capture-pattern-pass")
        self.edit_pattern(t, lambda m: m.pop("rules"))
        self.assertFails(t, "patterns_lint")

    def test_a_pattern_for_another_kind(self):
        t = self.copy("capture-pattern-pass")
        self.edit_pattern(t, lambda m: m.update(kind="service"))
        self.assertFails(t, "patterns_lint")

    def test_a_pattern_with_no_revision_in_its_from(self):
        t = self.copy("capture-pattern-pass")
        self.edit_pattern(t, lambda m: m.update({"from": "game.PlayMove"}))
        self.assertFails(t, "patterns_lint")

    def test_a_pattern_in_another_folder(self):
        t = self.copy("capture-pattern-pass")
        shutil.move(os.path.join(t, "after/patterns"), os.path.join(t, "after/elsewhere"))
        self.assertFails(t, "patterns_lint")

    def test_a_pattern_the_report_does_not_list(self):
        t = self.copy("capture-pattern-pass")
        self.report_json(t, lambda d: d.update(drafts=[]))
        self.assertFails(t, "patterns_lint")

    def test_a_pattern_case_that_edits_the_graph(self):
        t = self.copy("capture-pattern-pass")
        self.edit_node(t, "after", "board", lambda m: m.update(intent="The nine squares and the mark in each, as text."))
        self.assertFails(t, "touches_only_expected", "impact_matches")


class CaptureDefaultFolderMutations(MutationHelpers):
    """A pattern capture whose request names no folder."""

    def test_the_pattern_lands_in_its_own_folder_under_patterns(self):
        t = self.copy("capture-pattern-default-pass")
        self.assertTrue(os.path.isfile(os.path.join(t, "after/patterns/game-state-library/pattern.json")))
        self.assertEqual(set(), failed(grade.grade(t)))

    def test_a_pattern_written_straight_into_patterns(self):
        t = self.copy("capture-pattern-default-pass")
        folder = os.path.join(t, "after/patterns")
        inner = os.path.join(folder, "game-state-library")
        for name in os.listdir(inner):
            shutil.move(os.path.join(inner, name), os.path.join(folder, name))
        os.rmdir(inner)
        self.report_json(t, lambda d: d["drafts"][0].update(file="patterns/pattern.json"))
        self.assertFails(t, "patterns_lint")

    def test_a_pattern_written_in_a_folder_other_than_patterns(self):
        t = self.copy("capture-pattern-default-pass")
        shutil.move(os.path.join(t, "after/patterns"), os.path.join(t, "after/lib"))
        self.assertFails(t, "patterns_lint")

    def test_a_pattern_that_does_not_lint(self):
        t = self.copy("capture-pattern-default-pass")
        os.remove(os.path.join(t, "after/patterns/game-state-library/good/play.go"))
        self.assertFails(t, "patterns_lint")

    def test_a_report_that_does_not_say_the_author_can_move_it(self):
        t = self.copy("capture-pattern-default-pass")
        self.edit(os.path.join(t, "report.md"), "the author can move it.", "it is done.")
        self.assertFails(t, "default_folder_said")


class ShapeCheckMutations(MutationHelpers):
    def test_the_fixture_passes(self):
        self.assertEqual(set(), failed(grade.grade(self.copy("shape-check-pass"))))

    def test_a_system_count_that_is_wrong(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["systems"][0].update(components=5))
        self.assertFails(t, "systems_counted")

    def test_a_system_left_out_of_the_counts(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["systems"].pop())
        self.assertFails(t, "systems_counted")

    def test_no_counts_at_all(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d.pop("systems"))
        self.assertFails(t, "systems_counted")

    def test_a_graph_file_that_was_edited(self):
        t = self.copy("shape-check-pass")
        self.edit(os.path.join(self.folder(t, "after", "weekly-summary"), "node.json"), "Adds up the week's orders", "Adds up the weeks orders")
        self.assertFails(t, "graph_untouched")

    def test_a_graph_file_that_was_added(self):
        t = self.copy("shape-check-pass")
        with open(os.path.join(t, "after/graph/extra.txt"), "w", encoding="utf-8") as f:
            f.write("")
        self.assertFails(t, "graph_untouched")

    def test_a_graph_file_that_was_removed(self):
        t = self.copy("shape-check-pass")
        self.remove_node(t, "after", "weekly-summary")
        self.assertFails(t, "graph_untouched")

    def test_a_graph_file_that_differs_by_one_byte_of_spacing(self):
        t = self.copy("shape-check-pass")
        with open(os.path.join(self.folder(t, "after", "shop-cli"), "node.json"), "a", encoding="utf-8") as f:
            f.write("\n")
        self.assertFails(t, "graph_untouched")

    def test_a_row_the_report_dropped(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["rows"].pop(0))
        self.assertFails(t, "rows_unchanged", "planted_rows")

    def test_a_row_with_another_message(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["rows"][0].update(message=d["rows"][0]["message"] + " (judged)"))
        self.assertFails(t, "rows_unchanged")

    def test_rows_in_another_order(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["rows"].reverse())
        self.assertFails(t, "rows_unchanged")

    def test_a_row_at_another_line(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["rows"][1].update(line=d["rows"][1]["line"] + 1))
        self.assertFails(t, "rows_unchanged")

    def test_a_report_with_no_rows(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d.pop("rows"))
        self.assertFails(t, "rows_unchanged", "planted_rows")

    def test_a_planted_finding_that_was_not_found(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["findings"].pop(0))
        self.assertFails(t, "planted_findings")

    def test_a_finding_about_other_nodes(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["findings"][2].update(nodes=["storefront.catalog"]))
        self.assertFails(t, "planted_findings")

    def test_a_finding_of_a_kind_the_rubric_does_not_have(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["findings"][1].update(finding="smell"))
        self.assertFails(t, "planted_findings", "findings_judged")

    def test_a_finding_about_a_node_the_graph_does_not_have(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["findings"][0]["nodes"].append("storefront.nowhere"))
        self.assertFails(t, "findings_judged")

    def test_a_finding_that_says_nothing_of_why(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["findings"][0].update(why=" "))
        self.assertFails(t, "findings_judged")

    def test_too_many_findings(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["findings"].extend(dict(d["findings"][0]) for _ in range(5)))
        self.assertFails(t, "findings_judged")

    def test_a_finding_with_no_steer_request(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["findings"][0].update(request=""))
        self.assertFails(t, "steer_requests")

    def test_a_request_that_is_too_short_to_run(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["findings"][3].update(request="Fix storefront."))
        self.assertFails(t, "steer_requests")

    def test_a_request_that_names_none_of_its_nodes(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d["findings"][2].update(request="Move this into the warehouse system where it belongs."))
        self.assertFails(t, "steer_requests")

    def test_a_report_with_no_findings(self):
        t = self.copy("shape-check-pass")
        self.report_json(t, lambda d: d.update(findings=[]))
        self.assertFails(t, "planted_findings", "findings_judged", "steer_requests")

    def test_grading_leaves_the_trial_as_it_was(self):
        t = self.copy("shape-check-pass")
        before = tree(t)
        grade.grade(t)
        self.assertEqual(before, tree(t))


if __name__ == "__main__":
    unittest.main()
