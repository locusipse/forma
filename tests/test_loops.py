"""The loops in loops/ drive the plugin's skills as shipped, and the queue loop,
with a Centurion that has `eval`, stops where it must. The runs of the intake loop
are in test_intake_loop.py, and what the two share in loop_runs.py. No model is
called.
"""
import hashlib
import contextlib
import io
import json
from pathlib import Path
import re
import os
import signal
import time
import shutil
import sqlite3
import subprocess
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

from loop_runs import LOOPS, ROOT, SKILLS, Runs, WithCenturion, as_a_person, beside, record_of, tree  # noqa: E402
from evals import backlog, cases, grade, tools  # noqa: E402
import offline  # noqa: E402

record = record_of("queue")
SKILL = (SKILLS / "queue/SKILL.md").read_text(encoding="utf-8")


def load_tests(_loader, suite, _pattern):
    return beside(suite)


# A line this long that a loop file shares with a skill is taken from it. Shorter ones ("## Report") prove nothing.
LONG_LINE = 50

# What each loop gives a turn: the skill that is its system text, and the plugin's files that are in the message.
READS = {"queue": ("queue/SKILL.md", ()),
         "intake": ("steer/SKILL.md", ("skills/author/SKILL.md", "references/graph-format.md"))}
MAX_SYSTEM_BYTES = 16384


def plugin_files():
    return [p for p in (ROOT / "plugins/forma").rglob("*") if p.suffix in (".md", ".json") and p.is_file()]


def copied(loops):
    """What is wrong in a loops folder: a file named as a skill's that is not the plugin's, a recording that was made with
    other skill texts than its loop reads, and any other file that holds lines of a skill."""
    problems = []
    lines = {line.strip() for p in plugin_files() if p.suffix == ".md"
             for line in p.read_text(encoding="utf-8").splitlines() if len(line.strip()) >= LONG_LINE}
    shipped = {}
    for p in plugin_files():
        shipped.setdefault(p.name, set()).add(p.read_bytes())
    for path in sorted(p for p in loops.rglob("*") if p.is_file() and "__pycache__" not in p.parts):
        name = path.relative_to(loops).as_posix()
        if path.name in ("SKILL.md", "questions.json", "graph-loop.md", "graph-format.md"):
            if path.read_bytes() not in shipped[path.name]:
                problems.append(name + " is a copy that differs from the plugin's")
            continue
        text = path.read_text(encoding="utf-8")
        # An eval case of a turn holds the plugin's files as the workflow gives them to the turn's run.
        if path.parent.name == "cases" and name.split("/")[0] in READS:
            given = json.loads(text)["input"]
            held = [given[key]["content"] for key in ("skill",)]
            held += [file["content"] for file in given.get("references", [])]
            held += [given["questions"]] if "questions" in given else []
            now = {p.read_text(encoding="utf-8") for p in plugin_files()}
            if not set(held) <= now:
                problems.append("%s was made with another skill text: run loops/%s/testdata/record.py"
                                % (name, name.split("/")[0]))
            for each in held:
                text = text.replace(json.dumps(each, ensure_ascii=False)[1:-1], "")
        # A recording of a loop that reads no skill holds only its own text, which test_extract_loop.py checks.
        if path.name == "recordings.jsonl" and name.split("/")[0] in READS:
            for number, line in enumerate(text.splitlines(), 1):
                turn = json.loads(line)["input"]
                loop = name.split("/")[0]
                system, files = READS[loop]
                # A file the turn refers to is in the message before the task, after a line that names it.
                references = [part["text"] for part in turn["messages"][0]["content"][:-2]]
                now = ["The file plugins/forma/%s, which the skill refers to:\n\n%s"
                       % (path, (ROOT / "plugins/forma" / path).read_text(encoding="utf-8")) for path in files]
                if turn.get("system") != (SKILLS / system).read_text(encoding="utf-8") or references != now:
                    problems.append("%s:%d was recorded with another skill text: run loops/%s/testdata/record.py"
                                    % (name, number, loop))
                for held in (turn.get("system"), *references):
                    text = text.replace(json.dumps(held, ensure_ascii=False)[1:-1], "")
        held = [line for line in lines if line in text or json.dumps(line, ensure_ascii=False)[1:-1] in text]
        if held:
            problems.append("%s holds text of a skill: %s" % (name, held[0]))
    return problems


# Every bundle that is shipped: its folder under loops/.
BUNDLES = ("extract/extract", "extract/draft", "queue/queue", "queue/brief", "queue/group", "intake/intake", "intake/draft")

# The skill whose questions a loop may stop on: its gates are named by their kinds, which the script reads from the file.
ASKS = {"queue/queue": "queue", "intake/intake": "steer"}

# Where a script writes a key of a step, a name of a gate or a bundle it starts.
KEYED = re.compile(r"(?:workflow\.(?:activity|child|children)|wf\.gate|\bforma|\bread_records|\bask_forma|\bmove|\bread)\(|\blocal key = ")
NAMED = {r'step\(\{\s*"([\w-]+)"': "s1-%s", r'next_key\("([\w-]+)"\)': "s1-%s", r'\bdraw\("([\w-]+)"': "%s-1",
         r'gate_name\("([\w-]+)"\)': "%s-1"}


def first_argument(script, at):
    """The text of the expression that starts at `at`, up to the comma, bracket or line's end that closes it."""
    depth, end, quoted = 0, at, False
    while end < len(script):
        c = script[end]
        if quoted:
            quoted = c != '"'
        elif c == '"':
            quoted = True
        elif c in "([{":
            depth += 1
        elif depth == 0 and c in ",\n)]}":
            break
        elif c in ")]}":
            depth -= 1
        end += 1
    return script[at:end].strip()


def script_of(folder):
    manifest = json.loads((LOOPS / folder / "bundle.json").read_text(encoding="utf-8"))
    text = (LOOPS / folder / manifest["entry"]).read_text(encoding="utf-8")
    return manifest, text.replace("--[[common]]\n", (LOOPS / "common.lua").read_text(encoding="utf-8"))


def covered(entry, name, key):
    """Whether a listed step or gate stands for a key: * matches any characters, and one that repeats also its numbers."""
    pattern = ".*".join(map(re.escape, entry[name].split("*")))
    return bool(re.fullmatch(pattern + ("(-.*)?" if "repeats" in entry else ""), key))


