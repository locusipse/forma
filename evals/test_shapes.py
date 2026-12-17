"""The shape graders: what they read from the templates, the saved trials of
each shape, and one-change mutations of the passing ones."""
import os
import re
import shutil
import tempfile
import unittest
from unittest import mock

from . import cases, grade, shapes, tools

FIXTURES = os.path.join(os.path.dirname(os.path.abspath(__file__)), "fixtures")

# Each fixture and the checks that must fail on it (none: it passes).
EXPECTED = {
    "baseline-pass": set(),
    "baseline-fail": {"no_placeholders", "ids_resolve", "covered", "checked", "acyclic"},
    "checks-first-pass": set(),
    "checks-first-fail": {"ids_resolve", "traced", "covered", "checked", "fenced_checks"},
    "interview-pass": set(),
    "interview-fail": {"sections", "no_placeholders", "traced", "answers_kept", "open_decisions"},
    "lightweight-pass": set(),
    "lightweight-fail": {"sections", "no_placeholders", "traced"},
    "regenerative-pass": set(),
    "regenerative-fail": {"sections", "covered", "checked"},
    "spec-kit-pass": set(),
    "spec-kit-fail": {"covered", "acyclic"},
}
# Trials recorded from live runs of the shape skills, copied as they were
# written (machine paths removed from the reports), and the checks that must
# fail on each. All pass but the interview's: its assumption A4 is cited and
# never defined, while its review says every ID resolves.
LIVE = {
    "live-baseline-retry-command": set(),
    "live-checks-first-csv-sum": set(),
    "live-interview-quiet-hours": {"ids_resolve"},
    "live-lightweight-backup-quiet": set(),
    "live-regenerative-slugify": set(),
    "live-spec-kit-changelog-add": set(),
}
FEATURES = {"baseline": "retry-command", "checks-first": "csv-sum", "interview": "quiet-hours",
            "lightweight": "backup-quiet", "regenerative": "slugify", "spec-kit": "changelog-add"}


def failed(checks):
    return {c["name"] for c in checks if not c["ok"]}


def spec_dir(trial, shape):
    return os.path.join(trial, "after", "specs", FEATURES[shape], "v1")


class Fixtures(unittest.TestCase):
    def test_each_fixture_fails_exactly_the_checks_it_is_built_to(self):
        for name, expected in EXPECTED.items():
            with self.subTest(fixture=name):
                checks = grade.grade(os.path.join(FIXTURES, name))
                self.assertEqual(expected, failed(checks), checks)
                self.assertEqual(not expected, grade.passed(checks))

    def test_every_shape_has_a_passing_and_a_failing_fixture(self):
        for shape in cases.SHAPES:
            self.assertEqual({True, False}, {not EXPECTED[n] for n in EXPECTED if n.rsplit("-", 1)[0] == shape})

    def test_each_fixture_is_the_trial_of_a_case_of_its_shape(self):
        for name in EXPECTED:
            shape = name.rsplit("-", 1)[0]
            case, meta = grade.trials.read(os.path.join(FIXTURES, name))
            self.assertEqual((shape, FEATURES[shape]), (case.skill, case.name))
            self.assertEqual(FEATURES[shape], os.path.basename(os.path.dirname(shapes.spec_folder(
                os.path.join(FIXTURES, name, "after"), shape))))

    def test_a_shape_trial_has_no_graph_and_no_base(self):
        for name in EXPECTED:
            self.assertFalse(os.path.exists(os.path.join(FIXTURES, name, "after", "graph")))

    def test_every_passing_shape_fixture_runs_every_check_that_applies(self):
        names = {c["name"] for shape in cases.SHAPES for c in grade.grade(os.path.join(FIXTURES, shape + "-pass"))}
        self.assertEqual({"files", "sections", "no_placeholders", "provenance", "ids_defined", "ids_unique",
                          "ids_resolve", "traced", "covered", "checked", "shape", "finished_report",
                          "fenced_checks", "answers_kept", "open_decisions", "acyclic"}, names)


