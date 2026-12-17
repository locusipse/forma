"""The skill files: frontmatter, the steps each must name, the report each
describes. No model, no forma program."""
import json
import os
import re
import unittest

from . import tools, trial

PLUGIN = os.path.join(tools.ROOT, "plugins", "forma")
SKILLS = ("author", "gap-check", "steer")
SHAPES = ("baseline", "checks-first", "interview", "lightweight", "regenerative", "spec-kit")


def read(skill):
    with open(os.path.join(PLUGIN, "skills", skill, "SKILL.md"), encoding="utf-8") as f:
        return f.read()


def loop():
    with open(os.path.join(PLUGIN, "references", "graph-loop.md"), encoding="utf-8") as f:
        return f.read()


def frontmatter(text):
    m = re.match(r"---\n(.*?)\n---\n", text, re.S)
    assert m, "no frontmatter"
    return dict(line.split(": ", 1) for line in m.group(1).splitlines())


def json_blocks(text):
    return [json.loads(b) for b in trial.FENCE.findall(text)]


class SkillFiles(unittest.TestCase):
    def test_frontmatter_names_the_directory_and_describes_a_trigger(self):
        descriptions = set()
        for skill in SKILLS:
            with self.subTest(skill=skill):
                fm = frontmatter(read(skill))
                self.assertEqual({"name", "description"}, set(fm))
                self.assertEqual(skill, fm["name"])
                self.assertTrue(fm["description"].startswith("Use Forma "), fm["description"])
                self.assertLess(len(fm["description"]), 260)
                descriptions.add(fm["description"])
        self.assertEqual(len(SKILLS), len(descriptions))

    def test_descriptions_are_distinct_from_the_shape_skills(self):
        shapes = {frontmatter(read(s))["description"] for s in SHAPES}
        for skill in SKILLS:
            with self.subTest(skill=skill):
                description = frontmatter(read(skill))["description"]
                self.assertNotIn(description, shapes)
                self.assertRegex(description, r"graph")
                self.assertNotRegex(description, r"(?i)markdown")

    def test_each_skill_names_the_steps_of_the_loop(self):
        for skill in SKILLS:
            text = read(skill)
            for step in ("forma fmt", "forma lint", "forma impact", "forma record"):
                with self.subTest(skill=skill, step=step):
                    self.assertIn(step, text)

    def test_the_loop_edits_in_place_and_never_commits(self):
        text = loop()
        self.assertRegex(text, r"in place")
        self.assertRegex(text, r"never\s+commits")
        self.assertRegex(text, r"Never edit a status by hand")
        self.assertRegex(text, r"forma impact --json \. \"\$base\"")

    def test_each_skill_links_the_loop_and_the_format(self):
        for skill in SKILLS:
            with self.subTest(skill=skill):
                text = read(skill)
                self.assertIn("../../references/graph-loop.md", text)
                self.assertIn("../../references/graph-format.md", text)

    def test_the_loop_orders_base_fmt_lint_impact_record(self):
        text = loop()
        order = [text.index("**Make a base"), text.index("`forma fmt graph`"), text.index("**Lint.**"),
                 text.index("**Measure.**"), text.index("`forma record <ref> <status>`")]
        self.assertEqual(sorted(order), order)

    def test_the_graph_skills_are_not_shapes(self):
        for skill in SKILLS:
            self.assertFalse(os.path.isdir(os.path.join(PLUGIN, "skills", skill, "templates")))


class ReportFormat(unittest.TestCase):
    """The json block each skill shows is the one its grader reads."""

    def block(self, skill):
        blocks = json_blocks(read(skill))
        self.assertTrue(blocks, skill)
        return blocks[-1]

    def test_every_report_names_the_skill_the_base_and_the_lint_counts(self):
        for skill in SKILLS:
            with self.subTest(skill=skill):
                block = self.block(skill)
                self.assertEqual(skill, block["skill"])
                self.assertIn("base", block)
                self.assertEqual({"errors", "warnings"}, set(block["lint"]))

    def test_author_lists_what_it_wrote(self):
        self.assertLessEqual({"system", "components", "features", "questions"}, set(self.block("author")))

    def test_gap_check_lists_gaps_findings_and_impact(self):
        block = self.block("gap-check")
        self.assertLessEqual({"mechanical", "rubric", "impact"}, set(block))
        self.assertEqual({"code", "file", "line", "node", "edit"}, set(block["mechanical"][0]))
        self.assertEqual({"finding", "node", "edit"}, set(block["rubric"][0]))
        self.assertIn(block["rubric"][0]["finding"], ("vague", "too-much", "needs-children"))
        text = read("gap-check")
        for finding in ("vague", "too-much", "needs-children"):
            self.assertIn("`%s`" % finding, text)

    def test_steer_carries_the_impact_unchanged(self):
        block = self.block("steer")
        self.assertLessEqual({"request", "touched", "impact"}, set(block))
        self.assertIn("unchanged", read("steer"))


if __name__ == "__main__":
    unittest.main()