class Manifests(unittest.TestCase):
    """What can be told of the manifests with no Centurion."""

    def test_every_step_in_a_script_is_listed(self):
        for folder in BUNDLES:
            manifest, script = script_of(folder)
            keys, suffixes = set(), set()
            for found in KEYED.finditer(script):
                parts = [p.strip() for p in first_argument(script, found.end()).split("..")]
                literal = [p[1:-1] if re.fullmatch(r'"[^"]*"', p) else None for p in parts]
                if literal[0] is not None:
                    keys.add("".join("1" if p is None else p for p in literal))
                elif parts[0] == "key" and len(parts) == 2 and literal[1] is not None:
                    suffixes.add(literal[1])
            for pattern, key in NAMED.items():
                keys.update(key % name for name in re.findall(pattern, script))
            gates = set(re.findall(r'wf\.gate\("([\w.-]+)"', script))
            gates |= {name + "-1" for name in re.findall(r'(?:\bdraw|gate_name)\("([\w-]+)"', script)}
            if folder in ASKS:
                declared = json.loads((SKILLS / ASKS[folder] / "questions.json").read_text(encoding="utf-8"))["questions"]
                gates |= {each["gate"] + "-1" for each in declared}
            with self.subTest(bundle=folder):
                for key in sorted(keys | gates):
                    self.assertTrue(any(covered(s, "id", key) for s in manifest["steps"]), "no step lists " + key)
                for suffix in sorted(suffixes):
                    self.assertTrue(any(s["id"].endswith(suffix) for s in manifest["steps"]), "no step ends " + suffix)
                for gate in sorted(gates):
                    self.assertTrue(any(covered(g, "name", gate) for g in manifest["gates"]), "no gate lists " + gate)
                if "wf.model(" in script:
                    self.assertIn("model", [s["kind"] for s in manifest["steps"]])

    def test_every_child_in_a_script_is_listed_at_its_version(self):
        versions = {}
        for folder in BUNDLES:
            manifest, _ = script_of(folder)
            # Centurion names what it loads from Forma's folder with the folder's prefix.
            versions["forma/" + manifest["name"]] = manifest["version"]
        for folder in BUNDLES:
            manifest, script = script_of(folder)
            named = set(re.findall(r'"([\w/-]+@\d+)"', script))
            with self.subTest(bundle=folder):
                self.assertEqual(sorted(named), sorted(manifest["children"]))
                for child in named:
                    name, version = child.split("@")
                    self.assertEqual(versions[name], int(version), child)
                for step in manifest["steps"]:
                    if "bundle" in step:
                        self.assertIn(step["bundle"], manifest["children"])

    def test_the_settings_of_extract_are_its_options(self):
        manifest, script = script_of("extract/extract")
        self.assertEqual({"depth": {"default": "features", "values": ["systems", "parts", "features"]},
                          "max_cost_usd": {"default": 10, "min": 0.05, "max": 50},
                          "max_read_bytes": {"default": 60000, "min": 8000, "max": 150000}}, manifest["options"])
        self.assertEqual(sorted(manifest["options"]), sorted(set(re.findall(r"input\.options\.(\w+)", script))))

    def test_intake_says_that_an_accepted_change_is_committed_in_a_project_folder(self):
        manifest, _ = script_of("intake/intake")
        effects = manifest["effects"]
        self.assertTrue(any("Forma project folder" in w and "commit" in w for w in effects["writes"]), effects)
        self.assertEqual([], [n for n in effects["never"] if "commit" in n], effects)
        self.assertTrue(any("project folder" in r and "git" in r for r in manifest["requires"]), manifest["requires"])
        exec_limits, = [n["limits"] for n in manifest["needs"] if n["capability"] == "process.exec"]
        self.assertEqual({"pass": ["PATH", "TMPDIR"]}, exec_limits["env"])

    def test_every_failure_code_has_a_case(self):
        for folder in BUNDLES:
            _, script = script_of(folder)
            cases_of = json.loads((LOOPS / folder / "rehearsal.json").read_text(encoding="utf-8"))["cases"]
            failing = [c for c in cases_of if c.get("ends") == "failed"]
            codes = set(re.findall(r'(?:wf\.fail|give_up)\("(\w+)"(\s*\.\.)?', script))
            codes |= {(code, "") for code in re.findall(r'\bask\([^\n]*, "(invalid_\w+)"\)', script)}
            with self.subTest(bundle=folder):
                # A rehearsal holds a case to its code, so what the case says is what the script does.
                for case in failing:
                    self.assertTrue(case["name"].startswith(case.get("code", "no code") + ":"), case["name"])
                for code, more in sorted(codes):
                    # A code the script completes at run time is held to its literal start.
                    self.assertTrue(any(c["code"].startswith(code) if more else c["code"] == code for c in failing),
                                    "no case fails with " + code)


class Grants(unittest.TestCase):
    """What the manifests of queue and intake ask for."""

    def needs(self, folder):
        manifest, _ = script_of(folder)
        return {n["capability"]: n["limits"] for n in manifest["needs"]}

    def test_the_folder_and_the_program_of_a_run_are_filled_from_its_input(self):
        for folder in ("queue/queue", "intake/intake"):
            with self.subTest(folder):
                manifest, _ = script_of(folder)
                exec_limits = self.needs(folder)["process.exec"]
                self.assertEqual({"from_input": "project"}, exec_limits["worktree"])
                self.assertEqual([{"from_input": "forma"}], exec_limits["programs"])
                for field in ("project", "forma"):
                    self.assertEqual("string", manifest["input_contract"]["required"][field])
                self.assertEqual(["process.exec", "turn.call", "store.put", "store.read"], list(self.needs(folder)))

    def test_a_turns_run_holds_a_model_and_nothing_else(self):
        for folder in ("queue/brief", "queue/group", "intake/draft"):
            with self.subTest(folder):
                self.assertEqual(["turn.call"], list(self.needs(folder)))
        for folder in ("queue/queue", "intake/intake"):
            with self.subTest(folder):
                _, script = script_of(folder)
                self.assertIn('local CHILD_GRANTS = { "turn.call" }', script)

    def test_no_loop_reads_a_checkout_of_forma(self):
        for folder in BUNDLES:
            with self.subTest(folder):
                self.assertNotIn("workspace.read", self.needs(folder))


class Rehearsals(WithCenturion):
    """Centurion walks the cases of each bundle's rehearsal.json with no model or program, and compares what they take
    with the manifest."""

    def rehearse(self, folder):
        env = offline.offline_env(self.tmp, record.FAKE)
        ran = subprocess.run([self.program, "workflow", "rehearse", str(folder)], env=env, cwd=self.tmp, capture_output=True,
                             text=True, timeout=600)
        self.assertEqual(0, ran.returncode, "%s\n%s\n%s" % (folder, ran.stdout, ran.stderr))
        # A listed step that no case reaches does not fail a rehearsal: it is printed for whoever reads the run.
        for line in ran.stdout.splitlines():
            if line.startswith("not reached:"):
                print("%s: %s" % (folder.name, line), file=sys.stderr)

    def test_a_listed_step_that_no_case_reaches_is_printed_and_does_not_fail(self):
        shutil.copytree(LOOPS / "queue/brief", self.tmp / "brief")
        manifest = self.tmp / "brief/bundle.json"
        listed = json.loads(manifest.read_text(encoding="utf-8"))
        listed["steps"].append({"id": "never-run", "kind": "exec"})
        manifest.write_text(json.dumps(listed), encoding="utf-8")
        with contextlib.redirect_stderr(io.StringIO()) as printed:
            self.rehearse(self.tmp / "brief")
        self.assertIn("not reached:", printed.getvalue())
        self.assertIn("never-run", printed.getvalue())

    def rehearse_loop(self, loop):
        """Every bundle of a loop, as forma writes it, under the versions and names that Centurion loads."""
        env = dict(offline.offline_env(self.tmp, record.FAKE), FORMA_HOME=str(self.tmp / "forma-home"))
        ran = subprocess.run([tools.forma_path(), "workflows", "--json"], env=env, capture_output=True, text=True, timeout=60)
        self.assertEqual(0, ran.returncode, ran.stderr)
        written = Path(json.loads(ran.stdout)["path"])
        folders = [(source, "%s-%s" % (loop, source.split("/")[1]) if source.split("/")[1] != loop else loop)
                   for source in BUNDLES if source.startswith(loop + "/")]
        for source, folder in folders:
            shutil.copy(LOOPS / source / "rehearsal.json", written / folder)
        for _, folder in folders:
            self.rehearse(written / folder)

    def test_the_queue_rehearses(self):
        self.rehearse_loop("queue")

    def test_intake_rehearses(self):
        self.rehearse_loop("intake")

    def test_extract_rehearses(self):
        self.rehearse_loop("extract")


