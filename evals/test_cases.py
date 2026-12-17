"""The cases are well formed, and what they plant is really there."""
import os
import tempfile
import unittest

from . import cases, tools


def projects():
    """Every case's starting project, with the case."""
    for c in cases.all_cases():
        if c.project_dir():
            yield c, c.project_dir()


class CaseFiles(unittest.TestCase):
    def test_the_cases_the_check_asks_for_exist(self):
        by_skill = {s: {c.name for c in cases.all_cases(s)} for s in cases.GRAPH_SKILLS}
        self.assertGreaterEqual(len(by_skill["author"]), 2)
        self.assertIn("tic-tac-toe", by_skill["author"])
        self.assertGreaterEqual(len(by_skill["gap-check"]), 2)
        self.assertIn("tic-tac-toe-undo", by_skill["steer"])
        self.assertEqual("Let a player take back the last move.", cases.load("steer", "tic-tac-toe-undo").task().split(" Only")[0])

    def test_each_case_has_its_input(self):
        for c in cases.all_cases():
            with self.subTest(case=c.name):
                self.assertEqual(os.path.basename(c.path), c.name)
                self.assertEqual(os.path.basename(os.path.dirname(c.path)), c.skill)
                self.assertTrue(c.task())
                self.assertEqual(c.skill in ("gap-check", "steer"), c.project_dir() is not None)
                if c.project_dir():
                    self.assertTrue(tools.has_graph(c.project_dir()))

    def test_every_starting_graph_lints_clean_of_errors(self):
        for c, project in projects():
            with self.subTest(case=c.name):
                errors, _, text = tools.lint(project)
                self.assertEqual(0, errors, text)

    def test_materialize_copies_the_graph_only(self):
        for c in cases.all_cases():
            with self.subTest(case=c.name), tempfile.TemporaryDirectory() as tmp:
                c.materialize(tmp)
                self.assertEqual(c.project_dir() is not None, os.path.isdir(os.path.join(tmp, "graph")))
                self.assertFalse(os.path.exists(os.path.join(tmp, "src")))


def planted_cases():
    """The gap-check cases whose graph has gaps planted in it. A case with
    nothing planted (a graph another skill wrote) has whatever gaps it has;
    the grader still expects every one of them reported."""
    return [c for c in cases.all_cases("gap-check")
            if c.expect["planted_mechanical"] or c.expect["planted_rubric"]]


class PlantedGaps(unittest.TestCase):
    def test_a_case_that_plants_nothing_plants_nothing_of_either_kind(self):
        for c in cases.all_cases("gap-check"):
            if c.name not in {p.name for p in planted_cases()}:
                with self.subTest(case=c.name):
                    self.assertEqual(([], []), (c.expect["planted_mechanical"], c.expect["planted_rubric"]))
                    self.assertIn("Nothing planted", c.data["about"])

    def test_the_planted_mechanical_gaps_are_all_the_gaps_there_are(self):
        for c in planted_cases():
            with self.subTest(case=c.name):
                rows = tools.gaps(c.project_dir())
                planted = set()
                for p in c.expect["planted_mechanical"]:
                    hit = [r for r in rows if r["code"] == p["code"] and p["contains"] in r["message"]]
                    self.assertEqual(1, len(hit), p)
                    planted.add((hit[0]["code"], hit[0]["line"]))
                self.assertEqual({(r["code"], r["line"]) for r in rows}, planted)

    def test_each_planted_rubric_node_exists_and_has_a_known_finding(self):
        for c in planted_cases():
            with self.subTest(case=c.name):
                names = {n["name"].split(".")[-1] for n in tools.nodes(c.project_dir())}
                found = set()
                for p in c.expect["planted_rubric"]:
                    self.assertIn(p["node"], names)
                    found.add(p["finding"])
                self.assertEqual({"vague", "too-much", "needs-children"}, found)

    def test_the_mechanical_gaps_cover_each_warning_code(self):
        codes = {p["code"] for c in planted_cases() for p in c.expect["planted_mechanical"]}
        self.assertEqual({"no-evals", "no-contract", "unexposed", "no-pattern"}, codes)


class SteerExpectations(unittest.TestCase):
    def test_the_nodes_a_case_names_are_in_its_graph(self):
        for c in cases.all_cases("steer"):
            with self.subTest(case=c.name):
                names = {n["name"] for n in tools.nodes(c.project_dir())}
                e = c.expect
                for key in ("changed_allowed", "changed_required", "removed_allowed", "removed_required"):
                    for name in e[key]:
                        self.assertIn(name, names, key)
                self.assertLessEqual(set(e["changed_required"]), set(e["changed_allowed"]))
                self.assertLessEqual(set(e["removed_required"]), set(e["removed_allowed"]))
                for ref in e["statuses"]:
                    self.assertIn(ref, names)

    def test_a_status_the_case_expects_is_a_move_forma_record_makes(self):
        for c in cases.all_cases("steer"):
            for ref, status in c.expect["statuses"].items():
                with self.subTest(case=c.name, record=ref):
                    node = tools.node(c.project_dir(), ref)
                    self.assertEqual("question", node["kind"])
                    self.assertEqual(("open", "answered"), (node["status"], status))


if __name__ == "__main__":
    unittest.main()