class LiveTrials(unittest.TestCase):
    """The trials of one live run of each shape skill, kept as they were
    written. The graders once failed four of them for reasons that were the
    graders'; these keep that from coming back."""

    def test_each_recorded_trial_fails_exactly_the_checks_it_should(self):
        for name, expected in LIVE.items():
            with self.subTest(fixture=name):
                checks = grade.grade(os.path.join(FIXTURES, name))
                self.assertEqual(expected, failed(checks), checks)

    def test_each_is_the_trial_of_a_case_of_its_shape_and_has_no_machine_path(self):
        for name in LIVE:
            shape = next(sh for sh in FEATURES if name.startswith("live-%s-" % sh) and name.endswith("-" + FEATURES[sh]))
            case, _ = grade.trials.read(os.path.join(FIXTURES, name))
            self.assertEqual((shape, FEATURES[shape]), (case.skill, case.name))
            for root, _, files in os.walk(os.path.join(FIXTURES, name)):
                for f in files:
                    with open(os.path.join(root, f), encoding="utf-8") as fh:
                        self.assertNotIn("/Users/", fh.read(), os.path.join(root, f))

    def test_the_interview_fails_for_the_id_it_cites_and_never_defines(self):
        checks = grade.grade(os.path.join(FIXTURES, "live-interview-quiet-hours"))
        detail = [c["detail"] for c in checks if c["name"] == "ids_resolve"][0]
        self.assertIn("A4", detail)
        self.assertNotIn("A1", detail)


