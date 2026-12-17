"""Replay the shopping-list acceptance tables against alternative byte outputs."""
from pathlib import Path
import re
import unittest


SPECS = Path(__file__).resolve().parents[1] / "examples/shopping-list/specs/shopping-list-export"


def fixtures(version):
    """Read the two table formats used by the four published examples."""
    baseline = version in ("v1", "v3")
    path = SPECS / version / ("testing-spec.md" if baseline else "spec.md")
    rows = {}
    prefix = "| PRD-R"
    for line in path.read_text(encoding="utf-8").splitlines():
        if not line.startswith(prefix):
            continue
        columns = [part.strip() for part in line.strip("|").split("|")]
        if baseline:
            requirement, ident, fixture, expected = columns
            match = re.fullmatch(r"Seed (.+); run `groceries export`", fixture)
            if not match:
                raise ValueError(f"{path}: unrecognized fixture: {fixture}")
            insertions = match.group(1)
            labels = [] if insertions == "no entries" else insertions.split(", ")
            entries = [label.removesuffix(" (final character U+00E9)") for label in labels]
        else:
            requirement, _, check, _ = columns
            ident, entries, expected = lightweight_example(check)
        if ident in rows:
            raise ValueError(f"{path}: duplicate {ident}")
        rows[ident] = (requirement, entries, b"" if expected == "empty" else bytes.fromhex(expected))
    if set(rows) != {f"TEST-{n}" for n in range(1, 7)}:
        raise ValueError(f"{path}: expected TEST-1 through TEST-6")
    return rows


def lightweight_example(check):
    # Parse the phrases actually used in this worked example. Reject unfamiliar
    # wording so a changed spec cannot silently reuse the old fixture.
    match = re.fullmatch(
        r"(TEST-[0-9]+) With (.+?), (?:that invocation exports|expect) (.+)\.", check
    )
    if not match:
        raise ValueError(f"unrecognized shopping-list check: {check}")
    ident, seed, result = match.groups()
    if seed == "no entries":
        entries = []
    elif seed.endswith(" twice"):
        entries = [seed.removesuffix(" twice")] * 2
    else:
        entries = seed.removesuffix(" ending in U+00E9").split(" then ")
    if result == "zero exported bytes":
        return ident, entries, "empty"
    if not result.startswith("hex "):
        raise ValueError(f"expected hex bytes: {result}")
    return ident, entries, result.removeprefix("hex ")


def export(entries, encoding="utf-8"):
    return "".join(entry + "\n" for entry in entries).encode(encoding)


EXPORTERS = {
    "control": export,
    "reverse order": lambda entries: export(reversed(entries)),
    "bytewise sort": lambda entries: export(sorted(entries, key=str.encode)),
    "drop duplicates": lambda entries: export(dict.fromkeys(entries)),
    "Latin-1": lambda entries: export(entries, "latin-1"),
    "omit final LF": lambda entries: export(entries).removesuffix(b"\n"),
    "empty list as LF": lambda entries: export(entries) if entries else b"\n",
}


def mismatches(version):
    rows = fixtures(version)
    return {
        name: [ident for ident, (_, entries, expected) in rows.items() if exporter(entries) != expected]
        for name, exporter in EXPORTERS.items()
    }


class AcceptanceChecks(unittest.TestCase):
    def test_regeneration_preserves_each_check(self):
        for source, regenerated in (("v1", "v2"), ("v3", "v4")):
            with self.subTest(source=source, regenerated=regenerated):
                self.assertEqual(fixtures(source), fixtures(regenerated))

    def test_wrong_outputs_detected_by_each_version(self):
        original = {
            "control": [],
            "reverse order": ["TEST-2", "TEST-5"],
            "bytewise sort": [],
            "drop duplicates": ["TEST-3"],
            "Latin-1": ["TEST-4"],
            "omit final LF": [f"TEST-{n}" for n in range(1, 6)],
            "empty list as LF": ["TEST-6"],
        }
        self.assertEqual(mismatches("v1"), original)
        self.assertEqual(mismatches("v3"), {**original, "bytewise sort": ["TEST-2"]})


if __name__ == "__main__":
    for version in ("v1", "v2", "v3", "v4"):
        print(version)
        for name, rejected in mismatches(version).items():
            print(f"  {name:17} {', '.join(rejected) if rejected else 'passes every byte check'}")