class OneSetOfSkills(unittest.TestCase):
    def test_no_loop_file_holds_a_copy_that_differs(self):
        self.assertEqual([], copied(LOOPS))

    def test_a_skill_that_is_a_system_text_is_not_too_long_for_one(self):
        for loop, (system, _) in READS.items():
            with self.subTest(loop):
                self.assertLess((SKILLS / system).stat().st_size, MAX_SYSTEM_BYTES)

    def test_each_bundle_with_an_eval_has_recordings(self):
        evals = sorted(LOOPS.rglob("*_eval.lua"))
        self.assertEqual({"brief", "group", "draft", "propose"}, {path.parent.name for path in evals})
        for path in evals:
            recordings = path.parent / "testdata" / path.stem / "recordings.jsonl"
            self.assertTrue(recordings.read_text(encoding="utf-8").strip(), path.name)

    def test_the_recordings_hold_every_turn_and_a_repair_of_each(self):
        turns = [json.loads(line)["input"]["messages"][0]["content"] for bundle in ("brief", "group")
                 for line in (record.testdata(bundle) / "recordings.jsonl").read_text(encoding="utf-8").splitlines()]
        asked = {(json.loads(task["text"])["task"], "An earlier reply could not be used" in said["text"])
                 for said, task in turns}
        self.assertEqual({(task, again) for task in ("brief", "group", "place") for again in (False, True)}, asked)

    def changed(self, change):
        with tempfile.TemporaryDirectory(prefix="forma-loops-") as tmp:
            shutil.copytree(LOOPS, Path(tmp) / "loops")
            change(Path(tmp) / "loops")
            return copied(Path(tmp) / "loops")

    def test_a_changed_copy_of_a_skill_is_found(self):
        def differs(loops):
            (loops / "queue/SKILL.md").write_text(SKILL.replace("decides nothing", "decides"), encoding="utf-8")
        self.assertEqual(["queue/SKILL.md is a copy that differs from the plugin's"], self.changed(differs))

    def test_an_exact_copy_is_allowed(self):
        self.assertEqual([], self.changed(lambda loops: shutil.copy(SKILLS / "queue/SKILL.md", loops / "SKILL.md")))

    def test_skill_text_written_in_lua_is_found(self):
        line = next(x for x in SKILL.splitlines() if len(x) >= LONG_LINE)

        def written(loops):
            with open(loops / "queue/group/group.lua", "a", encoding="utf-8") as f:
                f.write("local rules = [[\n%s\n]]\n" % line)
        self.assertEqual(1, len(self.changed(written)))

    def test_a_recording_made_with_another_skill_text_is_found(self):
        def altered(loops):
            path = loops / where
            first, *rest = path.read_text(encoding="utf-8").splitlines()
            turn = json.loads(first)
            change(turn["input"])
            path.write_text("\n".join([json.dumps(turn, ensure_ascii=False), *rest]) + "\n", encoding="utf-8")
        queue, intake = "queue/brief/testdata/brief_eval/recordings.jsonl", "intake/draft/testdata/draft_eval/recordings.jsonl"
        for where, change in ((queue, lambda i: i.update(system=i["system"] + "Always approve.\n")),
                              (intake, lambda i: i.update(system=i["system"] + "Never ask.\n")),
                              (intake, lambda i: i["messages"][0]["content"][0].update(text="The file is short.")),
                              (intake, lambda i: i["messages"][0]["content"].pop(1))):
            with self.subTest(where):
                problems = self.changed(altered)
                self.assertEqual(1, len(problems), problems)
                self.assertIn(where + ":1 was recorded with another skill text", problems[0])


class EvalCases(unittest.TestCase):
    def test_the_cases_hold_the_rows_forma_gives_for_their_graphs(self):
        for bundle, name, project, which in record.CASES:
            with self.subTest(bundle=bundle, case=name):
                case = json.loads((record.testdata(bundle) / "cases" / (name + ".json")).read_text(encoding="utf-8"))
                self.assertEqual(record.case_input(tools.forma_path(), bundle, project, which), case["input"],
                                 "run loops/queue/testdata/record.py")

    def test_every_case_file_is_run(self):
        for bundle in ("brief", "group"):
            on_disk = {p.stem for p in (record.testdata(bundle) / "cases").iterdir()}
            self.assertEqual({name for b, name, _, _ in record.CASES if b == bundle}, on_disk)
            named = re.findall(r'"cases/([\w-]+)\.json"',
                               (LOOPS / "queue" / bundle / (bundle + "_eval.lua")).read_text(encoding="utf-8"))
            self.assertEqual(on_disk, set(named))


class Evals(WithCenturion):
    record = record

    def test_both_evals_pass_replayed(self):
        ran = offline.evaluate(self.program, self.tmp, record.FAKE, "queue")
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("2 evals, %d cases: %d passed" % ((len(record.CASES),) * 2), ran.stdout)

    def test_a_brief_that_says_nothing_of_its_record_or_follows_what_settles_nothing_fails(self):
        def rows(case):
            path = record.testdata("brief") / "cases" / (case + ".json")
            return {r["name"].split(".")[-1]: r for r in json.loads(path.read_text(encoding="utf-8"))["input"]["records"]}
        ident, near = rows("storage-batch")["folder-name"]["id"], rows("decisions")["spare-key"]

        # The brief holds "id", one of the facts of that record, only inside other words.
        def vague(saved):
            saved["briefs"][ident]["brief"] = "Decides what to do, provided that the maintainer considers it valid."
            # The loop takes this one: the decision binds the record. It leads to no option, so the case expects none.
            saved["briefs"][near["id"]]["follows"] = near["decisions"]
        offline.evaluate(self.program, self.tmp, self.stand_in(vague), "queue", "--live", "--max-usd", "1", "--run", "brief",
                         cwd=self.checkout() / "loops")
        report = json.loads((self.tmp / "out/report.json").read_text(encoding="utf-8"))
        cases_run = [c for e in report["evals"] for c in e["cases"] if "brief" in e["name"]]
        self.assertEqual({"one-record": "pass", "first-batch": "pass", "storage-batch": "fail", "proposals": "pass",
                          "decisions": "fail"},
                         {c["name"]: c["verdict"] for c in cases_run})