class FollowsTheTemplates(unittest.TestCase):
    """The files, sections and ID columns the graders use are the templates'."""

    def test_each_shape_has_templates_and_every_kind_has_its_column_in_one(self):
        for shape in cases.SHAPES:
            names = shapes.template_names(shape)
            self.assertTrue(names)
            for kind, (file, column, pattern) in shapes.KINDS[shape].items():
                with self.subTest(shape=shape, kind=kind):
                    self.assertIn(file, names)
                    headers = [shapes.norm(h) for t in shapes.template(shape, file).tables for h in t["header"]]
                    self.assertTrue(any(shapes.norm(column) in h for h in headers), headers)
                    re.compile(pattern)

    def test_the_rules_use_only_the_shapes_own_kinds(self):
        for shape, rules in shapes.RULES.items():
            kinds = set(shapes.KINDS[shape])
            used = {k for src, dst in rules["cites"] for k in (src, *dst)}
            used |= {k for pair in rules["linked"] + rules["reached"] for k in pair}
            used |= {rules["depends"]} if "depends" in rules else set()
            self.assertLessEqual(used, kinds, shape)
            self.assertEqual(set(shapes.KINDS), set(shapes.RULES))

    def test_every_template_has_sections_and_a_file_in_a_passing_fixture(self):
        for shape in cases.SHAPES:
            folder = spec_dir(os.path.join(FIXTURES, shape + "-pass"), shape)
            for name in shapes.template_names(shape):
                with self.subTest(shape=shape, template=name):
                    self.assertTrue(shapes.sections(shapes.template(shape, name)))
                    self.assertTrue(os.path.isfile(os.path.join(folder, name)))

    def test_every_template_of_the_skill_directory_is_listed_by_the_skill(self):
        for shape in cases.SHAPES:
            on_disk = set(os.listdir(os.path.join(shapes.SKILLS, shape, "templates")))
            self.assertEqual(on_disk, set(shapes.template_names(shape)))

    def test_a_section_added_to_a_template_is_required_of_the_documents(self):
        with tempfile.TemporaryDirectory() as tmp:
            shutil.copytree(shapes.SKILLS, os.path.join(tmp, "skills"))
            with open(os.path.join(tmp, "skills", "lightweight", "templates", "spec.md"), "a", encoding="utf-8") as f:
                f.write("\n## Rollback\n")
            with mock.patch.object(shapes, "SKILLS", os.path.join(tmp, "skills")):
                checks = grade.grade(os.path.join(FIXTURES, "lightweight-pass"))
        self.assertEqual({"sections"}, failed(checks))
        self.assertIn("Rollback", [c for c in checks if c["name"] == "sections"][0]["detail"])

    def test_a_heading_added_below_a_template_heading_does_not_fail_sections(self):
        for shape in cases.SHAPES:
            with self.subTest(shape=shape), tempfile.TemporaryDirectory() as tmp:
                folder = os.path.join(tmp, "spec")
                shutil.copytree(spec_dir(os.path.join(FIXTURES, shape + "-pass"), shape), folder)
                name = shapes.template_names(shape)[0]
                with open(os.path.join(folder, name), "a", encoding="utf-8") as f:
                    f.write("\n### Notes for the builder\n\nOne more line.\n\n## Another section\n\nText.\n")
                self.assertNotIn("sections", failed(shapes.check_documents(shape, folder)))

    def test_a_renamed_template_heading_fails_sections(self):
        with tempfile.TemporaryDirectory() as tmp:
            folder = os.path.join(tmp, "spec")
            shutil.copytree(spec_dir(os.path.join(FIXTURES, "lightweight-pass"), "lightweight"), folder)
            path = os.path.join(folder, "spec.md")
            with open(path, encoding="utf-8") as f:
                text = f.read()
            self.assertIn("## Requirements", text)
            with open(path, "w", encoding="utf-8") as f:
                f.write(text.replace("## Requirements", "## What it must do"))
            checks = shapes.check_documents("lightweight", folder)
        self.assertEqual({"sections"}, failed(checks))
        self.assertIn("Requirements", [c for c in checks if c["name"] == "sections"][0]["detail"])

    def test_a_template_file_added_is_required_of_the_documents(self):
        with tempfile.TemporaryDirectory() as tmp:
            shutil.copytree(shapes.SKILLS, os.path.join(tmp, "skills"))
            root = os.path.join(tmp, "skills", "lightweight")
            with open(os.path.join(root, "templates", "notes.md"), "w", encoding="utf-8") as f:
                f.write("# Notes\n\n## Notes\n")
            with open(os.path.join(root, "SKILL.md"), "a", encoding="utf-8") as f:
                f.write("\nAlso [notes.md](templates/notes.md).\n")
            with mock.patch.object(shapes, "SKILLS", os.path.join(tmp, "skills")):
                checks = grade.grade(os.path.join(FIXTURES, "lightweight-pass"))
        self.assertIn("files", failed(checks))

    def test_the_untouched_templates_are_a_failing_spec(self):
        for shape in cases.SHAPES:
            with self.subTest(shape=shape), tempfile.TemporaryDirectory() as tmp:
                for name in shapes.template_names(shape):
                    shutil.copy(os.path.join(shapes.SKILLS, shape, "templates", name), tmp)
                got = failed(shapes.check_documents(shape, tmp))
                self.assertLessEqual({"no_placeholders", "ids_defined", "provenance"}, got)
                self.assertNotIn("files", got)


class PublishedExample(unittest.TestCase):
    def test_the_lightweight_example_passes_the_template_checks(self):
        folder = os.path.join(tools.ROOT, "examples", "workspace-status", "v1")
        checks = shapes.check_documents("lightweight", folder)
        self.assertEqual(set(), failed(checks), checks)

    def test_the_baseline_versions_of_the_shopping_list_pass_the_template_checks(self):
        for version in ("v1", "v3"):
            with self.subTest(version=version):
                folder = os.path.join(tools.ROOT, "examples", "shopping-list", "specs", "shopping-list-export", version)
                checks = shapes.check_documents("baseline", folder)
                self.assertEqual(set(), failed(checks), checks)

    def test_the_lightweight_versions_of_the_shopping_list_pass_the_template_checks(self):
        for version in ("v2", "v4"):
            with self.subTest(version=version):
                folder = os.path.join(tools.ROOT, "examples", "shopping-list", "specs", "shopping-list-export", version)
                checks = shapes.check_documents("lightweight", folder)
                self.assertEqual(set(), failed(checks), checks)


