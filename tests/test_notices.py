"""scripts/notices.sh writes a licence for everything vendored, or stops."""

import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def modules():
    text = (ROOT / "vendor" / "modules.txt").read_text()
    return [line[2:].split(" ")[0] for line in text.splitlines() if line.startswith("# ")]


def licences(root, module):
    return [p for p in (root / "vendor" / module).glob("LICEN[SC]E*") if p.is_file()]


def run(root, *args):
    return subprocess.run(
        ["sh", str(root / "scripts" / "notices.sh"), *map(str, args)],
        capture_output=True,
        text=True,
        timeout=300,
    )


class Notices(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.dir = Path(temporary.name)
        self.out = self.dir / "notices.txt"

    def test_every_vendored_licence_is_in_the_notices(self):
        result = run(ROOT, self.out)
        self.assertEqual(result.returncode, 0, result.stderr)
        notices = self.out.read_text()
        self.assertTrue(modules())
        for module in modules():
            files = licences(ROOT, module)
            self.assertTrue(files, module)
            for file in files:
                self.assertIn(file.read_text(), notices, module)
        for text in ("The Go Authors", "UNICODE LICENSE V3", "SQLite is in the public domain",
                     "Alexei Boronine", "Nicholas Marriott", "Vita Nuova"):
            self.assertIn(text, notices)

    def test_a_sqlite_text_for_another_version_is_refused(self):
        copy = self.dir / "copy"
        for part in ("scripts", "licenses"):
            shutil.copytree(ROOT / part, copy / part)
        shutil.copy(ROOT / "go.mod", copy / "go.mod")
        (copy / "vendor").mkdir()
        text = (ROOT / "vendor" / "modules.txt").read_text()
        (copy / "vendor" / "modules.txt").write_text(
            text.replace("go-sqlite3-wasm/v6 v", "go-sqlite3-wasm/v6 v9")
        )
        result = run(copy, self.out)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("another go-sqlite3-wasm", result.stderr)
        self.assertFalse(self.out.exists())

    def test_a_module_without_a_licence_is_refused(self):
        copy = self.dir / "copy"
        for part in ("scripts", "licenses"):
            shutil.copytree(ROOT / part, copy / part)
        shutil.copy(ROOT / "go.mod", copy / "go.mod")
        (copy / "vendor").mkdir()
        shutil.copy(ROOT / "vendor" / "modules.txt", copy / "vendor")
        for module in modules()[1:]:
            (copy / "vendor" / module).mkdir(parents=True, exist_ok=True)
            for file in licences(ROOT, module):
                shutil.copy(file, copy / "vendor" / module)
        result = run(copy, self.out)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn(f"no licence for {modules()[0]}", result.stderr)
        self.assertFalse(self.out.exists())


if __name__ == "__main__":
    unittest.main()
