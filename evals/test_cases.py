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
                self.assertEqual(c.skill in ("gap-check", "steer", "architect", "capture", "shape-check"),
                                 c.project_dir() is not None)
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
                self.assertEqual(set(c.inputs), set(os.listdir(os.path.join(tmp, "inputs"))) if c.inputs else set())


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


def accept_text(a):
    """An accept line as forma impact states it as a rule: its name, then its
    given, when and then."""
    parts = ["%s %s" % (word, ", ".join(a[word])) for word in ("given", "when", "then") if a.get(word)]
    return a["name"] + ":" + " " + "; ".join(parts) if parts else a["name"]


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

    def test_the_rules_a_case_allows_to_be_lost_are_rules_of_its_graph(self):
        kinds = {"invariant", "accept", "promise", "budget", "fails", "term"}
        for c in cases.all_cases():
            if c.skill not in ("gap-check", "steer", "architect", "capture") or "lost_allowed" not in c.expect:
                continue
            rules = set()
            for m in tools.manifests(c.project_dir()).values():
                rules |= {("invariant", " ".join(t.split())) for t in m.get("invariants", [])}
                rules |= {("accept", " ".join(accept_text(a).split())) for a in m.get("accept", [])}
                for e in m.get("exposes", []):
                    rules |= {("term", n) for n in e["names"]} | {("fails", f) for f in e.get("fails", [])}
                    if e.get("promise"):
                        rules.add(("promise", " ".join(e["promise"].split())))
                    if e.get("budget"):
                        rules.add(("budget", " ".join((e["budget"]["measure"] + " under " + e["budget"]["under"]).split())))
            for a in c.expect["lost_allowed"]:
                with self.subTest(case=c.name, rule=a):
                    self.assertIn(a["kind"], kinds)
                    self.assertIn((a["kind"], " ".join(a["text"].split())), rules)

    def test_every_steer_and_gap_check_case_says_which_rules_its_request_drops(self):
        without = {c.name for c in cases.all_cases() if c.skill in ("gap-check", "steer") and "lost_allowed" not in c.expect}
        self.assertEqual(set(), without)
        drop = cases.load("steer", "lending-drop-audit")
        self.assertEqual([("invariant", "Every change to a loan leaves one audit entry.")],
                         [(a["kind"], a["text"]) for a in drop.expect["lost_allowed"]])
        collapse = cases.load("steer", "game-engine-collapse-math")
        self.assertEqual([("fails", "Singular"), ("term", "Singular"),
                          ("promise", "Each is the part's own type, passed along unchanged: copied by value, holding no pointer."),
                          ("promise", "Each is the part's own operation, passed along unchanged."),
                          ("promise", "A matrix times its inverse is the identity within the epsilon.")],
                         [(a["kind"], a["text"]) for a in collapse.expect["lost_allowed"]])
        undo = cases.load("steer", "tic-tac-toe-undo")
        self.assertEqual([("invariant", "A square once marked is never changed.")],
                         [(a["kind"], a["text"]) for a in undo.expect["lost_allowed"]])
        self.assertEqual(["engine.math.matrix", "engine.math.transform", "engine.math.vector"],
                         sorted(collapse.expect["removed_required"]))

    def test_a_status_the_case_expects_is_a_move_forma_record_makes(self):
        for c in cases.all_cases("steer"):
            for ref, status in c.expect["statuses"].items():
                with self.subTest(case=c.name, record=ref):
                    node = tools.node(c.project_dir(), ref)
                    self.assertEqual("question", node["kind"])
                    self.assertEqual(("open", "answered"), (node["status"], status))


def by_last(project):
    return {n["name"].split(".")[-1]: n for n in tools.nodes(project)}


class ArchitectCases(unittest.TestCase):
    def test_the_case_the_check_asks_for_exists(self):
        self.assertIn("tic-tac-toe-stops", {c.name for c in cases.all_cases("architect")})

    def test_each_planted_stop_is_in_the_graph(self):
        for c in cases.all_cases("architect"):
            project = c.project_dir()
            names = by_last(project)
            self.assertEqual({"too-much", "no-contract", "flagged"}, {p["stop"] for p in c.expect["stops"]})
            for p in c.expect["stops"]:
                with self.subTest(case=c.name, stop=p["stop"]):
                    self.assertIn(p["node"], names)
                    if p["stop"] == "flagged":
                        self.assertTrue(tools.node(project, names[p["node"]]["id"])["flagged"])
                    if p["stop"] == "too-much":
                        self.assertGreaterEqual(len(tools.evals(project, names[p["node"]]["id"])), 1)

    def test_the_one_gap_is_the_edge_with_no_contract(self):
        for c in cases.all_cases("architect"):
            with self.subTest(case=c.name):
                rows = tools.gaps(c.project_dir())
                self.assertEqual(["no-contract"], [r["code"] for r in rows])
                self.assertIn("requires", rows[0]["message"])

    def test_the_graph_has_the_authors_taste_to_draw_on(self):
        for c in cases.all_cases("architect"):
            with self.subTest(case=c.name):
                kinds = {n["kind"] for n in tools.nodes(c.project_dir())}
                self.assertLessEqual({"decision", "question"}, kinds)