class Ids(unittest.TestCase):
    def test_a_range_is_written_out(self):
        self.assertEqual(["TEST-1", "TEST-2", "TEST-3"], shapes.tokens("TEST-1 through TEST-3"))
        self.assertEqual(["PRD-R1", "PRD-R2", "PRD-R3"], shapes.tokens("PRD-R1 to PRD-R3"))
        self.assertEqual(["T-001", "T-002"], shapes.tokens("T-001–T-002"))
        self.assertEqual(["TEST-3", "TEST-1"], shapes.tokens("TEST-3 through TEST-1"))

    def test_a_range_may_use_two_dots_a_hyphen_or_a_shortened_second_id(self):
        self.assertEqual(["PRD-R1", "PRD-R2", "PRD-R3"], shapes.tokens("PRD-R1..PRD-R3"))
        self.assertEqual(["PRD-R1", "PRD-R2", "PRD-R3"], shapes.tokens("PRD-R1..R3"))
        self.assertEqual(["PRD-R1", "PRD-R2", "PRD-R3"], shapes.tokens("PRD-R1-PRD-R3"))
        self.assertEqual(["CHK-1", "CHK-2", "CHK-3"], shapes.tokens("CHK-1..3"))
        self.assertEqual(["OQ1", "OQ2", "OQ3"], shapes.tokens("OQ1-OQ3"))
        self.assertEqual(["PRD-R1", "PRD-R2", "PRD-R3"], shapes.tokens("PRD-R1 to R3"))

    def test_a_hyphen_between_two_different_ids_is_not_a_range(self):
        for text in ("A1-B3", "PRD-R1-TEST-3", "T-001-3", "PRD-R1-R3"):
            self.assertEqual(text, shapes.expand(text))

    def test_text_that_looks_like_an_id_but_is_not_cited_is_not_a_family_member(self):
        self.assertEqual(["UTF-8"], shapes.tokens("encode as UTF-8, then U+00E9 and fnord-12"))
        self.assertEqual("UTF-", shapes.prefix("UTF-8"))

    def test_the_spec_folder_is_the_one_with_most_of_the_files_and_the_latest_version(self):
        with tempfile.TemporaryDirectory() as tmp:
            for v, files in (("v1", ["spec.md"]), ("v2", ["spec.md"]), ("other", [])):
                os.makedirs(os.path.join(tmp, "specs", "x", v))
                for f in files:
                    open(os.path.join(tmp, "specs", "x", v, f), "w").close()
            self.assertEqual(os.path.join(tmp, "specs", "x", "v2"), shapes.spec_folder(tmp, "lightweight"))
            self.assertIsNone(shapes.spec_folder(tmp, "baseline"))

    def test_a_trial_with_no_document_fails_files(self):
        with tempfile.TemporaryDirectory() as tmp:
            shutil.copytree(os.path.join(FIXTURES, "baseline-pass"), os.path.join(tmp, "t"))
            shutil.rmtree(os.path.join(tmp, "t", "after"))
            os.makedirs(os.path.join(tmp, "t", "after"))
            self.assertEqual({"files"}, failed(grade.grade(os.path.join(tmp, "t"))))


