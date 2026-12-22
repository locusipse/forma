import json
from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[1]
PLUGIN = ROOT / "plugins/forma"
SHAPES = {"baseline", "lightweight", "checks-first", "interview", "spec-kit", "regenerative"}
GRAPH_SKILLS = {"author", "gap-check", "steer", "architect", "capture", "shape-check", "queue"}


class Package(unittest.TestCase):
    def test_catalog_resolves_to_matching_host_manifests(self):
        catalog = json.loads((ROOT / ".claude-plugin/marketplace.json").read_text())
        entry, = catalog["plugins"]
        self.assertEqual(PLUGIN, (ROOT / entry["source"]).resolve())
        for name in ("plugin.json", ".claude-plugin/plugin.json", ".codex-plugin/plugin.json"):
            manifest = json.loads((PLUGIN / name).read_text())
            self.assertEqual(entry["name"], manifest["name"])
            self.assertEqual("0.6.0", manifest["version"])

    def test_each_discovered_skill_reaches_its_templates_and_protocol(self):
        skills = list((PLUGIN / "skills").glob("*/SKILL.md"))
        self.assertEqual(SHAPES | GRAPH_SKILLS, {p.parent.name for p in skills})
        for path in skills:
            if path.parent.name in GRAPH_SKILLS:
                continue
            with self.subTest(path=path):
                body = path.read_text()
                self.assertRegex(body, rf"(?m)^name: {path.parent.name}$")
                targets = {(path.parent / ref.split("#")[0]).resolve()
                           for ref in re.findall(r"\]\(([^)]+)\)", body)}
                templates = {p for p in (path.parent / "templates").glob("*") if p.is_file()}
                self.assertTrue(templates)
                self.assertEqual(templates | {PLUGIN / "references" / "authoring.md"}, targets)
                for target in targets:
                    self.assertTrue(target.is_file() and target.is_relative_to(PLUGIN))

    def test_each_graph_skill_reaches_the_graph_references(self):
        references = {PLUGIN / "references" / "graph-loop.md", PLUGIN / "references" / "graph-format.md"}
        for name in sorted(GRAPH_SKILLS):
            with self.subTest(skill=name):
                path = PLUGIN / "skills" / name / "SKILL.md"
                body = path.read_text()
                self.assertRegex(body, rf"(?m)^name: {name}$")
                self.assertRegex(body, r"(?m)^description: .+$")
                targets = {(path.parent / ref.split("#")[0]).resolve()
                           for ref in re.findall(r"\]\(([^)]+)\)", body)}
                self.assertEqual(references | {path.parent / "questions.json"}, targets)
                for target in targets:
                    self.assertTrue(target.is_file() and target.is_relative_to(PLUGIN))

    def test_each_graph_skill_declares_the_questions_it_may_stop_on(self):
        for name in sorted(GRAPH_SKILLS):
            with self.subTest(skill=name):
                folder = PLUGIN / "skills" / name
                declared = json.loads((folder / "questions.json").read_text())
                self.assertEqual({"forma", "version", "skill", "questions"}, set(declared))
                self.assertEqual(("questions", 1, name), (declared["forma"], declared["version"], declared["skill"]))
                ids = [q["id"] for q in declared["questions"]]
                self.assertEqual(len(ids), len(set(ids)))
                body = (folder / "SKILL.md").read_text()
                for question in declared["questions"]:
                    self.assertEqual({"id", "gate", "asks", "when"}, set(question))
                    self.assertIn(question["gate"], {"question", "approval"})
                    self.assertTrue(question["asks"].strip() and question["when"].strip())
                    self.assertIn(f"`{question['id']}`", body)

    def test_the_plugin_ships_skills_and_references_only(self):
        self.assertEqual({"skills", "references"}, {p.name for p in PLUGIN.iterdir() if p.is_dir() and not p.name.startswith(".")})
