import json
from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[1]
PLUGIN = ROOT / "plugins/forma"
SHAPES = {"baseline", "lightweight", "checks-first", "interview", "spec-kit", "regenerative"}
MAP_SKILLS = {"sort", "draft-map", "ingest", "target", "steer", "shape"}
AGENTS = {"sorter", "case-writer", "spec-writer", "leak-critic"}


class Package(unittest.TestCase):
    def test_catalog_resolves_to_matching_host_manifests(self):
        catalog = json.loads((ROOT / ".claude-plugin/marketplace.json").read_text())
        entry, = catalog["plugins"]
        self.assertEqual(PLUGIN, (ROOT / entry["source"]).resolve())
        for name in ("plugin.json", ".claude-plugin/plugin.json", ".codex-plugin/plugin.json"):
            manifest = json.loads((PLUGIN / name).read_text())
            self.assertEqual(entry["name"], manifest["name"])
            self.assertEqual("0.1.0", manifest["version"])

    def test_each_discovered_skill_reaches_its_templates_and_protocol(self):
        skills = list((PLUGIN / "skills").glob("*/SKILL.md"))
        self.assertEqual(SHAPES | MAP_SKILLS, {p.parent.name for p in skills})
        for path in skills:
            with self.subTest(path=path):
                body = path.read_text()
                self.assertRegex(body, rf"(?m)^name: {path.parent.name}$")
                targets = {(path.parent / ref.split("#")[0]).resolve()
                           for ref in re.findall(r"\]\(([^)]+)\)", body)}
                templates = {p for p in (path.parent / "templates").glob("*") if p.is_file()}
                self.assertTrue(templates)
                protocol = "intent-maps.md" if path.parent.name in MAP_SKILLS else "authoring.md"
                self.assertEqual(templates | {PLUGIN / "references" / protocol}, targets)
                for target in targets:
                    self.assertTrue(target.is_file() and target.is_relative_to(PLUGIN))

    def test_each_agent_names_itself_and_reads_only_plugin_files(self):
        agents = list((PLUGIN / "agents").glob("*.md"))
        self.assertEqual(AGENTS, {p.stem for p in agents})
        for path in agents:
            with self.subTest(path=path):
                body = path.read_text()
                self.assertRegex(body, rf"(?m)^name: {path.stem}$")
                self.assertRegex(body, r"(?m)^description: .+")
                self.assertRegex(body, r"(?m)^tools: .+")
                for ref in re.findall(r"\$\{CLAUDE_PLUGIN_ROOT\}/([^`\s]+)", body):
                    self.assertTrue((PLUGIN / ref).is_file(), ref)