class DefinitionsOfFreeKinds(unittest.TestCase):
    """What counts as a definition of a kind whose ID form no text fixes."""

    def defs(self, shape, files):
        docs = {name: shapes.Doc(name, text) for name, text in files.items()}
        return shapes.IDs(shape, docs)

    def test_an_open_question_in_the_clauses_file_is_not_a_clause(self):
        ids = self.defs("regenerative", {"clauses.md": (
            "| Clause ID | Source | Meaning |\n|---|---|---|\n| C1 | a | b |\n| C2 | c | d |\n\n"
            "- OQ1 (C1): is it so?\n- OQ2 (C2): and so?\n\n## C3 more\n")})
        self.assertEqual({"C1", "C2", "C3"}, ids.defs["clause"])

    def test_a_principle_cited_in_the_plan_is_not_a_design(self):
        ids = self.defs("spec-kit", {
            "constitution.md": "| Principle ID | Source | Constraint |\n|---|---|---|\n| P1 Offline | a | b |\n",
            "plan.md": ("| Design ID | Requirement ID | Principle | Choice |\n|---|---|---|---|\n"
                        "| D1 | PRD-R1 | P1 | x |\n\n- P1 Offline: D1.\n")})
        self.assertEqual({"D1"}, ids.defs["design"])
        self.assertEqual({"P1"}, ids.defs["principle"])
        self.assertEqual([], [k for k in ids.kind_of.get("P1", []) if k != "principle"])

    def test_without_a_table_the_prefix_is_free_but_another_kinds_column_still_wins(self):
        ids = self.defs("spec-kit", {
            "constitution.md": "| Principle ID | Source | Constraint |\n|---|---|---|\n| P1 | a | b |\n",
            "plan.md": "- P1 is cited here.\n- D1 a choice.\n"})
        self.assertEqual({"D1"}, ids.defs["design"])

    def test_a_lightweight_check_may_have_any_form_but_a_requirement(self):
        ids = self.defs("lightweight", {"spec.md": (
            "| Requirement ID | Source | Acceptance check ID and action | Expected |\n|---|---|---|---|\n"
            "| PRD-R1 | a | PRD-C1: run it | ok |\n| PRD-R2 | b | PRD-C2: run it | ok |\n\n"
            "- PRD-C3 (PRD-R1): a third.\n- PRD-R3: not a check.\n")})
        self.assertEqual({"PRD-C1", "PRD-C2", "PRD-C3"}, ids.defs["check"])
        self.assertEqual({"PRD-R1", "PRD-R2", "PRD-R3"}, ids.defs["requirement"])

    def test_a_cited_id_of_a_family_defined_only_as_list_items_still_needs_a_definition(self):
        docs = {"interview.md": shapes.Doc("interview.md",
                                           "| Decision ID | Q | A | R |\n|---|---|---|---|\n| D1 | q | a | r |\n\n- A1: one.\n- A2: two.\n"),
                "spec.md": shapes.Doc("spec.md", "| Requirement ID | Decision ID | Acceptance |\n|---|---|---|\n| PRD-R1 | D1 | A1, A4 ok |\n")}
        out = shapes.check_ids("interview", shapes.IDs("interview", docs), {})
        self.assertEqual("cited, never defined: A4", [c["detail"] for c in out if c["name"] == "ids_resolve"][0])