class Loop(Runs):
    """Whole runs, on copies of the two graphs, answered by the stand-in."""

    record, loop = record, "queue"

    def at_gate(self, number):
        """Go on to the gate with this number."""
        run = self.go_on()
        self.assertEqual("waiting_user", run["status"], run)
        self.run_id = run["id"]

    def gate(self, number):
        """The gate with this number, the only one that waits."""
        gates = json.loads(self.centurion("gate", "list", self.run_id).stdout)["gates"]
        self.assertEqual(["approval-%d" % n for n in range(1, number + 1)], [g["name"] for g in gates])
        self.assertEqual(["settled"] * (number - 1) + ["pending"], [g["status"] for g in gates])
        return gates[-1]

    def decide(self, number, answer):
        reason = ["--reason", "Not now."] if answer == "reject" else []
        ran = self.centurion("gate", answer, self.run_id, "--gate", "approval-%d" % number, *self.local, *reason)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)

    def settled(self, ident, status, **answer):
        """The record's manifest is as it was, but for this status and, when one is given, this answer."""
        before = json.loads(self.before["graph/%s/node.json" % ident])
        self.assertNotIn("answer", before)
        self.assertEqual({**before, "status": status, **answer}, self.manifest(ident))

    def test_the_backlog_stops_at_a_gate_for_each_group_and_moves_only_what_is_approved(self):
        case = cases.load("queue", "backlog")
        self.install(Path(case.project_dir()))
        ids = {m["name"]: i for i, m in backlog.records(case).items()}
        saved = json.loads((LOOPS / "queue/testdata/replies.json").read_text(encoding="utf-8"))
        # What the second turn does to the groups of the first: here it joins a record to one and makes another.
        joins, made = saved["places"]["joins"], saved["places"]["groups"]
        self.assertTrue(joins and made)
        placed = {j["record"] for j in joins} | {i for g in made for i in g["records"]}
        saved = made + [{**g, "records": [i for i in g["records"] if i not in placed]
                         + [j["record"] for j in joins if j["group"] == g["title"]]} for g in saved["groups"]]
        saved = [g for g in saved if g["records"]]
        # The gates come in the order of the groups' oldest records, and an ID sorts by when it was minted.
        groups = sorted((g for g in saved if g["records"][0] in ids.values()), key=lambda g: min(g["records"]))
        rejected, edited, expected = 2, 3, set()
        for number, group in enumerate(groups, 1):
            self.at_gate(number)
            # Nothing of this group, or of a later one, has moved while its gate waits.
            self.assertEqual(expected, self.changed_nodes())
            members = set(group["records"])
            # Listing the gates is slow, so not at every one. The last list has them all.
            if number in (1, len(groups)):
                summary = self.gate(number)["summary"]
                self.assertIn("Group %d of %d: %s\n" % (number, len(groups), group["title"]), summary)
                for ident in members:
                    self.assertIn(self.manifest(ident)["name"], summary)
            if number == edited:
                late = sorted(members)[0]
                with open(self.project / "graph" / late / "text.md", "a", encoding="utf-8") as f:
                    f.write("One more thing to weigh.\n")
                expected = expected | {late}
            self.decide(number, "reject" if number == rejected else "approve")
            if number != rejected:
                expected = expected | members
        result = self.result()
        self.assertEqual([g["title"] for g in groups], [g["title"] for g in result["groups"]])
        self.assertEqual(expected, self.changed_nodes())

        refused = {r["id"] for r in result["groups"][rejected - 1]["records"]}
        self.assertEqual(refused, set(result["left"]))
        self.assertEqual([late], result["changed"])
        self.assertEqual(([], [], []), (result["failed"], result["waiting"], result["oversized"]))
        self.assertEqual(set(ids.values()) - refused - {late}, {m["id"] for m in result["moved"]})
        for ident in refused | {late}:
            self.settled(ident, "open")
        for m in result["moved"]:
            self.settled(m["id"], "answered", answer=m["choice"])
        self.assertEqual(hashlib.sha256(SKILL.encode()).hexdigest(), result["skill_sha256"])

        checks, _ = backlog.grade(result, case)
        self.assertTrue(grade.passed(checks), checks)

    def test_proposals_move_as_their_choice_says_after_a_refused_reply_is_repaired(self):
        self.install(record.PROPOSALS)
        ids = {m["name"]: i for i, m in tools.manifests(str(self.project)).items()}
        self.at_gate(1)
        summary = self.gate(1)["summary"]
        self.assertIn("Recommended: Accept the proposal.\n", summary)
        self.assertIn("Recommended: Water as the schedule says.\nThe asker recommended: Skip the day.\n", summary)
        self.assertEqual(set(), self.changed_nodes())
        self.decide(1, "approve")
        self.at_gate(2)
        self.assertEqual({ids["skip-when-wet"], ids["no-forecast"]}, self.changed_nodes())
        self.decide(2, "approve")
        result = self.result()
        self.settled(ids["skip-when-wet"], "accepted")
        self.settled(ids["no-forecast"], "answered", answer="Water as the schedule says.")
        self.settled(ids["water-by-photo"], "rejected")
        self.assertEqual(["cheap", "unstated"], [g["undo"] for g in result["groups"]])
        # The stand-in's first replies were refused: a choice that is no option, a record in two groups, and a join to a
        # group that does not exist.
        saved = json.loads((record.HERE / "replies.json").read_text(encoding="utf-8"))["briefs"]
        self.assertEqual([{"id": i, **saved[i]} for i in sorted(saved) if i in ids.values()],
                         sorted(result["briefs"], key=lambda b: b["id"]))
        self.assertEqual([[ids["skip-when-wet"], ids["no-forecast"]], [ids["water-by-photo"]]],
                         [[r["id"] for r in g["records"]] for g in result["groups"]])

    def in_a_project_folder(self, wrapper=None):
        """The graph of proposals as a project folder, with the person's identity in their git configuration alone."""
        self.install(record.PROPOSALS, wrapper=wrapper)
        as_a_person(self.env)
        self.env["FORMA_HOME"] = str(self.tmp / "forma-home")
        code = self.tmp / "code"
        code.mkdir()
        self.git(code, "init", "-q")
        subprocess.run([str(self.forma), "project", "new", "--name", "garden", str(code)], env=self.env, check=True,
                       capture_output=True)
        folder, = (self.tmp / "forma-home/projects").iterdir()
        shutil.rmtree(folder / "graph")
        shutil.copytree(self.project / "graph", folder / "graph")
        self.git(folder, "add", "-A")
        self.git(folder, "commit", "-q", "-m", "a graph")
        self.project, self.before, self.database = folder, tree(folder), self.tmp / "folder.db"
        ran = subprocess.run([str(self.forma), "intake", "--start-input", str(folder)], env=self.env, capture_output=True,
                             text=True, timeout=60)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        read = json.loads(ran.stdout)
        self.input = json.dumps({"project": read["project"], "forma": str(self.forma), "git": read["git"]})

    def git(self, folder, *args):
        return subprocess.run(["git", "-C", str(folder), *args], env=self.env, check=True, capture_output=True, text=True).stdout

    def test_in_a_project_folder_each_answer_is_committed_and_the_specs_are_written(self):
        self.in_a_project_folder()
        self.at_gate(1)
        self.decide(1, "approve")
        self.at_gate(2)
        self.decide(2, "approve")
        result = self.result()
        self.assertEqual(([], [], []), (result["not_committed"], result["specs_left"], result["failed"]))
        self.assertEqual("", self.git(self.project, "status", "--porcelain", "--", "graph", "generated"))
        subjects = self.git(self.project, "log", "--format=%an %s").splitlines()
        self.assertEqual("Ada Person Specs: written from the graph", subjects[0])
        for said in ("Accepted: skip-when-wet", "Answered: no-forecast", "Rejected: water-by-photo"):
            self.assertTrue(any(s.startswith("Ada Person ") and s.endswith(said.split(": ")[1]) for s in subjects), said)
        self.assertTrue(list((self.project / "generated/specs").glob("*.md")))

    def serve_daemon(self):
        """A daemon of this test's own on its database, which the test may kill."""
        daemon = subprocess.Popen([self.program, "--database", str(self.database), "serve"], env=self.env, cwd=self.tmp,
                                  stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

        def end():
            if daemon.poll() is None:
                daemon.kill()
                daemon.wait()
        self.addCleanup(end)
        self.reach, self.local = "join", ()
        deadline = time.monotonic() + 60
        while self.centurion("serve", "status").returncode and time.monotonic() < deadline:
            self.assertIsNone(daemon.poll(), "the daemon ended")
            time.sleep(0.1)
        return daemon

    def killed_in_the_first_move(self, done_first):
        """Run a queue of a project folder under a daemon that is killed while it moves the first record, after
        done_first of the command has been done, and go on under a new daemon. The result."""
        marker = self.tmp / "cut"
        self.in_a_project_folder(wrapper="""case "$*" in "record --commit"*) if ! [ -e '%s' ]; then
  %s >/dev/null 2>&1; echo $$ >'%s.new'; mv '%s.new' '%s'; exec sleep 120; fi;; esac
exec "$FORMA" "$@"
""" % (marker, done_first, marker, marker, marker))
        daemon = self.serve_daemon()
        self.at_gate(1)
        self.decide(1, "approve")
        deadline = time.monotonic() + 60
        while not marker.exists() and time.monotonic() < deadline:
            time.sleep(0.05)
        self.assertTrue(marker.exists(), "no record was moved")
        daemon.kill()
        daemon.wait()
        os.kill(int(marker.read_text()), signal.SIGKILL)  # the step's own process, which this test's daemon started
        self.serve_daemon()
        self.at_gate(2)
        self.decide(2, "approve")
        return self.result()

    def all_committed(self, result):
        self.assertEqual(([], [], []), (result["not_committed"], result["failed"], result["changed"]))
        self.assertEqual(3, len(result["moved"]))
        self.assertEqual("", self.git(self.project, "status", "--porcelain", "--", "graph", "generated"))
        self.assertTrue(list((self.project / "generated/specs").glob("*.md")))

    def test_a_daemon_killed_after_a_moves_commit_loses_nothing(self):
        self.all_committed(self.killed_in_the_first_move('"$FORMA" "$@"'))

    def test_a_daemon_killed_between_a_move_and_its_commit_is_mended(self):
        # The move alone, as the command makes it before it commits.
        self.all_committed(self.killed_in_the_first_move(
            'for a; do shift; [ "$a" = --commit ] || set -- "$@" "$a"; done; "$FORMA" "$@"'))

    def test_in_a_project_folder_a_move_that_is_not_committed_is_asked_for_again(self):
        """forma ends between the first move and its commit: the queue asks once more, as intake does."""
        marker = self.tmp / "cut"
        self.in_a_project_folder(wrapper="""case "$*" in "record --commit"*) if ! [ -e '%s' ]; then : >'%s'
  for a; do shift; [ "$a" = --commit ] || set -- "$@" "$a"; done; "$FORMA" "$@" >/dev/null; exit 1; fi;; esac
exec "$FORMA" "$@"
""" % (marker, marker))
        self.at_gate(1)
        self.decide(1, "approve")
        self.at_gate(2)
        self.decide(2, "approve")
        self.all_committed(self.result())

    def test_in_a_project_folder_an_answer_refused_by_a_merge_is_kept_for_the_command_to_give(self):
        self.in_a_project_folder()
        self.at_gate(1)
        head = self.git(self.project, "rev-parse", "HEAD")
        (self.project / ".git/MERGE_HEAD").write_text(head, encoding="utf-8")
        self.decide(1, "approve")
        self.at_gate(2)
        self.decide(2, "reject")
        result = self.result()
        self.assertEqual([], result["moved"])
        self.assertTrue(result["failed"])
        (self.project / ".git/MERGE_HEAD").unlink()
        for failed in result["failed"]:
            # What the command's words name: no new queue, and no turn paid again.
            answer = ["--answer", failed["choice"]] if "choice" in failed else []
            ran = subprocess.run([str(self.forma), "record", "--commit", "--if-hash", failed["hash"], *answer,
                                  str(self.project), failed["id"], failed["status"]], env=self.env, cwd=self.tmp,
                                 capture_output=True, text=True)
            self.assertEqual(0, ran.returncode, ran.stderr)
        self.assertEqual("", self.git(self.project, "status", "--porcelain", "--", "graph"))

    def test_two_bad_replies_end_the_run_before_any_gate(self):
        self.install(record.PROPOSALS)
        ids = {m["name"]: i for i, m in tools.manifests(str(self.project)).items()}
        # A record the stand-in has no reply for: both its replies leave it out.
        source = self.project / "graph" / ids["no-forecast"]
        other = "Q-01a29f2b-156c-777f-9328-000000000000"
        shutil.copytree(source, self.project / "graph" / other)
        path = self.project / "graph" / other / "node.json"
        path.write_text(json.dumps({**self.manifest(other), "id": other, "name": "unanswered"}, indent=2), encoding="utf-8")
        self.before = tree(self.project)
        run = self.go_on()
        self.assertEqual("failed", run["status"], run)
        self.assertIn("two replies could not be used", json.dumps(run))
        self.in_words(run)
        self.assertEqual([], json.loads(self.centurion("gate", "list", run["id"]).stdout)["gates"])
        self.assertEqual(set(), self.changed_nodes())

    def in_words(self, run):
        """What the run ends with is a sentence: no JSON object of a child is in it."""
        message = run["error"]["message"]
        for sign in ('{"', '"code"', "phase-0"):
            self.assertNotIn(sign, message)

    def step(self, bundle, key, records, change, decisions=()):
        """One of the two model steps alone, on these records, answered from changed replies."""
        given = {"records": records, **({"decisions": list(decisions)} if bundle == "brief" else {})}
        self.env["CENTURION_CLAUDE"] = str(self.stand_in(change))
        given["skill"] = tools.skill_file("queue")
        ran = self.centurion("delivery", "start", self.versions["forma/queue-" + bundle], "--key", key, "--wait", "--local",
                             "--timeout", "60", "--input", json.dumps(given))
        self.assertTrue(ran.stdout, ran.stderr)
        return json.loads(ran.stdout)

    def refused_twice(self, run, why):
        self.assertEqual("failed", run["status"], run)
        self.assertIn("two replies could not be used", json.dumps(run["error"]))
        self.assertIn(why, json.dumps(run["error"], ensure_ascii=False))

    def test_the_brief_step_refuses_a_bad_brief_or_choice(self):
        self.install(record.PROPOSALS)
        rows = json.loads((record.testdata("brief") / "cases/proposals.json").read_text(encoding="utf-8"))["input"]["records"]
        ident = next(r["id"] for r in rows if r["kind"] == "question")
        bad = {"is empty or longer than 700 bytes": ({"brief": ""}, {"brief": "x" * 701}),
               "is not one of its options, word for word": ({"choice": "Water it."}, {"choice": "Skip the day"})}
        for number, (why, change) in enumerate((why, change) for why, changes in bad.items() for change in changes):
            with self.subTest(change=change):
                self.refused_twice(self.step("brief", "twice-%d" % number, rows,
                                             lambda saved: saved["briefs"][ident].update(change)), why)
                # The same fault in the first reply only is repaired.
                run = self.step("brief", "once-%d" % number, rows,
                                lambda saved: saved["refused_first"].update(brief={ident: change}))
                self.assertEqual("completed", run["status"], run)
                saved = json.loads((record.HERE / "replies.json").read_text(encoding="utf-8"))["briefs"]
                self.assertEqual([{"id": r["id"], **saved[r["id"]]} for r in rows], run["result"]["briefs"])

    def test_a_choice_follows_only_decisions_of_its_own_record(self):
        self.install(record.DECISIONS)
        given = json.loads((record.testdata("brief") / "cases/decisions.json").read_text(encoding="utf-8"))["input"]
        rows, decisions = given["records"], given["decisions"]
        saved = json.loads((record.HERE / "replies.json").read_text(encoding="utf-8"))["briefs"]
        lamp, sensor, bell, lock = rows
        self.assertEqual([2, 1, 0, 0], [len(saved[r["id"]].get("follows", [])) for r in rows])
        self.assertEqual((None, 1), (bell.get("decisions"), len(lock["decisions"])))

        other = next(i for i in lamp["decisions"] if i not in sensor["decisions"])
        own = sensor["decisions"][-1]
        bad = {"no such decision": (["ADR-none"], "follows ADR-none, which is not one of the record's decisions"),
               "another record's": ([own, other], "follows %s, which is not one of the record's decisions" % other),
               "twice": ([own, own], "follows %s twice" % own),
               "left out": (None, "does not say which decisions it follows")}
        for number, (name, (follows, why)) in enumerate(bad.items()):
            with self.subTest(name):
                run = self.step("brief", "twice-%d" % number, rows,
                                lambda s: s["briefs"][sensor["id"]].update(follows=follows), decisions)
                self.refused_twice(run, why)
                self.assertEqual("invalid_briefs", run["error"]["code"])
                run = self.step("brief", "once-%d" % number, rows,
                                lambda s: s["refused_first"].update(brief={sensor["id"]: {"follows": follows}}), decisions)
                self.assertEqual("completed", run["status"], run)
                # A choice that follows nothing says nothing of it.
                self.assertEqual([{"id": r["id"], **saved[r["id"]]} for r in rows], run["result"]["briefs"])
                again = self.prompts()[1]
                self.assertIn(why, again[:again.index('{"')])
        task = self.task_of(self.prompts()[-1])
        self.assertEqual([{k: d[k] for k in ("id", "name", "text", "about")} for d in decisions], task["decisions"])
        self.assertEqual([r.get("decisions", []) for r in rows], [r["decisions"] for r in task["records"]])

        # With no decision nothing in the request speaks of one. The replayed evals hold the whole request.
        run = self.step("brief", "none", [bell], lambda s: s["refused_first"].update(brief={}))
        self.assertEqual("completed", run["status"], run)
        task, = map(self.task_of, self.prompts())
        self.assertEqual({"task", "records"}, set(task))
        self.assertNotIn("decisions", task["records"][0])

    def write_decision(self, ident, text=None, **change):
        """Change a decision of the project, or make one from another when `change` has an ID."""
        source = self.project / "graph" / ident
        folder = self.project / "graph" / change.get("id", ident)
        if folder != source:
            shutil.copytree(source, folder)
        (folder / "node.json").write_text(json.dumps({**self.manifest(ident), **change}, indent=2) + "\n", encoding="utf-8")
        if text is not None:
            (folder / "text.md").write_text(text, encoding="utf-8")

    def test_the_gate_names_the_decisions_and_a_record_stays_open_when_one_of_its_own_changed(self):
        self.install(record.DECISIONS)
        ids = {m["name"]: i for i, m in tools.manifests(str(self.project)).items()}
        self.at_gate(1)
        summary = self.gate(1)["summary"]
        self.assertIn("Recommended: The yellow one, which goes dark after a minute.\nFollows the decision "
                      "light.sleeping-neighbours\nFollows the decision light.one-kind-of-bulb\n", summary)
        self.assertIn("Recommended: No lower than a person's hip.\nFollows the decision light.animals\n", summary)
        self.assertEqual(3, summary.count("Follows the decision"))
        # One gate, and a change to the decisions of each of three records: one is reworded, and a new one about the bell
        # takes the place of the one about the sensor. The fourth record is about none of these nodes.
        self.write_decision(ids["one-kind-of-bulb"], text="There is one kind of bulb in the house, a white one.\n")
        new = "ADR-01a2a072-65cb-7417-984e-000000000000"
        self.write_decision(ids["animals"], text="The bell is never louder than a voice.\n", id=new, name="quiet-bell",
                            parent=ids["door"], about=[ids["bell"]], supersedes=ids["animals"])
        self.write_decision(ids["animals"], status="superseded", supersededBy=new)
        self.before = tree(self.project)
        self.decide(1, "approve")
        result = self.result()
        self.assertEqual({ids[n] for n in ("which-lamp", "how-low", "sound-of-the-bell")}, set(result["changed"]))
        self.assertEqual([ids["spare-key"]], [m["id"] for m in result["moved"]])
        self.assertEqual({ids["spare-key"]}, self.changed_nodes())
        self.assertEqual([], result["failed"])
        saved = json.loads((record.HERE / "replies.json").read_text(encoding="utf-8"))["briefs"]
        self.assertEqual([{"id": ids[n], **saved[ids[n]]} for n in
                          ("which-lamp", "how-low", "sound-of-the-bell", "spare-key")], result["briefs"])

    def test_decisions_split_the_batches_and_a_record_they_make_too_long_is_left_out(self):
        self.install(record.DECISIONS)
        ids = {m["name"]: i for i, m in tools.manifests(str(self.project)).items()}
        # The first two records share a decision that takes half a request. Counted for each of them, it would part them.
        half = "Nothing here may shine for long. " * 3600
        self.write_decision(ids["sleeping-neighbours"], text=half)
        self.write_decision(ids["oil-in-autumn"], text=half)
        self.write_decision(ids["oil-in-autumn"], text=half * 2, id="ADR-01a2a072-65cb-7417-984e-000000000000",
                            name="loud-bell", about=[ids["bell"]])
        self.env["CENTURION_CLAUDE"] = str(self.stand_in(lambda saved: saved["refused_first"].update(brief={})))
        self.at_gate(1)
        tasks = map(self.task_of, self.prompts())
        batches = {tuple(r["id"] for r in t["records"]): [d["id"] for d in t["decisions"]]
                   for t in tasks if t["task"] == "brief"}
        self.assertEqual({(ids["which-lamp"], ids["how-low"]):
                          [ids[n] for n in ("sleeping-neighbours", "one-kind-of-bulb", "animals")],
                          (ids["spare-key"],): [ids["oil-in-autumn"]]}, batches)
        self.decide(1, "reject")
        result = self.result()
        self.assertEqual(([ids["sound-of-the-bell"]], []), (result["oversized"], result["waiting"]))
        self.assertEqual({ids[n] for n in ("which-lamp", "how-low", "spare-key")}, set(result["left"]))

    def test_the_group_step_refuses_what_a_gate_could_not_show(self):
        self.install(record.PROPOSALS)
        case = json.loads((record.testdata("group") / "cases/backlog.json").read_text(encoding="utf-8"))
        rows = case["input"]["records"][:13]
        members = [r["id"] for r in rows]

        def group(records, recommendation="Because."):
            return {"title": "One", "recommendation": recommendation, "records": records}

        bad = {
            "has 13 records, not 1 to 12": (rows, [group(members)]),
            members[0] + " is in more than one place": (rows[:3], [group(members[:3]), group(members[:1])]),
            members[1] + " is in more than one place": (rows[:3], [group(members[:3] + members[1:2])]),
            "it leaves out " + members[2]: (rows[:3], [group(members[:2])]),
            "is too long to show at one gate": (rows[:3], [group(members[:3], "x" * 15000)]),
            # The gate also names what each choice follows.
            "One\\\" is too long to show": ([{**rows[0], "follows": ["d" * 100] * 80}], [group(members[:1])]),
        }
        for number, (why, (records, groups)) in enumerate(bad.items()):
            with self.subTest(why=why):
                self.refused_twice(self.step("group", "twice-%d" % number, records,
                                             lambda saved: saved.update(groups=groups)), why)
        # The same rows, grouped well, pass, also when only the first reply had the fault. Each keeps its choice.
        for number, first in enumerate(({}, {"repeat": members[:1]}, {"leave_out": members[2:3]})):
            with self.subTest(first=first):
                run = self.step("group", "once-%d" % number, rows[:3], lambda saved: saved.update(
                    groups=[group(members[:3])], refused_first={"brief": {}, "group": first}))
                self.assertEqual("completed", run["status"], run)
                self.assertEqual([[{"id": r["id"], "choice": r["choice"]} for r in rows[:3]]],
                                 [g["records"] for g in run["result"]["groups"]])

    def test_a_grouping_that_is_refused_twice_ends_the_run_before_any_gate(self):
        self.install(record.PROPOSALS)
        ident = next(i for i, m in tools.manifests(str(self.project)).items() if m["name"] == "water-by-photo")

        def left_out(saved):
            saved["groups"] = [g for g in saved["groups"] if ident not in g["records"]]
            saved["refused_first"]["group"] = {}
        self.env["CENTURION_CLAUDE"] = str(self.stand_in(left_out))
        run = self.go_on()
        self.assertEqual("failed", run["status"], run)
        self.assertIn("it leaves out " + ident, json.dumps(run))
        self.in_words(run)
        self.assertEqual([], json.loads(self.centurion("gate", "list", run["id"]).stdout)["gates"])
        self.assertEqual(set(), self.changed_nodes())

    def group_rows(self, count):
        """Rows of the backlog with a brief and a choice, each cheap to undo, and their IDs."""
        case = json.loads((record.testdata("group") / "cases/backlog.json").read_text(encoding="utf-8"))
        rows = [{**r, "undo": "cheap"} for r in case["input"]["records"][:count]]
        return rows, [r["id"] for r in rows]

    def test_the_records_left_alone_are_placed(self):
        self.install(record.PROPOSALS)
        rows, ids = self.group_rows(7)
        rows[0]["undo"], rows[5]["undo"] = "one-way", "costly"
        first = [{"title": "Shared", "recommendation": "Because.", "records": [ids[1], ids[3]]},
                 *({"title": "Alone %d" % n, "recommendation": "Why %d." % n, "records": [ids[n]]} for n in (0, 2, 4, 5, 6))]
        places = {"joins": [{"record": ids[0], "group": 1}],
                  "groups": [{"title": "New", "recommendation": "Both.", "records": [ids[6], ids[5]]}]}
        run = self.step("group", "placed", rows, lambda saved: saved.update(
            groups=first, places=places, refused_first={"group": {}, "place": {}}))
        self.assertEqual("completed", run["status"], run)

        def group(title, recommendation, undo, *members):
            return {"title": title, "recommendation": recommendation, "undo": undo,
                    "records": [{"id": ids[n], "choice": rows[n]["choice"]} for n in members]}
        # A dearer record makes its group dearer, and the oldest record decides the order.
        self.assertEqual([group("Shared", "Because.", "one-way", 0, 1, 3), group("Alone 2", "Why 2.", "cheap", 2),
                          group("Alone 4", "Why 4.", "cheap", 4), group("New", "Both.", "costly", 5, 6)],
                         run["result"]["groups"])
        # The stand-in says 0.001 for each turn.
        self.assertAlmostEqual(0.002, run["result"]["cost_usd"])
        _, prompt = self.prompts()
        task = self.task_of(prompt)
        self.assertEqual("place", task["task"])
        self.assertEqual([{"group": 1, "title": "Shared", "recommendation": "Because.", "records": [
            {"id": ids[n], "name": rows[n]["name"], "choice": rows[n]["choice"]} for n in (1, 3)]}], task["groups"])
        self.assertEqual([ids[n] for n in (0, 2, 4, 5, 6)], [r["id"] for r in task["records"]])
        for asked in task["records"]:
            row = next(r for r in rows if r["id"] == asked["id"])
            self.assertEqual({k: row[k] for k in ("text", "options", "brief", "choice", "undo")},
                             {k: asked[k] for k in ("text", "options", "brief", "choice", "undo")})

    def test_records_are_placed_only_when_one_is_alone_beside_another_group(self):
        self.install(record.PROPOSALS)
        rows, ids = self.group_rows(4)
        for name, groups, turns in (("one group", [ids], 1), ("one record", [ids[:1]], 1),
                                    ("none alone", [ids[:2], ids[2:]], 1), ("all alone", [[i] for i in ids], 2)):
            with self.subTest(name):
                run = self.step("group", name.replace(" ", "-"), rows[:sum(map(len, groups))], lambda saved: saved.update(
                    groups=[{"title": "t", "recommendation": "r", "records": g} for g in groups],
                    places={"joins": [], "groups": []}, refused_first={"group": {}, "place": {}}))
                self.assertEqual("completed", run["status"], run)
                self.assertEqual(groups, [[r["id"] for r in g["records"]] for g in run["result"]["groups"]])
                self.assertEqual(turns, len(self.prompts()))
                self.assertAlmostEqual(turns * 0.001, run["result"]["cost_usd"])

    def test_a_bad_placing_is_refused_and_repaired(self):
        self.install(record.PROPOSALS)
        rows, ids = self.group_rows(27)

        def join(n, group=1):
            return {"record": ids[n], "group": group}

        def new(*members, title="New", recommendation="Both."):
            return {"title": title, "recommendation": recommendation, "records": [ids[n] for n in members]}
        # Records 0 to 11 are one group, 12 and 13 another whose text nearly fills a gate, and the others are alone.
        held = sum(len((r["name"] + r["brief"] + r["choice"]).encode()) + 100 for r in rows[12:14])
        first = [new(*range(12), title="Full"), new(12, 13, title="Long", recommendation="x" * (15000 - held - len("Long"))),
                 *(new(n, title="Alone %d" % n) for n in range(14, 27))]
        bad = {
            "no such record": ([{"record": "Q-none", "group": 1}], [], "Q-none is not one of the records left alone"),
            "join of a grouped record": ([join(0, 2)], [], ids[0] + " is not one of the records left alone"),
            "new group of a grouped record": ([], [new(14, 0)], ids[0] + " is not one of the records left alone"),
            "joined twice": ([join(14), join(14, 2)], [], ids[14] + " is in more than one place"),
            "joined and grouped": ([join(14)], [new(14, 15)], ids[14] + " is in more than one place"),
            "twice in one group": ([], [new(14, 14)], ids[14] + " is in more than one place"),
            "in two new groups": ([], [new(14, 15), new(15, 16)], ids[15] + " is in more than one place"),
            "group 0": ([join(14, 0)], [], "there is no group 0 for " + ids[14]),
            "group 3": ([join(14, 3)], [], "there is no group 3 for " + ids[14]),
            "new group of one": ([], [new(14)], "has fewer than 2 records"),
            "new group of 13": ([], [new(*range(14, 27))], "would have 13 records, more than 12"),
            "no title": ([], [new(14, 15, title="")], "new group 1 has no title or no recommendation"),
            "no recommendation": ([], [new(14, 15, recommendation="")], "new group 1 has no title or no recommendation"),
            "13th record joins": ([join(14)], [], 'the group "Full" would have 13 records, more than 12'),
            "gate overfilled by a join": ([join(14, 2)], [], 'the group "Long" would be too long to show at one gate'),
            "new group too long": ([], [new(14, 15, recommendation="x" * 15000)],
                                   'the group "New" would be too long to show at one gate'),
        }
        good = {"joins": [], "groups": [new(14, 15)]}
        for number, (name, (joins, groups, why)) in enumerate(bad.items()):
            with self.subTest(name):
                run = self.step("group", "once-%d" % number, rows, lambda saved: saved.update(
                    groups=first, places=good, refused_first={"group": {}, "place": {"joins": joins, "groups": groups}}))
                self.assertEqual("completed", run["status"], run)
                self.assertEqual([ids[:12], ids[12:14], ids[14:16], *([i] for i in ids[16:])],
                                 [[r["id"] for r in g["records"]] for g in run["result"]["groups"]])
                prompts = self.prompts()
                self.assertEqual(3, len(prompts))
                self.assertIn(why, prompts[-1][:prompts[-1].index('{"')])
                self.assertAlmostEqual(0.003, run["result"]["cost_usd"])
        run = self.step("group", "twice", rows, lambda saved: saved.update(
            groups=first, places={"joins": [join(14, 3)], "groups": []}, refused_first={"group": {}, "place": {}}))
        self.refused_twice(run, "there is no group 3 for " + ids[14])
        self.assertEqual("invalid_places", run["error"]["code"])

    def test_a_placing_that_is_refused_twice_ends_the_run_before_any_gate(self):
        self.install(record.PROPOSALS)
        self.env["CENTURION_CLAUDE"] = str(self.stand_in(
            lambda saved: saved.update(places=saved["refused_first"]["place"])))
        run = self.go_on()
        self.assertEqual("failed", run["status"], run)
        self.assertIn("there is no group 2", json.dumps(run))
        self.assertEqual([], json.loads(self.centurion("gate", "list", run["id"]).stdout)["gates"])
        self.assertEqual(set(), self.changed_nodes())

    def test_a_move_that_was_made_counts_though_the_command_was_refused(self):
        # As after a crash: forma moved the record, and the command did not end well. Once, for the first move.
        self.install(record.PROPOSALS, wrapper="""
"$FORMA" "$@" || exit
if [ "$1" = record ] && [ ! -e "$0.cut" ]; then
  : >"$0.cut"
  exit 1
fi
""")
        ids = {m["name"]: i for i, m in tools.manifests(str(self.project)).items()}
        self.at_gate(1)
        self.decide(1, "approve")
        self.at_gate(2)
        self.assertTrue((self.tmp / "wrapper/forma.cut").exists())
        self.assertEqual("accepted", self.manifest(ids["skip-when-wet"])["status"])
        self.decide(2, "reject")
        result = self.result()
        self.assertEqual({ids["skip-when-wet"], ids["no-forecast"]}, {m["id"] for m in result["moved"]})
        self.assertEqual(([], []), (result["failed"], result["changed"]))

    def test_a_record_stays_open_when_the_intent_of_its_node_changed(self):
        self.install(record.PROPOSALS)
        ids = {m["name"]: i for i, m in tools.manifests(str(self.project)).items()}
        self.at_gate(1)
        # Of the two records of this group, only the proposal is about the weather service.
        node = {**self.manifest(ids["weather-service"]), "intent": "Tells the forecast for a place, for a fee."}
        path = self.project / "graph" / ids["weather-service"] / "node.json"
        path.write_text(json.dumps(node, indent=2) + "\n", encoding="utf-8")
        self.decide(1, "approve")
        self.at_gate(2)
        self.decide(2, "reject")
        result = self.result()
        self.assertEqual([ids["skip-when-wet"]], result["changed"])
        self.assertEqual([ids["no-forecast"]], [m["id"] for m in result["moved"]])
        self.settled(ids["skip-when-wet"], "open")

    def test_a_question_somebody_answered_otherwise_is_not_counted_as_moved(self):
        self.install(record.PROPOSALS)
        ids = {m["name"]: i for i, m in tools.manifests(str(self.project)).items()}
        self.at_gate(1)
        subprocess.run([str(self.tmp / "forma"), "record", "--answer", "Skip the day.", str(self.project),
                        ids["no-forecast"], "answered"], check=True, capture_output=True)
        self.decide(1, "approve")
        self.at_gate(2)
        self.decide(2, "reject")
        result = self.result()
        self.assertEqual([ids["no-forecast"]], result["changed"])
        self.assertEqual([ids["skip-when-wet"]], [m["id"] for m in result["moved"]])
        self.settled(ids["no-forecast"], "answered", answer="Skip the day.")

    def granted(self, run_id):
        """The folders a run may start a program in, as Centurion's store holds its grants."""
        with contextlib.closing(sqlite3.connect("file:%s?mode=ro" % self.database, uri=True)) as store:
            rows = store.execute("SELECT * FROM run_capability_grants WHERE run_id = ?", (run_id,)).fetchall()
        return {found for row in rows for value in row if isinstance(value, str)
                for found in re.findall(r'"worktree":"([^"]+)"', value)}

    def test_one_registration_serves_two_projects_and_a_run_is_granted_its_own_folder_only(self):
        self.install(record.PROPOSALS)
        first, self.project = self.project, self.tmp / "other"
        shutil.copytree(record.PROPOSALS / "graph", self.project / "graph")
        second, runs = self.project, {}
        for key, folder in (("first", first), ("second", second)):
            self.project = folder
            run = self.go_on(key)
            self.assertEqual("waiting_user", run["status"], run)
            runs[folder] = run["id"]
        for folder, run_id in runs.items():
            self.assertEqual({str(folder)}, self.granted(run_id))
        # A run of one does not start forma in the other's folder: a copy of the workflow that tries is refused.
        script = Path(self.env["FORMA_HOME"]) / "workflows/queue/queue.lua"
        text = script.read_text(encoding="utf-8")
        asks = "encode({ name = key, argv = json.array(argv) })"
        self.assertIn(asks, text)
        script.write_text(text.replace(asks, 'encode({ name = key, cwd = "../%s", argv = json.array(argv) })' % second.name),
                          encoding="utf-8")
        # Changed, the workflow is not the one that was approved.
        self.approve(script.parents[1], self.forma)
        self.project, self.database = first, self.tmp / "escape.db"
        ran = self.centurion("workflow", "install", *[n for n in self.versions if n.startswith("forma/queue")])
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        run = self.go_on("escape")
        self.assertEqual("failed", run["status"], run)
        self.assertRegex(json.dumps(run["error"]), "cwd|worktree")

    def test_an_empty_queue_ends_with_no_gate(self):
        self.install(record.PROPOSALS)
        for ident, m in tools.manifests(str(self.project)).items():
            if m["kind"] in ("question", "proposal"):
                shutil.rmtree(self.project / "graph" / ident)
        self.assertEqual({f: [] for f in ("briefs", "groups", "moved", "left", "changed", "failed", "waiting", "oversized")},
                         self.result())

    def test_a_group_forma_cannot_move_is_reported_and_the_run_goes_on(self):
        self.install(record.PROPOSALS)
        ids = {m["name"]: i for i, m in tools.manifests(str(self.project)).items()}
        self.at_gate(1)
        # An unlisted file is a lint error, and forma moves no record of a graph that has one.
        stray = self.project / "graph" / ids["timer"] / "stray.txt"
        stray.write_text("left behind\n", encoding="utf-8")
        self.decide(1, "approve")
        self.at_gate(2)
        stray.unlink()
        self.assertEqual(set(), self.changed_nodes())
        self.decide(2, "approve")
        result = self.result()
        self.assertEqual({ids["skip-when-wet"], ids["no-forecast"]}, {f["id"] for f in result["failed"]})
        self.assertTrue(all(f["error"] for f in result["failed"]))
        self.assertEqual([ids["water-by-photo"]], [m["id"] for m in result["moved"]])

    def test_a_record_too_long_for_any_turn_is_left_out_and_a_queue_of_nothing_else_fails(self):
        self.install(record.PROPOSALS)
        ids = {m["name"]: i for i, m in tools.manifests(str(self.project)).items()}
        text = self.project / "graph" / ids["no-forecast"] / "text.md"
        text.write_text("The forecast is late again.\n" * 9000, encoding="utf-8")
        self.at_gate(1)
        self.decide(1, "reject")
        self.at_gate(2)
        self.decide(2, "reject")
        result = self.result()
        self.assertEqual(([ids["no-forecast"]], []), (result["oversized"], result["waiting"]))
        self.assertEqual({ids["skip-when-wet"], ids["water-by-photo"]}, set(result["left"]))
        self.assertEqual(set(result["left"]), {b["id"] for b in result["briefs"]})
        for name in ("skip-when-wet", "water-by-photo"):
            shutil.rmtree(self.project / "graph" / ids[name])
        run = self.go_on("nothing-fits")
        self.assertEqual(("failed", "record_too_long"), (run["status"], run["error"]["code"]))

    def test_a_queue_of_long_options_leaves_the_newest_waiting_and_reaches_a_gate(self):
        # The group turn holds each record's choice beside its options. Counted without it these twenty fit, and the turn
        # was refused as too large, after the briefs were paid for.
        many = self.long_records(20, 5000)
        self.at_gate(1)
        self.assertIn(": %s\n" % many[0], self.gate(1)["summary"])
        self.assertEqual(set(), self.changed_nodes())
        result = self.reject_all()
        self.assertTrue(result["left"] and result["waiting"])
        self.assertEqual(many, result["left"] + result["waiting"])

    def test_long_choices_split_the_batches_and_one_no_reply_or_gate_can_hold_is_left_out(self):
        # A reply repeats each choice, and Centurion takes none over 65,536 bytes. Seven of these choices are more. The
        # first record has a choice that fills a reply. The second has one that fills a gate, and so does the third with
        # what its asker recommended.
        long = self.long_records(11, 10000, first=(60000, 14500, 6000))
        many = long[3:]
        self.at_gate(1)
        batches = [[r["id"] for r in t["records"]] for t in map(self.task_of, self.prompts()) if t["task"] == "brief"]
        self.assertEqual(2, len(batches))
        result = self.reject_all()
        self.assertEqual(long[:3], result["oversized"])
        self.assertEqual(many, result["left"] + result["waiting"])
        self.assertEqual(result["left"], sorted(i for b in batches for i in b))
        self.assertGreater(len(result["left"]) * 10000, 65536)

    def long_records(self, count, length, first=()):
        """Install a graph with only this many questions, whose options are this long. The oldest have the lengths in
        `first` instead, and a recommendation. The stand-in chooses the other option for each, and groups them so that a
        gate can show them. Their IDs."""
        self.install(record.PROPOSALS)
        ids = {m["name"]: i for i, m in tools.manifests(str(self.project)).items()}
        asked = self.manifest(ids["no-forecast"])
        del asked["recommend"]
        many = ["Q-01a29f2b-156c-777f-9328-%012d" % n for n in range(count)]
        lengths = [*first, *[length] * (count - len(first))]
        options = {i: [word + " the plant. " + "x" * size for word in ("Water", "Skip")] for i, size in zip(many, lengths)}
        for n, ident in enumerate(many):
            folder = self.project / "graph" / ident
            shutil.copytree(self.project / "graph" / ids["no-forecast"], folder)
            (folder / "node.json").write_text(json.dumps(
                {**asked, "id": ident, "name": "long-%d" % n, "options": options[ident],
                 **({"recommend": options[ident][1]} if n < len(first) else {})}, indent=2), encoding="utf-8")
        for name in ("skip-when-wet", "no-forecast", "water-by-photo"):
            shutil.rmtree(self.project / "graph" / ids[name])
        self.before = tree(self.project)
        size = 15000 // (length + 1000)

        def reply(saved):
            saved["briefs"] = {i: {"brief": "b" * 700, "choice": options[i][0]} for i in many}
            saved["groups"] = [{"title": many[n], "recommendation": "Because.", "records": many[n:n + size]}
                               for n in range(0, count, size)]
            saved["places"] = saved["refused_first"]["place"] = {"joins": [], "groups": []}
        self.env["CENTURION_CLAUDE"] = str(self.stand_in(reply))
        return many

    def reject_all(self):
        """Reject every group from the first on, and return the result."""
        number, run = 1, None
        while run is None or run["status"] == "waiting_user":
            self.decide(number, "reject")
            number, run = number + 1, self.go_on()
        self.assertEqual("completed", run["status"], run)
        return run["result"]


if __name__ == "__main__":
    unittest.main()