class ShapeCheckCases(unittest.TestCase):
    def test_the_case_the_check_asks_for_exists(self):
        self.assertIn("bookshop-planted", {c.name for c in cases.all_cases("shape-check")})

    def test_the_program_lists_exactly_the_planted_rows(self):
        for c in cases.all_cases("shape-check"):
            with self.subTest(case=c.name):
                rows = tools.shape(c.project_dir())
                planted = c.expect["planted_rows"]
                self.assertEqual({"orphan", "unlanded", "cross-system", "hub"}, {p["code"] for p in planted})
                self.assertEqual(sorted(p["code"] for p in planted), sorted(r["code"] for r in rows))
                for p in planted:
                    self.assertEqual(1, len([r for r in rows if r["code"] == p["code"] and p["contains"] in r["message"]]), p)

    def test_the_graph_has_no_gaps_to_confuse_the_rows_with(self):
        for c in cases.all_cases("shape-check"):
            self.assertEqual([], tools.gaps(c.project_dir()))

    def test_each_planted_finding_names_nodes_the_graph_has(self):
        for c in cases.all_cases("shape-check"):
            names = by_last(c.project_dir())
            found = set()
            for p in c.expect["planted_findings"]:
                with self.subTest(case=c.name, finding=p["finding"]):
                    for n in p["nodes_any"]:
                        self.assertIn(n, names)
                    found.add(p["finding"])
            self.assertEqual({"layering", "duplicate", "misplaced", "lopsided"}, found)

    def test_the_planted_lopsided_system_holds_most_of_the_components(self):
        for c in cases.all_cases("shape-check"):
            nodes = tools.nodes(c.project_dir())
            parts = [n["name"].split(".")[0] for n in nodes if n["kind"] in ("service", "library", "data-model", "command-line")]
            top = max(set(parts), key=parts.count)
            self.assertEqual("storefront", top)
            self.assertGreater(parts.count(top) * 2, len(parts))


class CaptureCases(unittest.TestCase):
    def test_the_cases_the_check_asks_for_exist(self):
        names = {c.name for c in cases.all_cases("capture")}
        self.assertLessEqual({"run-decision", "code-graph", "code-pattern", "code-pattern-default-folder"}, names)
        self.assertEqual({"run", "code"}, {c.expect["source"] for c in cases.all_cases("capture")})

    def test_each_input_is_a_file_the_task_names(self):
        for c in cases.all_cases("capture"):
            with self.subTest(case=c.name):
                self.assertTrue(c.inputs)
                for name in c.inputs:
                    self.assertTrue(os.path.isfile(os.path.join(c.path, "inputs", name)))
                    self.assertIn("inputs/" + name, c.task())

    def test_a_case_with_code_gives_its_revision_and_the_expected_froms_hold_it(self):
        for c in cases.all_cases("capture"):
            with self.subTest(case=c.name):
                if c.expect["source"] == "code":
                    self.assertTrue(c.revision)
                    self.assertIn(c.revision, c.task())
                    for d in c.expect["drafts"]:
                        self.assertIn(c.revision, d["from_contains"])
                else:
                    self.assertIsNone(c.revision)

    def test_a_node_a_draft_names_is_in_the_starting_graph_or_to_be_added(self):
        for c in cases.all_cases("capture"):
            names = by_last(c.project_dir())
            for d in c.expect["drafts"]:
                with self.subTest(case=c.name, draft=d):
                    if d.get("changed"):
                        self.assertIn(d["node"], names)
                    if "about" in d:
                        self.assertIn(d["about"], names)
                    if "kind" in d:
                        self.assertIn(d["kind"], c.expect["added_kinds"])

    def test_a_pattern_case_names_its_folder_and_allows_no_graph_edit(self):
        for c in cases.all_cases("capture"):
            if "patterns" in c.expect:
                with self.subTest(case=c.name):
                    self.assertEqual(0, c.expect["added_max"])
                    self.assertEqual([], c.expect["changed_allowed"])
                    if c.expect["patterns"].get("subfolder"):
                        self.assertIsNone(c.folder)
                        self.assertNotIn("patterns/", c.task())
                    else:
                        self.assertEqual(c.folder, c.expect["patterns"]["folder"])
                        self.assertIn(c.folder + "/", c.task())

    def test_one_pattern_case_names_no_folder(self):
        c = cases.load("capture", "code-pattern-default-folder")
        self.assertIsNone(c.folder)
        self.assertNotIn("folder", c.task())


if __name__ == "__main__":
    unittest.main()