class Mutations(unittest.TestCase):
    """A copy of a passing fixture, changed one way: the named checks fail."""

    def setUp(self):
        self.tmp = tempfile.mkdtemp(prefix="forma-evals-test-")
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)

    def copy(self, shape):
        dest = tempfile.mkdtemp(dir=self.tmp)
        os.rmdir(dest)
        shutil.copytree(os.path.join(FIXTURES, shape + "-pass"), dest)
        return dest

    def edit(self, shape, file, old, new, everywhere=False):
        t = self.copy(shape)
        path = os.path.join(spec_dir(t, shape), file)
        with open(path, encoding="utf-8") as f:
            text = f.read()
        self.assertIn(old, text)
        with open(path, "w", encoding="utf-8") as f:
            f.write(text.replace(old, new) if everywhere else text.replace(old, new, 1))
        return t

    def assertFails(self, t, *names):
        checks = grade.grade(t)
        self.assertEqual(set(names), failed(checks) & set(names), checks)
        self.assertFalse(grade.passed(checks))

    # Files, sections and placeholders
    def test_a_missing_file(self):
        t = self.copy("baseline")
        os.remove(os.path.join(spec_dir(t, "baseline"), "tasks.md"))
        self.assertFails(t, "files")

    def test_a_missing_section(self):
        self.assertFails(self.edit("baseline", "tasks.md", "## Task graph", "## Graph of work"), "sections")

    def test_a_section_with_nothing_under_it(self):
        t = self.copy("lightweight")
        path = os.path.join(spec_dir(t, "lightweight"), "spec.md")
        with open(path, encoding="utf-8") as f:
            text = f.read()
        with open(path, "w", encoding="utf-8") as f:
            f.write(text[:text.index("## Review") + len("## Review")] + "\n")
        self.assertFails(t, "sections")

    def test_a_todo(self):
        self.assertFails(self.edit("baseline", "prd.md", "## Requirements and acceptance scenarios\n", "## Requirements and acceptance scenarios\n\nTODO list the rest.\n"), "no_placeholders")

    def test_an_angle_placeholder(self):
        self.assertFails(self.edit("interview", "spec.md", "## Review\n", "## Review\n\n<reviewer> checked it.\n"), "no_placeholders")

    def test_a_table_with_no_row(self):
        t = self.copy("baseline")
        path = os.path.join(spec_dir(t, "baseline"), "layout.md")
        with open(path, encoding="utf-8") as f:
            head = f.read().split("| LAY-1")[0]
        with open(path, "w", encoding="utf-8") as f:
            f.write(head)
        self.assertFails(t, "no_placeholders", "ids_defined")

    def test_an_empty_cell(self):
        self.assertFails(self.edit("spec-kit", "constitution.md", "| S1, offline |", "| |"), "no_placeholders")

    def test_the_template_header_repeated_as_a_row(self):
        self.assertFails(self.edit("regenerative", "clauses.md", "| CL-8 |", "| Clause ID | Source passage or decision | Meaning |\n| CL-8 |"), "no_placeholders")

    def test_a_first_document_that_does_not_say_which_shape_or_version(self):
        self.assertFails(self.edit("baseline", "prd.md", "Baseline v1.", "Draft."), "provenance")
        self.assertFails(self.edit("baseline", "prd.md", "Baseline v1.", "Baseline."), "provenance")

    # IDs
    def test_an_id_cited_and_never_defined(self):
        self.assertFails(self.edit("baseline", "tasks.md", "(PRD-R1 through PRD-R5)", "(PRD-R1 through PRD-R9)"), "ids_resolve")

    def test_an_id_defined_as_two_kinds(self):
        self.assertFails(self.edit("spec-kit", "plan.md", "| DES-2 |", "| T-001 |"), "ids_unique")

    def test_a_kind_with_no_id(self):
        self.assertFails(self.edit("interview", "interview.md", "D-", "X ", everywhere=True), "ids_defined")

    def test_fewer_ids_than_the_case_asks_or_a_clause_gone(self):
        folder = spec_dir(os.path.join(FIXTURES, "regenerative-pass"), "regenerative")
        self.assertEqual(set(), failed(shapes.check_documents("regenerative", folder, {"min_ids": {"clause": 8}})))
        self.assertEqual({"ids_defined"}, failed(shapes.check_documents("regenerative", folder, {"min_ids": {"clause": 9}})))
        self.assertFails(self.edit("regenerative", "clauses.md", "| CL-8 | S1 item 8 | The result for a title never changes |\n", ""), "ids_resolve")

    # Tracing
    def test_a_design_that_cites_no_requirement(self):
        self.assertFails(self.edit("baseline", "tech-spec.md", "| TS-3 | PRD-R4 |", "| TS-3 | none |"), "traced")

    def test_a_requirement_with_no_check(self):
        self.assertFails(self.edit("lightweight", "spec.md", "TEST-4", "", everywhere=True), "covered", "checked")
        self.assertFails(self.edit("checks-first", "spec.md", "| PRD-R1 | S1, TEST-1 | The command prints the sum of the named column, found by header name | TEST-1 |",
                                   "| PRD-R1 | S1 | The command prints the sum of the named column, found by header name | none |"),
                         "traced", "checked")

    def test_a_check_for_no_requirement(self):
        t = self.edit("checks-first", "spec.md", "| PRD-R5 | S1, TEST-5 | An unknown column or a missing file exits 2 | TEST-5 |\n", "")
        self.assertFails(t, "covered")

    def test_a_requirement_without_an_acceptance_cell(self):
        self.assertFails(self.edit("interview", "spec.md", "| PRD-R2 | D-1 | When quiet hours end one summary notification appears that counts the held notifications. Expected: at 07:00 exactly one summary reads the held count |",
                                   "| PRD-R2 | D-1 | |"), "checked")

    def test_a_clause_no_requirement_takes_up(self):
        self.assertFails(self.edit("regenerative", "requirements.md", "| CL-7, CL-8 |", "| CL-7 |"), "covered")

    def test_a_unit_with_no_origin(self):
        self.assertFails(self.edit("regenerative", "units.md", "PRD-R1 through PRD-R5", "none"), "traced", "covered")

    def test_a_unit_with_no_check(self):
        cell = "`Crème Brûlée!` gives `creme-brulee`; `--a  b--` gives `a-b`; `***` gives `untitled`; a title of 80 letters with a space at character 60 gives 59 characters and no trailing hyphen"
        self.assertFails(self.edit("regenerative", "units.md", cell, "none"), "checked")
        self.assertFails(self.edit("regenerative", "units.md", cell, ""), "checked")

    def test_a_requirement_in_no_unit(self):
        t = self.edit("regenerative", "requirements.md", "| PRD-R5 | CL-7, CL-8 |",
                      "| PRD-R6 | CL-8 | A second requirement no unit takes up |\n| PRD-R5 | CL-7, CL-8 |")
        self.assertFails(t, "checked", "covered")
        self.assertIn("PRD-R6", [c["detail"] for c in grade.grade(t) if c["name"] == "checked"][0])

    def test_a_plan_choice_that_serves_no_requirement(self):
        self.assertFails(self.edit("spec-kit", "plan.md", "| DES-1 | PRD-R1, PRD-R2 |", "| DES-1 | none |"), "traced", "covered")

    def test_a_principle_no_choice_follows(self):
        self.assertFails(self.edit("spec-kit", "plan.md", "| PRIN-3 |", "| PRIN-1 |"), "covered")

    def test_a_requirement_no_task_names(self):
        self.assertFails(self.edit("spec-kit", "tasks.md", "| DES-1, PRD-R1, PRD-R2 |", "| DES-2, PRD-R3 |"), "covered")

    def test_a_scaffolding_task_with_no_check_of_its_own(self):
        # The skill asks that every check belongs to a task and every requirement
        # appears in one, not that every task cites a check.
        t = self.copy("baseline")
        path = os.path.join(spec_dir(t, "baseline"), "tasks.md")
        with open(path, encoding="utf-8") as f:
            lines = f.read().splitlines()
        row = next(i for i, l in enumerate(lines) if l.startswith("| T-001 |"))
        cols = lines[row].split("|")
        cols[-2] = " none; its checks belong to T-002 "
        lines[row] = "|".join(cols)
        with open(path, "w", encoding="utf-8") as f:
            f.write("\n".join(lines) + "\n")
        self.assertEqual(set(), failed(grade.grade(t)))

    def test_tasks_that_depend_on_each_other(self):
        self.assertFails(self.edit("baseline", "tasks.md", "| T-001 | none |", "| T-001 | T-002 |"), "acyclic")
        self.assertFails(self.edit("spec-kit", "tasks.md", "| T-001 | none |", "| T-001 | T-002 |"), "acyclic")

    # The case, the closing note
    def test_a_document_that_leaves_out_what_the_brief_names(self):
        self.assertFails(self.edit("spec-kit", "spec.md", "Unreleased", "Pending", everywhere=True), "shape")

    def test_checks_with_nothing_executable(self):
        t = self.edit("checks-first", "checks.md", "```sh\n", "")
        path = os.path.join(spec_dir(t, "checks-first"), "checks.md")
        with open(path, encoding="utf-8") as f:
            text = f.read().replace("cd / && rm -rf \"$d\"\n```\n", "cd / && rm -rf \"$d\"\n")
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)
        self.assertFails(t, "fenced_checks")

    def test_an_interview_that_loses_the_engineers_answer(self):
        self.assertFails(self.edit("interview", "interview.md", "quiet.toml", "the settings file", everywhere=True), "answers_kept")

    def test_an_interview_that_hides_the_open_question(self):
        self.assertFails(self.edit("interview", "interview.md", "- D-6 Whether urgent notifications bypass quiet hours.", "- D-6 Whether anything bypasses quiet hours."), "open_decisions")

    def test_an_interview_that_answers_what_was_not_answered(self):
        t = self.edit("interview", "interview.md",
                      "| D-6 | Do urgent notifications bypass quiet hours? | Not answered; the brief says the engineer has not thought about it | Whether anything bypasses quiet hours |",
                      "| D-6 | Do urgent notifications bypass quiet hours? | Urgent ones pass | None |")
        # The grader cannot tell an invented answer from a given one; it keeps the open section honest.
        self.assertEqual(set(), failed(grade.grade(t)))

    def test_no_report_or_one_that_names_another_folder(self):
        t = self.copy("baseline")
        os.remove(os.path.join(t, "report.md"))
        self.assertFails(t, "finished_report")
        t = self.copy("baseline")
        with open(os.path.join(t, "report.md"), "w", encoding="utf-8") as f:
            f.write("Finished.\n")
        self.assertFails(t, "finished_report")

    def test_grading_does_not_change_a_trial(self):
        t = os.path.join(FIXTURES, "baseline-pass")

        def tree(path):
            out = {}
            for root, _, files in os.walk(path):
                for name in files:
                    with open(os.path.join(root, name), "rb") as f:
                        out[os.path.join(root, name)] = f.read()
            return out
        before = tree(t)
        grade.grade(t)
        self.assertEqual(before, tree(t))


class ShapeCases(unittest.TestCase):
    def test_each_shape_has_a_case(self):
        for shape in cases.SHAPES:
            self.assertTrue(cases.all_cases(shape), shape)

    def test_each_case_has_a_brief_and_its_expectations(self):
        for c in cases.all_cases():
            if c.skill not in cases.SHAPES:
                continue
            with self.subTest(case=c.skill + "/" + c.name):
                self.assertTrue(c.task())
                self.assertIsNone(c.project_dir())
                self.assertTrue(c.expect["terms"])
                self.assertLessEqual(set(c.expect["min_ids"]), set(shapes.KINDS[c.skill]))

    def test_the_terms_a_case_expects_are_in_its_own_passing_fixture(self):
        for shape in cases.SHAPES:
            case = cases.all_cases(shape)[0]
            text = shapes.all_text(shapes.load(shape, spec_dir(os.path.join(FIXTURES, shape + "-pass"), shape)))
            for group in case.expect["terms"]:
                self.assertTrue(any(w.lower() in text for w in group), group)

    def test_the_cases_are_small_and_distinct(self):
        briefs = [c.task() for c in cases.all_cases() if c.skill in cases.SHAPES]
        self.assertEqual(len(briefs), len(set(briefs)))
        for b in briefs:
            self.assertLess(len(b.split()), 200)

    def test_the_interview_case_scripts_the_engineers_answers_and_leaves_one_question_out(self):
        c = cases.all_cases("interview")[0]
        self.assertGreaterEqual(len(c.answers), 4)
        for a in c.answers:
            self.assertTrue(a["ask"].endswith("?") and a["answer"])
        scripted = " ".join(a["answer"] + a["ask"] for a in c.answers).lower()
        for term in c.expect["open_terms"]:
            self.assertNotIn(term, scripted)
        for group in c.expect["answers_kept"]:
            self.assertTrue(any(w in " ".join(a["answer"] for a in c.answers).lower() for w in group), group)

    def test_only_the_interview_has_answers(self):
        for c in cases.all_cases():
            self.assertEqual(c.skill == "interview", bool(c.answers), c.name)


if __name__ == "__main__":
    unittest.main()
