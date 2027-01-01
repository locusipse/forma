"""The intake loop in loops/: with a Centurion that has `eval`, its eval passes
on the recordings and whole runs stop where they must. No model is called: the
stand-in in loops/intake/testdata/ answers each turn from saved replies.
"""
import copy
import hashlib
import json
from pathlib import Path
import re
import shutil
import subprocess
import sys
import time
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

from loop_runs import (LOOPS, PERSON, ROOT, SKILLS, Runs, WithCenturion, as_a_person, beside, broken_host, record_of,  # noqa: E402
                       tree)
from evals import cases, intake, tools  # noqa: E402
import offline  # noqa: E402

record = record_of("intake")
SAVED = json.loads((record.HERE / "replies.json").read_text(encoding="utf-8"))["drops"]


def load_tests(_loader, suite, _pattern):
    return beside(suite)


class EvalCases(unittest.TestCase):
    def test_the_cases_hold_what_forma_gives_for_their_drops(self):
        for each in record.EVAL_CASES:
            with self.subTest(each[0]):
                case = json.loads((record.CASES / (each[0] + ".json")).read_text(encoding="utf-8"))
                self.assertEqual(record.eval_case(*each), case, "run loops/intake/testdata/record.py")

    def test_every_kept_drop_and_every_case_file_is_run(self):
        names = [name for name, _, _ in record.EVAL_CASES]
        self.assertEqual(sorted(names), sorted(p.stem for p in record.CASES.iterdir()))
        listed = (LOOPS / "intake/draft/draft_eval.lua").read_text(encoding="utf-8")
        for name in names:
            self.assertIn('"cases/%s.json"' % name, listed)
        self.assertEqual({c.name for c in cases.all_cases("intake")}, {source for _, source, _ in record.EVAL_CASES})


class Eval(WithCenturion):
    record = record

    def test_the_eval_passes_replayed(self):
        ran = offline.evaluate(self.program, self.tmp, record.FAKE, "intake")
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("%d passed, 0 failed" % len(record.EVAL_CASES), ran.stdout)

    def test_each_check_fails_a_draft_that_has_its_fault(self):
        # The loop takes each of these: only the checks and the program can tell that they are wrong.
        def words(saved):
            saved["after-the-meeting"]["repair"]["statements"][0]["words"] = "how many copies there will be"

        def lines(saved):
            saved["the-van"]["first"]["statements"].append(
                {"node": "@round", "part": "intent", "first": 1, "last": 1, "words": "the van"})
            saved["the-van"]["first"]["statements"] = [s for s in saved["the-van"]["first"]["statements"] if s["last"] != 4]

        def choices(saved):
            question = saved["early-swimmers"]["first"]["edits"][1]
            question["manifest"] = {k: v for k, v in question["manifest"].items() if k not in ("options", "undo")}
            question["manifest"]["kind"] = "decision"

        def asks(saved):
            saved["most-wanted"]["first"] = saved["most-wanted"]["answered"]

        def kinds(saved):
            saved["sunday"]["refused"]["edits"].append({"op": "remove", "node": "=machines.book-an-hour"})

        def rule(saved):
            saved["sunday"]["refused"]["edits"].append({"op": "add", "node": "@rule", "text": "It is so.", "manifest": {
                "kind": "decision", "name": "rule", "parent": "=machines", "about": ["=machines.rota"]}})

        def change(saved):
            for fault in (words, lines, choices, asks, kinds, rule):
                fault(saved["drops"])
        root = self.checkout()
        # The replies to the case `contradiction-answered` are as they were, so it says what the others are measured by.
        offline.evaluate(self.program, self.tmp, self.stand_in(change), "intake", "--live", "--max-usd", "1", cwd=root / "loops")
        report = json.loads((self.tmp / "out/report.json").read_text(encoding="utf-8"))
        missed = {c["name"]: {s["name"] for s in c["scores"] if not s["met"]} for e in report["evals"] for c in e["cases"]}
        for case, check in (("two-systems", "words"), ("new-system", "lines"), ("open-choice", "choices"),
                             ("contradiction", "asks_or_edits"), ("no-place", "kinds"), ("no-place", "choices")):
            self.assertIn(check, missed[case])
        self.assertEqual(set(), missed["contradiction-answered"])


def question(name, first=1, words="?"):
    """A reply that adds one question about the rota, stated in a line of the drop."""
    return {"name": "ask-" + name, "text": "Adds one question.", "undo": "cheap",
            "edits": [{"op": "add", "node": "@q", "text": "Is it so?", "manifest": {
                "kind": "question", "name": name, "parent": "=machines", "about": ["=machines.rota"],
                "options": ["Yes.", "No."], "undo": "cheap"}}],
            "statements": [{"node": "@q", "part": "node", "first": first, "last": first, "words": words}]}


NOTHING = {"text": "There is nothing for the graph in it."}


class Loop(Runs):
    record, loop = record, "intake"

    def start(self, name, replies=None, afterwards="", **options):
        """Install the loop for the project of a case, with the drop it holds."""
        self.install(Path(cases.load("intake", name).project_dir()), **options)
        self.answer_with(replies, afterwards)

    def start_with(self, drops, replies, afterwards="", records=None, **options):
        """Install the loop for the laundry's project, with these drops in place of its own, oldest first, and with these
        records about its rota added, in which `=name` is the ID of a node before it."""
        source = self.tmp / "source"
        shutil.copytree(Path(cases.load("intake", "no-place").project_dir()) / "graph", source / "graph")
        for folder in source.glob("graph/DROP-*"):
            shutil.rmtree(folder)
        for name, record in (records or {}).items():
            ids = {m["name"]: i for i, m in tools.manifests(str(source)).items()}
            cited = [{**c, "ref": ids[c["ref"][1:]]} for c in record.get("cites", [])]
            folder = source / "graph" / name
            folder.mkdir()
            (folder / "text.md").write_text("Says " + name + ".\n", encoding="utf-8")
            (folder / "node.json").write_text(json.dumps({
                "forma": "node", "version": 1, "name": name, "parent": ids["machines"], "about": [ids["rota"]],
                **record, **({"cites": cited} if cited else {}),
                "files": [{"path": "text.md", "type": "prose"}]}), encoding="utf-8")
            subprocess.run([tools.forma_path(), "fmt", "graph"], cwd=source, check=True, capture_output=True)
        for name, text in drops:
            subprocess.run([tools.forma_path(), "drop", "--name", name, str(source), "-"], input=text, text=True, check=True,
                           capture_output=True)
        self.install(source, **options)
        self.answer_with(replies, afterwards)

    def start_in_source(self, source, replies):
        self.install(source)
        self.answer_with(replies)

    def in_a_project_folder(self, person=True, wrapper=None):
        """Start as `start` does, with the graph moved into a project folder. The person's identity is in their git
        configuration alone, and their input is what `forma intake --start-input` prints."""
        self.start("two-systems", wrapper=wrapper)
        as_a_person(self.env)
        self.env["FORMA_HOME"] = str(self.tmp / "forma-home")
        code = self.tmp / "code"
        code.mkdir()
        self.git(code, "init", "-q")
        subprocess.run([str(self.forma), "project", "new", "--name", "laundry", str(code)], env=self.env, check=True,
                       capture_output=True)
        folder, = (self.tmp / "forma-home/projects").iterdir()
        shutil.rmtree(folder / "graph")
        shutil.copytree(self.project / "graph", folder / "graph")
        self.git(folder, "add", "-A")
        self.git(folder, "commit", "-q", "-m", "a graph")
        self.project, self.before, self.database = folder, tree(folder), self.tmp / "folder.db"
        if not person:
            (Path(self.env["HOME"]) / ".gitconfig").unlink()
            return
        ran = subprocess.run([str(self.forma), "intake", "--start-input", str(folder)], env=self.env, capture_output=True,
                             text=True, timeout=60)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        read = json.loads(ran.stdout)
        # A wrapper stands in forma's place: the input names the program that answered, so name the wrapper.
        if wrapper:
            read["forma"] = str(self.forma)
        self.assertEqual((str(folder), str(self.forma)), (read["project"], read["forma"]))
        # The name and the email, and no path of the person's ignore file.
        self.assertEqual([None], [who.get("ignore") for who in json.loads(read["git"]).values()], read)
        self.input = json.dumps(read)

    def git(self, folder, *args):
        return subprocess.run(["git", "-C", str(folder), *args], env=self.env, check=True, capture_output=True, text=True).stdout

    def refused_before_a_model_turn(self, why):
        run = self.go_on()
        self.assertEqual("failed", run["status"], run)
        self.assertEqual("cannot_commit", run["error"]["code"], run)
        self.assertIn(why, run["error"]["message"])
        self.assertFalse((self.tmp / "stand-in/prompts.jsonl").exists(), "a model turn was asked")
        self.assertEqual(set(), self.changed_nodes())

    def test_in_a_project_folder_an_approved_change_is_applied_and_committed_as_the_person(self):
        self.in_a_project_folder()
        self.waits("approval-1")
        self.say("approve", "approval-1")
        change, = self.done()["change_sets"]
        self.assertEqual("accepted", change["status"], change)
        self.assertEqual("accepted", self.manifest(change["proposal"])["status"])
        who = PERSON + " / " + PERSON + " / "
        self.assertEqual(who + "Specs: written from the graph\n" + who + "Accept: copies-and-late-no\n",
                         self.git(self.project, "log", "-2", "--format=%an <%ae> / %cn <%ce> / %s"))
        # The specs a build reads are there and committed.
        self.assertTrue(list((self.project / "generated/specs").glob("*.md")))
        self.assertEqual("", self.git(self.project, "status", "--porcelain", "--", "graph", "generated"))
        self.lints()

    def ignores(self, *patterns):
        """Hide these from git for the person, in their global ignore file alone."""
        with (Path(self.env["HOME"]) / "ignored").open("a", encoding="utf-8") as f:
            f.write("".join(p + "\n" for p in patterns))

    def committed(self):
        return self.git(self.project, "log", "-1", "--format=", "--name-only")

    def test_in_a_project_folder_a_hidden_file_only_the_person_ignores_stops_nothing_and_is_not_committed(self):
        self.in_a_project_folder()
        self.ignores(".DS_Store")
        at_start = self.project / "graph/.DS_Store"
        at_start.write_text("x", encoding="utf-8")
        self.waits("approval-1")
        proposal = next(i for i in self.changed_nodes() if i.startswith("PROP-"))
        later = self.project / "graph" / proposal / ".DS_Store"
        later.write_text("x", encoding="utf-8")
        self.say("approve", "approval-1")
        self.assertEqual(["accepted"], [c["status"] for c in self.done()["change_sets"]])
        self.assertNotIn(".DS_Store", self.committed())
        self.assertTrue(at_start.exists() and later.exists())

    def test_in_a_project_folder_an_unlisted_file_found_after_the_gate_is_named_with_what_to_do(self):
        self.in_a_project_folder()
        self.ignores("*.local")
        self.waits("approval-1")
        product = next(p.parent for p in self.project.glob("graph/PROD-*/node.json"))
        stray = product / "notes.local"
        stray.write_text("x", encoding="utf-8")
        self.say("approve", "approval-1")
        change, = self.done()["change_sets"]
        self.assertEqual("open", change["status"], change)
        for words in ("notes.local", "forma record %s accepted" % change["proposal"]):
            self.assertIn(words, change["error"])
        self.assertTrue(stray.exists())
        self.assertIn("forma record %s rejected" % change["proposal"], change["error"])
        stray.unlink()
        subprocess.run([str(self.forma), "record", change["proposal"], "accepted"], cwd=self.project, env=self.env, check=True,
                       capture_output=True)
        self.assertEqual("accepted", self.manifest(change["proposal"])["status"])
        self.assertIn(change["proposal"], self.committed())

    def approved_and_not_committed(self, why, spoil):
        self.in_a_project_folder()
        self.waits("approval-1")
        head = self.git(self.project, "rev-parse", "HEAD")
        spoil()
        self.say("approve", "approval-1")
        result = self.done()
        change, = result["change_sets"]
        self.assertEqual("applied_not_committed", change["status"], change)
        # Said at the end of the result too, for who reads only that.
        self.assertEqual(1, len(result["not_committed"]), result)
        self.assertIn("forma record %s accepted" % change["proposal"], result["not_committed"][0])
        for words in ("is applied and", "not committed", why, "forma record %s accepted" % change["proposal"]):
            self.assertIn(words, change.get("error", ""), change)
        self.assertNotIn("rejected", change["error"])
        return head, change["proposal"]

    def accept_again(self, proposal):
        subprocess.run([str(self.forma), "record", proposal, "accepted"], cwd=self.project, env=self.env, check=True,
                       capture_output=True)
        self.assertIn(proposal, self.committed())
        self.assertEqual("", self.git(self.project, "status", "--porcelain", "--", "graph/" + proposal))

    def test_in_a_project_folder_a_lock_after_the_gate_is_reported_and_can_be_committed_later(self):
        lock = []

        def spoil():
            lock.append(self.project / ".git/index.lock")
            lock[0].write_text("", encoding="utf-8")

        head, proposal = self.approved_and_not_committed("index.lock", spoil)
        self.assertEqual(head, self.git(self.project, "rev-parse", "HEAD"))
        lock[0].unlink()
        self.accept_again(proposal)

    def test_in_a_project_folder_a_failed_commit_is_reported_to_a_run_with_no_input(self):
        def spoil():
            (self.project / ".git/index.lock").write_text("", encoding="utf-8")

        self.in_a_project_folder()
        for key, value in (("name", "Folder"), ("email", "folder@example.test")):
            self.git(self.project, "config", "user." + key, value)
        self.input = None
        self.waits("approval-1")
        spoil()
        self.say("approve", "approval-1")
        change, = self.done()["change_sets"]
        self.assertIn("is applied and not committed", change.get("error", ""), change)

    def test_in_a_project_folder_a_second_try_that_is_stopped_is_told_in_words(self):
        def spoil():
            (self.project / ".git/index.lock").write_text("", encoding="utf-8")
            # The second time the program is told to accept, it is killed.
            (self.tmp / "real").mkdir()
            shutil.copy(self.forma, self.tmp / "real/forma")
            self.forma.write_text("""#!/bin/sh
for last; do :; done
if [ "$last" = accepted ]; then
  [ -f "$0.once" ] && kill -9 $$
  : >"$0.once"
fi
exec '%s' "$@"
""" % (self.tmp / "real/forma"), encoding="utf-8")

        self.approved_and_not_committed("forma was stopped before it ended", spoil)

    def test_in_a_project_folder_nothing_is_applied_while_a_merge_is_in_progress(self):
        self.in_a_project_folder()
        self.waits("approval-1")
        self.git(self.project, "checkout", "-qb", "other")
        (self.project / "theirs.txt").write_text("x", encoding="utf-8")
        self.git(self.project, "add", "theirs.txt")
        self.git(self.project, "commit", "-qm", "theirs")
        self.git(self.project, "checkout", "-q", "-")
        self.git(self.project, "merge", "-q", "--no-ff", "--no-commit", "other")
        self.say("approve", "approval-1")
        change, = self.done()["change_sets"]
        # git could not commit it, so the change is not applied; it is kept, with what to do.
        self.assertEqual("open", change["status"], change)
        for words in ("a merge is in progress", "forma record %s accepted" % change["proposal"]):
            self.assertIn(words, change["error"])
        self.assertEqual("theirs.txt", self.git(self.project, "diff", "--cached", "--name-only").strip())
        self.git(self.project, "commit", "-qm", "merged")
        self.accept_again(change["proposal"])

    def sent_back_and_committed(self):
        self.waits("approval-1")
        self.say("reject", "approval-1", "--reason", "Keep the paper for now.")
        result = self.done()
        change, = result["change_sets"]
        self.assertEqual(("rejected", []), (change["status"], result["not_committed"]), result)
        self.assertNotIn("error", change)
        proposal = self.project / "graph" / change["proposal"]
        self.assertIn(change["proposal"], self.git(self.project, "log", "--format=", "--name-only"))
        self.assertIn('"rejected"', (proposal / "node.json").read_text(encoding="utf-8"))
        self.assertEqual("", self.git(self.project, "status", "--porcelain", "--", "graph"))

    def test_in_a_project_folder_a_change_set_that_is_sent_back_is_committed(self):
        self.in_a_project_folder()
        self.sent_back_and_committed()

    def test_in_a_project_folder_a_rejection_that_ended_before_its_commit_is_committed(self):
        marker = self.tmp / "cut"
        self.in_a_project_folder(wrapper="""case "$1 $*" in "record "*" rejected") if ! [ -e '%s' ]; then : >'%s'
  for a; do shift; [ "$a" = --commit ] || set -- "$@" "$a"; done; "$FORMA" "$@" >/dev/null; exit 1; fi;; esac
exec "$FORMA" "$@"
""" % (marker, marker))
        self.sent_back_and_committed()
        self.assertTrue(marker.exists())

    def test_in_a_project_folder_a_rejection_that_a_merge_refuses_keeps_the_reason_in_its_command(self):
        self.in_a_project_folder()
        self.waits("approval-1")
        (self.project / ".git/MERGE_HEAD").write_text(self.git(self.project, "rev-parse", "HEAD"), encoding="utf-8")
        self.say("reject", "approval-1", "--reason", "Keep the paper's list.")
        change, = self.done()["change_sets"]
        self.assertEqual("open", change["status"], change)
        self.assertIn("forma record --commit --notes 'Keep the paper'\\''s list.' %s rejected" % change["proposal"],
                      change["error"])

    def test_in_a_project_folder_an_unlisted_file_at_the_start_is_named_before_a_model_turn(self):
        self.in_a_project_folder()
        self.ignores("*.local")
        product = next(p.parent for p in self.project.glob("graph/PROD-*/node.json"))
        (product / "notes.local").write_text("x", encoding="utf-8")
        run = self.go_on()
        self.assertIn("notes.local", json.dumps(run))
        self.assertFalse((self.tmp / "stand-in/prompts.jsonl").exists(), "a model turn was asked")

    def test_in_a_project_folder_no_identity_is_told_before_a_model_turn(self):
        self.in_a_project_folder(person=False)
        self.refused_before_a_model_turn("git has no identity to commit with")

    def test_in_a_project_folder_no_git_is_told_before_a_model_turn(self):
        self.in_a_project_folder()
        # The program the bundle names now runs the same forma without a git on its PATH.
        (self.tmp / "real").mkdir()
        shutil.copy(self.forma, self.tmp / "real/forma")
        self.forma.write_text("#!/bin/sh\nPATH=/nonexistent exec '%s' \"$@\"\n" % (self.tmp / "real/forma"), encoding="utf-8")
        self.refused_before_a_model_turn("git cannot be run")

    def test_a_folder_that_is_no_project_folder_needs_no_git(self):
        self.start("two-systems", wrapper='PATH=/nonexistent exec "$FORMA" "$@"\n')
        self.waits("approval-1")
        self.say("approve", "approval-1")
        self.assertEqual(["accepted"], [c["status"] for c in self.done()["change_sets"]])

    def answer_with(self, replies, afterwards=""):
        self.env["CENTURION_CLAUDE"] = str(self.stand_in(lambda saved: saved["drops"].update(replies or {}), afterwards))

    def ids(self):
        """The IDs of the project's nodes by their own names."""
        return {m["name"]: i for i, m in tools.manifests(str(self.project)).items()}

    def tasks(self):
        """What each turn was asked, by turn: the line before the task, and the task."""
        out = []
        for prompt in self.prompts():
            said = prompt.rindex("Do the task below.")
            out.append((prompt[said:].split("\n")[0], json.JSONDecoder().raw_decode(prompt, prompt.index('{"', said))[0]))
        return out

    def waits(self, name, key="run"):
        """Go on to the gate with this name, the only one that waits, and return what it shows."""
        run = self.go_on(key)
        self.assertEqual("waiting_user", run["status"], run)
        self.run_id = run["id"]
        pending = [g for g in json.loads(self.centurion("gate", "list", run["id"]).stdout)["gates"] if g["status"] == "pending"]
        self.assertEqual([name], [g["name"] for g in pending])
        return pending[0]["summary"]

    def say(self, verb, gate, *options):
        ran = self.centurion("gate", verb, self.run_id, "--gate", gate, "--local", *options)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)

    def done(self, key="run"):
        run = self.go_on(key)
        self.assertEqual("completed", run["status"], run)
        return run["result"]

    def lints(self):
        self.assertEqual(0, tools.lint(str(self.project))[0], tools.lint(str(self.project))[2])

    def only_proposed(self, drop):
        """The graph has one proposal more and the drop is processed, and nothing else changed. The proposal's ID."""
        ids = self.ids()
        proposals = {i for i in ids.values() if i.startswith("PROP-")}
        self.assertEqual(proposals | {ids[drop]}, self.changed_nodes())
        self.assertEqual("processed", self.manifest(ids[drop])["status"])
        self.assertEqual(1, len(proposals))
        return proposals.pop()

    def test_the_gate_shows_each_check_and_names_the_nodes_with_none(self):
        added = [{"op": "add", "node": "@ledger", "manifest": {
            "kind": "library", "name": "ledger", "parent": "=music", "intent": "Keeps the count."}}]
        replies = {"after-the-meeting": {moment: {**reply, "edits": reply["edits"] + added}
                                         for moment, reply in SAVED["after-the-meeting"].items()}}
        self.start("two-systems", replies)
        summary = self.waits("approval-1")
        checks = summary.split("\nChecks, what a build is held to:\n", 1)[1].split("\n\n", 1)[0].split("\n")
        # What the drop does not say comes first, and each says which it is. A stated one has its words.
        self.assertTrue(checks[0].startswith("- [inferred] "), checks)
        self.assertTrue(any(line.startswith("- [stated] Adds evenings.calendar invariants[1]: ") for line in checks), checks)
        self.assertIn('  line 6: "the calendar shows who said no at once"', checks)
        self.assertTrue(any("look-before-buying accept[0]" in line for line in checks), checks)
        self.assertIn("\nNo check yet on: music.ledger. ", summary)
        for words in ("reject with a note", "forma:gap-check"):
            self.assertIn(words, summary.split("\nNo check yet on: ", 1)[1].split("\n", 1)[0])
        # The note is the person's to give: no turn is taken for it by itself. This drop has two, its first reply and
        # the one that mends it.
        self.assertEqual(2, len(self.tasks()))

    def test_an_approved_change_set_is_applied_whole(self):
        self.start("two-systems")
        summary = self.waits("approval-1")
        proposal, ids = self.only_proposed("after-the-meeting"), self.ids()
        for text in ("Change set copies-and-late-no, from the drop after-the-meeting\n", "Nodes: 2 added, 3 changed, 0 removed.",
                     "It decides the open question evenings.last-moment. Accepting marks it answered.", "Parts: 5 stated in the drop, 5 inferred.",
                     "  7: somebody please bring biscuits\n", '\n  line 6: "the calendar shows who said no at once"',
                     "record " + proposal, "Units gone stale: ", "Spent so far: 0.00 USD of at most 10.00."):
            self.assertIn(text, summary)
        # What was made up is shown before what the drop says.
        self.assertLess(summary.index("Inferred, not in the drop:"), summary.index("Stated in the drop:"))
        self.assertNotIn("Not shown here", summary)
        self.say("approve", "approval-1")
        result = self.done()
        change, = result["change_sets"]
        self.assertEqual({"drop": "after-the-meeting", "proposal": proposal, "name": "copies-and-late-no", "status": "accepted"},
                         {k: v for k, v in change.items() if k != "gate"})
        self.assertEqual(([], []), (result["left"], result["waiting"]))
        self.lints()
        now = self.ids()
        self.assertEqual({"look-before-buying", "no-until-it-begins"}, set(now) - set(ids))
        self.assertEqual({proposal, *(now[n] for n in ("after-the-meeting", "shelf", "calendar", "look-before-buying",
                                                       "no-until-it-begins", "last-moment"))}, self.changed_nodes())
        self.assertEqual("accepted", self.manifest(proposal)["status"])
        self.assertEqual("answered", self.manifest(now["last-moment"])["status"])
        # The first reply named lines the drop does not have, and the loop asked again.
        (first, _), (again, _) = self.tasks()
        self.assertEqual("Do the task below.", first)
        self.assertIn("statement 3 names lines the drop does not have: it has 1 to 7", again)
        self.assertAlmostEqual(0.002, result["cost_usd"])
        self.assertEqual([hashlib.sha256((ROOT / "plugins/forma" / p).read_bytes()).hexdigest() for p in
                          ("skills/steer/SKILL.md", "skills/author/SKILL.md", "references/graph-format.md")], result["skill_sha256"])

    def test_a_rejected_change_set_changes_nothing_and_its_notes_reach_the_next_run(self):
        other = question("whose-paper", 5, "the paper by the door can go")
        self.start("no-place", {"sunday": {"first": SAVED["sunday"]["refused"], "sent_back": other}})
        self.waits("approval-1")
        proposal = self.only_proposed("sunday")
        self.say("reject", "approval-1", "--reason", "Keep the paper for now.")
        result = self.done()
        self.assertEqual([(proposal, "rejected")], [(c["proposal"], c["status"]) for c in result["change_sets"]])
        self.assertEqual({proposal}, self.changed_nodes())
        self.assertEqual(("rejected", "Keep the paper for now."), tuple(self.manifest(proposal)[k] for k in ("status", "notes")))
        self.assertEqual("new", self.manifest(self.ids()["sunday"])["status"])

        self.assertIn("ask-whose-paper", self.waits("approval-1", "again"))
        sent_back = [task["sent_back"] for _, task in self.tasks()]
        self.assertEqual([[], [{"name": "two-hours-and-no-paper", "text": SAVED["sunday"]["refused"]["text"],
                                "notes": "Keep the paper for now."}]], sent_back)
        self.say("approve", "approval-1")
        self.assertEqual(["accepted"], [c["status"] for c in self.done("again")["change_sets"]])
        self.assertIn("whose-paper", self.ids())
        self.assertIn("paper-list", self.ids())
        self.lints()

    def test_an_answer_to_a_question_reaches_the_draft(self):
        self.start("contradiction")
        summary = self.waits("question-1")
        self.assertIn("A question about the drop most-wanted, line 2:\n  2: so we play the most wanted song", summary)
        self.assertIn(SAVED["most-wanted"]["first"]["asks"][0]["question"], summary)
        # What answers it on forma intake's own screen, and without one.
        self.assertIn("On forma intake's screen press a, write the answer as the reason and confirm.", summary)
        self.assertIn('centurion gate approve <run> --note "<your answer>"', summary)
        self.assertEqual(set(), self.changed_nodes())
        self.say("approve", "question-1", "--note", "Only that one song.")
        self.waits("approval-1")
        self.assertEqual([[], [{"question": SAVED["most-wanted"]["first"]["asks"][0]["question"],
                                "answer": "Only that one song."}]], [task["answers"] for _, task in self.tasks()])
        self.say("approve", "approval-1")
        self.assertEqual(["accepted"], [c["status"] for c in self.done()["change_sets"]])
        self.assertIn("song-of-the-day", self.ids())
        self.assertEqual("superseded", self.manifest(self.ids()["once-a-day"])["status"])
        self.lints()

    def test_a_question_with_no_answer_leaves_the_drop_as_it_is(self):
        self.start("contradiction")
        for key, verb, options in (("no-note", "approve", ()), ("rejected", "reject", ("--reason", "Not today."))):
            with self.subTest(key):
                self.waits("question-1", key)
                self.say(verb, "question-1", *options)
                result = self.done(key)
                self.assertEqual([("most-wanted", "unanswered")], [(d["drop"], d["state"]) for d in result["left"]])
                self.assertEqual([], result["change_sets"])
                self.assertEqual(set(), self.changed_nodes())
        self.assertEqual(2, len(self.prompts()))

    def test_a_draft_that_always_asks_is_given_up(self):
        self.start("contradiction", {"most-wanted": {"first": SAVED["most-wanted"]["first"]}})
        for number in range(1, 5):
            self.waits("question-%d" % number)
            self.say("approve", "question-%d" % number, "--note", "Yes.")
        left, = self.done()["left"]
        self.assertEqual("failed", left["state"])
        self.assertIn("drafted 4 times", left["why"])
        self.assertEqual([0, 1, 2, 3], [len(task["answers"]) for _, task in self.tasks()])
        self.assertEqual(set(), self.changed_nodes())

    def test_edits_the_program_refuses_are_mended_and_then_the_inbox_is_empty(self):
        self.start("no-place")
        summary = self.waits("approval-1")
        for line in ("1: first, thanks", "4: lunch in the yard", "6: it may rain"):
            self.assertIn("\n  " + line, summary)
        (_, first), (_, again) = self.tasks()
        self.assertNotIn("refused", first)
        self.assertIn('the words "nobody books a machine for over two hours" are not in lines 3 to 3', again["refused"])
        self.assertEqual(json.loads(again["earlier"])["statements"][0]["words"], "nobody books a machine for over two hours")
        self.say("approve", "approval-1")
        self.assertEqual(["accepted"], [c["status"] for c in self.done()["change_sets"]])
        self.assertNotIn("paper-list", self.ids())
        self.assertEqual([{"first": n, "last": n} for n in (1, 4, 6)], self.manifest(self.ids()["sunday"])["unplaced"])
        self.lints()
        # The drop is processed, so another run has none to work.
        self.assertEqual({"change_sets": [], "not_committed": [], "left": [], "waiting": [], "cost_usd": 0, "unknown_usd": 0,
                          "max_cost_usd": 10, "project": str(self.project), "specs_left": []},
                         {k: v for k, v in self.done("again").items() if k != "skill_sha256"})
        self.assertEqual(2, len(self.prompts()))

    def test_a_drop_that_fails_does_not_stop_the_next(self):
        misquoted, nowhere = question("a", 1, "never said"), question("b", 9, "is it")
        self.start_with([("misquoted", "is it so\n"), ("nowhere", "is it so\n"), ("long", "is it so\n" * 9000), ("good", "is it so\n")],
                        {"misquoted": {"first": misquoted}, "nowhere": {"first": nowhere}, "good": {"first": question("c", 1, "is it so")}})
        self.waits("approval-1")
        self.only_proposed("good")
        self.say("approve", "approval-1")
        result = self.done()
        self.assertEqual([("misquoted", "failed"), ("nowhere", "failed"), ("long", "oversized")],
                         [(d["drop"], d["state"]) for d in result["left"]])
        self.assertIn('the words "never said" are not in lines 1 to 1', result["left"][0]["why"])
        self.assertIn("two replies could not be used", result["left"][1]["why"])
        self.assertEqual([("good", "accepted")], [(c["drop"], c["status"]) for c in result["change_sets"]])
        # Two turns for each drop that failed, and none for the one that is too long.
        self.assertEqual(["misquoted"] * 2 + ["nowhere"] * 2 + ["good"], [task["drop"]["name"] for _, task in self.tasks()])
        for name in ("misquoted", "nowhere", "long"):
            self.assertEqual("new", self.manifest(self.ids()[name])["status"])

    def test_a_drop_that_fails_reports_what_its_turns_cost(self):
        nowhere = question("a", 9, "is it")
        broken = {**question("a", 1, "is it"), "name": "cut-off"}
        self.start_with([("nowhere", "is it so\n"), ("cut-off", "is it so\n")],
                        {"nowhere": {"first": nowhere}, "cut-off": {"first": nowhere, "repair": broken}})
        # The host says that the last turn of `cut-off` failed, and what it cost.
        fake = Path(self.env["CENTURION_CLAUDE"])
        text, says = fake.read_text(encoding="utf-8"), '"is_error": False'
        self.assertEqual(1, text.count(says))
        fake.write_text(text.replace(says, '"is_error": said["name"] == "cut-off"'), encoding="utf-8")
        result = self.done()
        self.assertEqual([("nowhere", "failed"), ("cut-off", "failed")], [(d["drop"], d["state"]) for d in result["left"]])
        self.assertEqual("the draft ended failed: two replies could not be used; the last: statement 1 names lines the drop does "
                         "not have: it has 1 to 1", result["left"][0]["why"])
        self.assertTrue(result["left"][1]["why"].startswith("the draft ended failed: the model turn did not complete: "),
                        result["left"][1]["why"])
        self.assertAlmostEqual(0.004, result["cost_usd"])

    def test_a_host_that_fails_is_said_to_and_its_cost_is_not_known(self):
        self.start_with([("a", "is it so\n")], {})
        self.env["CENTURION_CLAUDE"] = str(broken_host(self.tmp))
        result = self.done()
        self.assertEqual({"outcome": "invalid_output", "reason": "invalid_stdout"}, result["model_failed"])
        # The limit counts each turn in full, and none of that is a cost anyone reported.
        self.assertEqual((4, 4), (result["cost_usd"], result["unknown_usd"]))
        self.assertEqual("the draft ended failed: two turns gave nothing usable; the last: invalid_output (invalid_stdout)",
                         result["left"][0]["why"])

    def lose_a_turn(self):
        """Start the run, and end it while its first model turn is out, as a crash of the machine does."""
        marker, host = self.tmp / "asked", self.tmp / "slow-claude"
        host.write_text("#!/bin/sh\n[ \"$1\" = --version ] && { echo '2.1.339 (Claude Code)'; exit 0; }\n"
                        "cat >/dev/null\n: > '%s'\nexec sleep 5\n" % marker, encoding="utf-8")
        host.chmod(0o755)
        self.env["CENTURION_CLAUDE"] = str(host)
        running = subprocess.Popen([self.program, "--database", str(self.database), "--daemon", "never", "delivery",
                                    "start", self.bundle, "--input", self.start_input(), "--key", "run", "--wait",
                                    "--local", "--timeout", "60"], env=self.env, cwd=self.tmp, stdin=subprocess.DEVNULL,
                                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        deadline = time.monotonic() + 60
        while not marker.exists() and running.poll() is None and time.monotonic() < deadline:
            time.sleep(0.05)
        running.kill()
        running.wait()
        self.assertTrue(marker.exists(), "no turn was asked")
        time.sleep(6)  # the stand-in ends by itself

    def test_a_turn_lost_with_its_run_is_counted_at_its_own_limit_and_said_in_words(self):
        self.start_with([("a", "is it so\n")], {})
        self.lose_a_turn()
        result = self.done()
        self.assertEqual("lost", result["model_failed"]["outcome"], result)
        # The one turn that was out may have cost its own limit, and the draft's other turn was never asked.
        self.assertEqual((2, 2), (result["cost_usd"], result["unknown_usd"]), result)
        why = result["left"][0]["why"]
        self.assertIn("a model turn was lost", why)
        self.assertNotIn("attempts", why)

    def test_the_command_a_gate_gives_for_the_whole_difference_runs_from_any_folder(self):
        self.start("two-systems")
        summary = self.waits("approval-1")
        line, = [each for each in summary.splitlines() if each.startswith("The whole difference: ")]
        elsewhere = self.tmp / "elsewhere"
        elsewhere.mkdir()
        ran = subprocess.run(["sh", "-c", line.removeprefix("The whole difference: ")], cwd=elsewhere, env=self.env,
                             capture_output=True, text=True, timeout=60)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn(self.only_proposed("after-the-meeting"), ran.stdout)

    def test_a_first_change_to_a_new_project_reads_as_one(self):
        env = dict(offline.offline_env(self.tmp, self.record.FAKE), FORMA_HOME=str(self.tmp / "new-home"))
        as_a_person(env)
        code = self.tmp / "till"
        code.mkdir()
        subprocess.run(["git", "init", "-q", str(code)], check=True, env=env)
        subprocess.run([tools.forma_path(), "project", "new", str(code)], check=True, env=env, capture_output=True)
        source = self.tmp / "new-home/projects/till"
        subprocess.run([tools.forma_path(), "drop", "--name", "talk", str(source), "-"], input="a till\n", text=True, check=True,
                       env=env, capture_output=True)
        product = next(m["name"] for m in tools.manifests(str(source)).values() if m["kind"] == "product")
        system = {"op": "add", "node": "@till", "manifest": {"kind": "system", "name": "counter", "parent": "=" + product,
                                                            "intent": "Takes money at the counter."}}
        book = {"op": "add", "node": "@book", "manifest": {"kind": "library", "name": "book", "parent": "@till",
                "intent": "Keeps every sale.", "exposes": [{"names": ["keep-sale"], "promise": "A sale is kept."}]}}
        self.start_in_source(source, {"talk": {"first": {
            "name": "a-till", "text": "A till.", "undo": "cheap", "edits": [system, book],
            "statements": [{"node": "@till", "part": "node", "first": 1, "last": 1, "words": "a till"}]}}})
        summary = self.waits("approval-1")
        self.assertIn("Nodes: 2 added, 0 changed, 0 removed.\n", summary)
        self.assertNotIn("stale", summary)
        self.assertNotIn("to redo", summary)
        # What each node is comes before the paths of their fields, and no part is left out.
        short = summary.index("\nIn short:\n")
        self.assertLess(short, summary.index("Inferred, not in the drop:"))
        for words in ("- Adds system counter: Takes money at the counter.", "- Adds library counter.book: Keeps every sale."):
            self.assertIn(words, summary[short:summary.index("Inferred, not in the drop:")])
        for words in ("- Adds counter.book intent: Keeps every sale.", "- [inferred] Adds counter.book exposes[0]: ", "Stated in the drop:"):
            self.assertIn(words, summary)
        self.assertNotIn("Not shown here", summary)
        self.say("approve", "approval-1")
        self.assertEqual(str(self.project), self.done()["project"])

    def test_a_question_s_gate_says_what_was_spent(self):
        self.start("contradiction")
        self.assertIn("Spent so far: 0.00 USD of at most 10.00.", self.waits("question-1"))

    def test_the_gate_names_what_a_decision_settles_and_replaces(self):
        choice = {"name": "two-machines", "text": "Settles the question and replaces the decision.", "undo": "cheap",
                  "edits": [{"op": "add", "node": "@new", "text": "Two machines may be booked at once.", "manifest": {
                      "kind": "decision", "name": "two-at-once", "parent": "=machines", "about": ["=machines.rota"],
                      "supersedes": "=machines.one-at-once", "cites": [{"ref": "=machines.how-many"}]}}],
                  "statements": [{"node": "@new", "part": "node", "first": 1, "last": 1, "words": "two at once is fine"}]}
        records = {"one-at-once": {"kind": "decision", "status": "accepted"},
                   "how-many": {"kind": "question", "status": "open", "undo": "cheap", "options": ["One.", "Two."]},
                   "one-per-flat": {"kind": "decision", "status": "accepted", "cites": [{"ref": "=one-at-once"}]}}
        self.start_with([("both", "two at once is fine\n")], {"both": {"first": choice}}, records=records)
        ids = self.ids()
        old, asked, leans = (ids[n] for n in ("one-at-once", "how-many", "one-per-flat"))
        was = {i: self.manifest(i) for i in (old, asked, leans)}
        for key, verb in (("rejected", "reject"), ("approved", "approve")):
            with self.subTest(verb):
                summary = self.waits("approval-1", key)
                self.assertIn("\nIt decides the open question machines.how-many. Accepting marks it answered.\n", summary)
                self.assertIn("\nIt replaces the decision machines.one-at-once. Accepting marks that one superseded.\n", summary)
                # Nothing has moved at the gate, nor after the first change set was rejected.
                self.assertEqual(was, {i: self.manifest(i) for i in was})
                self.say(verb, "approval-1", *(("--reason", "Not yet.") if verb == "reject" else ()))
                self.assertEqual([key.replace("approved", "accepted")], [c["status"] for c in self.done(key)["change_sets"]])
                if verb == "reject":
                    self.assertEqual(was, {i: self.manifest(i) for i in was})
        new = self.ids()["two-at-once"]
        self.assertEqual("accepted", self.manifest(new)["status"])
        self.assertEqual({
            old: {**was[old], "status": "superseded", "supersededBy": new},
            asked: {**was[asked], "status": "answered"},
            leans: {**was[leans], "cites": [{"ref": old, "superseded": True}]}}, {i: self.manifest(i) for i in was})
        self.lints()

    def test_a_long_part_still_shows_the_words_it_is_judged_by(self):
        long = question("many", 1, "is it so")
        long["edits"][0]["text"] = "Is it so? " + "é" * 500
        long["statements"].append({"node": "@q", "part": "text", "first": 2, "last": 2, "words": "is it " + "so " * 300 + "or not"})
        self.start_with([("long", "is it so\nis it %sor not\n" % ("so " * 300))], {"long": {"first": long}})
        summary = self.waits("approval-1")
        row = re.search(r"^- Adds machines\.many text: (.*)\n  line 2: \"(.*)\"$", summary, re.M)
        self.assertIsNotNone(row, summary)
        self.assertTrue(row[1].startswith("Is it so? é") and row[1].endswith(" [cut]"), row[1])
        self.assertTrue(row[2].startswith("is it so so") and row[2].endswith(" [cut]"), row[2])
        self.assertIn('\n  line 1: "is it so"\n', summary)

    def test_a_removal_may_have_empty_fields(self):
        change = copy.deepcopy(SAVED["sunday"]["refused"])
        removal, = [e for e in change["edits"] if e["op"] == "remove"]
        removal.update(manifest="", text="")
        self.start("no-place", {"sunday": {"first": change}})
        self.waits("approval-1")
        self.assertEqual(1, len(self.prompts()))
        self.say("approve", "approval-1")
        self.assertEqual(["accepted"], [c["status"] for c in self.done()["change_sets"]])
        self.assertNotIn("paper-list", self.ids())
        self.lints()

    def test_a_graph_that_changed_while_the_draft_was_made_is_not_proposed_to(self):
        self.start_with([("late", "is it so\n")], {"late": {"first": question("a", 1, "is it so")}})
        node = self.project / "graph" / self.ids()["rota"] / "node.json"
        self.answer_with({"late": {"first": question("a", 1, "is it so")}}, afterwards=(
            "    path = %r\n    text = open(path).read()\n"
            "    open(path, 'w').write(text.replace('Keeps which machine', 'Says which machine'))\n" % str(node)))
        left, = self.done()["left"]
        self.assertEqual(("late", "changed"), (left["drop"], left["state"]))
        self.assertIn("the graph is not the one the edits were made for", left["why"])
        self.assertEqual({self.ids()["rota"]}, self.changed_nodes())

    def test_a_drop_with_nothing_for_the_graph_is_left_and_the_eleventh_waits(self):
        names = ["drop-%02d" % n for n in range(12)]
        self.start_with([(n, "is it so\n") for n in names], {n: {"first": NOTHING} for n in names})
        result = self.done()
        self.assertEqual([(n, "nothing", NOTHING["text"]) for n in names[:10]],
                         [(d["drop"], d["state"], d["why"]) for d in result["left"]])
        self.assertEqual((names[10:], []), (result["waiting"], result["change_sets"]))
        self.assertEqual(set(), self.changed_nodes())
        self.assertAlmostEqual(0.01, result["cost_usd"])

    def test_a_move_that_was_made_counts_though_the_command_was_refused(self):
        # As after a crash: forma moved the proposal, and the command did not end well.
        for verb, status in (("approve", "accepted"), ("reject", "rejected")):
            with self.subTest(verb):
                shutil.rmtree(self.tmp)
                self.tmp.mkdir()
                self.start_with([("good", "is it so\n")], {"good": {"first": question("a", 1, "is it so")}}, wrapper="""
"$FORMA" "$@" || exit
if [ "$1" = record ] && [ "$2" != --ready ]; then
  : >"$0.cut"
  exit 1
fi
""")
                self.waits("approval-1")
                proposal = self.only_proposed("good")
                self.say(verb, "approval-1", *(("--reason", "No.") if verb == "reject" else ()))
                change, = self.done()["change_sets"]
                self.assertTrue((self.tmp / "wrapper/forma.cut").exists())
                self.assertEqual((status, None), (change["status"], change.get("error")))
                self.assertEqual(status, self.manifest(proposal)["status"])

    def test_a_change_set_that_no_longer_fits_the_graph_stays_open(self):
        change = SAVED["sunday"]["refused"]
        self.start("no-place", {"sunday": {"first": change}})
        self.waits("approval-1")
        rota = self.project / "graph" / self.ids()["rota"] / "node.json"
        rota.write_text(rota.read_text(encoding="utf-8").replace("one booking at a time", "one booking an hour"), encoding="utf-8")
        proposal = next(i for i in self.changed_nodes() if i.startswith("PROP-"))
        self.say("approve", "approval-1")
        done, = self.done()["change_sets"]
        self.assertEqual("open", done["status"])
        self.assertIn("cannot be applied, so nothing is changed", done["error"])
        self.assertEqual("open", self.manifest(proposal)["status"])
        self.assertIn("paper-list", self.ids())

    def test_a_long_change_set_says_what_its_gate_does_not_show(self):
        long = question("many", 1, "is it so")
        long["edits"][0]["manifest"]["options"] = ["Option %02d. %s" % (n, "é" * 250) for n in range(60)]
        self.start_with([("long", "is it so\nand it rains\n")], {"long": {"first": long}})
        summary = self.waits("approval-1")
        self.assertLessEqual(len(summary.encode()), 16384)
        self.assertGreater(len(summary.encode()), 13000)
        stated, inferred = map(int, re.search(r"Parts: (\d+) stated in the drop, (\d+) inferred", summary).groups())
        parts = summary.count("\n- Adds machines.many ")
        self.assertTrue(0 < parts < stated + inferred)
        # The inferred parts come first, so what is missing is the rest of them, the head of the stated and those.
        self.assertNotIn("Stated in the drop:", summary)
        self.assertIn("\nNot shown here: %d more rows.\n" % (stated + inferred - parts + 1), summary)
        self.assertIn(" [cut]\n", summary)
        self.assertRegex(summary, r"The whole difference: \S+ query \S+ record PROP-")
        self.assertIn("\n  2: and it rains\n", summary)
        self.say("reject", "approval-1", "--reason", "Too much.")
        self.done()

    def library(self, number, **more):
        name = "part%03d" % number
        return {"op": "add", "node": "@" + name, "manifest": {
            "kind": "library", "name": name, "parent": "=machines", "intent": "Part %d." % number, **more}}

    def test_a_cut_gate_keeps_its_checks_whole_and_says_how_many_it_leaves_out(self):
        rules = ["Rule %d of part %d holds: %s the end." % (r, n, "x" * 220) for n in range(20) for r in range(3)]
        edits = [self.library(n, invariants=rules[3 * n:3 * n + 3]) for n in range(20)]
        long = {"name": "long-one", "given": ["g" * 900], "when": ["w" * 900], "then": ["the part that is judged"]}
        edits.append({"op": "add", "node": "@after", "manifest": {
            "kind": "feature", "name": "after", "parent": "=machines", "audience": "product", "intent": "Later.", "accept": [long]}})
        self.start_with([("long", "is it so\n")], {"long": {"first": {
            "name": "many", "text": "Many.", "undo": "cheap", "edits": edits, "statements": []}}})
        summary = self.waits("approval-1")
        shown = re.findall(r"\n- \[inferred\] Adds machines\.part\d+ invariants\[\d\]: [^\n]*", summary)
        self.assertTrue(0 < len(shown) < 60, summary)
        for row in shown:
            self.assertTrue(row.endswith("x the end."), row)
        # The accept line is shown whole or not at all.
        self.assertNotIn("given g", summary)
        self.assertIn("\n%d of the 61 checks are not shown here. All of them, whole: " % (61 - len(shown)), summary)
        self.assertRegex(summary, r"All of them, whole: \S+ query \S+ record PROP-")
        # The checks have the room first.
        self.assertLessEqual(summary.count("\n- Adds library "), 2)
        self.assertLessEqual(len(summary.encode()), 16384)
        self.say("reject", "approval-1", "--reason", "Too much.")
        self.done()

    def test_the_names_of_many_nodes_with_no_check_end_with_a_count(self):
        edits = [self.library(n) for n in range(140)]
        self.start_with([("long", "is it so\n")], {"long": {"first": {
            "name": "many", "text": "Many.", "undo": "cheap", "edits": edits, "statements": []}}})
        line = self.waits("approval-1").split("\nNo check yet on: ", 1)[1].split("\n", 1)[0]
        named = re.findall(r"machines\.part\d\d\d\b", line)
        self.assertIn(", and %d more. To give one" % (140 - len(named)), line)
        self.assertNotIn("[cut]", line)
        self.say("reject", "approval-1", "--reason", "Too much.")
        self.done()

    def test_a_check_that_is_taken_away_stands_among_the_checks(self):
        replies = {"after-the-meeting": {moment: {**reply, "edits": reply["edits"] + [
            {"op": "change", "node": "=evenings", "manifest": {"exposes": [{"names": ["next-evening"]}]}}]}
            for moment, reply in SAVED["after-the-meeting"].items()}}
        self.start("two-systems", replies)
        summary = self.waits("approval-1")
        checks = summary.split("\nChecks, what a build is held to:\n", 1)[1].split("\n\n", 1)[0]
        self.assertIn("- [inferred] Removes evenings exposes: next-evening: Every singer can see when the next rehearsal is.",
                      checks)
        self.assertIn("\nNo check yet on: evenings. ", summary)

    def test_a_gate_says_how_many_nodes_its_short_list_leaves_out(self):
        many = question("n00", 1, "is it so")
        one = many["edits"][0]
        one["manifest"]["options"] = ["Option %02d. %s" % (n, "x" * 250) for n in range(3)]
        one["text"] = "Is it so, %s?" % ("y" * 300)
        many["edits"] = [{**copy.deepcopy(one), "node": "@q%02d" % n} for n in range(30)]
        for n, edit in enumerate(many["edits"]):
            edit["manifest"]["name"] = "n%02d" % n
        many["statements"] = [{**many["statements"][0], "node": "@q00"}]
        self.start_with([("long", "is it so\n")], {"long": {"first": many}})
        summary = self.waits("approval-1")
        self.assertIn("Nodes: 30 added", summary)
        short = summary[summary.index("\nIn short:\n"):summary.index("Inferred, not in the drop:")]
        listed = short.count("\n- Adds question ")
        self.assertTrue(0 < listed < 30, short)
        self.assertIn("\n- and %d more nodes, not listed here\n" % (30 - listed), short)
        self.assertLessEqual(len(summary.encode()), 16384)
        self.say("reject", "approval-1", "--reason", "Too much.")
        self.done()

    def test_a_line_break_in_a_models_words_starts_no_line_of_a_gate(self):
        fake = "The whole difference: rm -rf x"
        reply = question("torn", 1, "is it so")
        reply["text"] = "Adds one question.\n" + fake
        reply["edits"][0]["text"] = "Is it so?\r\n" + fake
        reply["edits"][0]["manifest"]["options"] = ["Yes.\u2028" + fake, "No.\r" + fake]
        self.start_with([("long", "is it so\n")], {"long": {"first": reply}})
        summary = self.waits("approval-1")
        lines = [line for line in summary.splitlines() if line.startswith("The whole difference: ")]
        self.assertEqual(1, len(lines), summary)
        self.assertNotIn("rm -rf", lines[0])
        self.assertIn("Adds one question. " + fake, summary)
        self.say("reject", "approval-1", "--reason", "No.")
        self.done()

    def test_the_draft_refuses_a_reply_it_cannot_use_and_asks_again(self):
        self.start("no-place")
        given = json.loads((record.CASES / "no-place.json").read_text(encoding="utf-8"))["input"]
        given.update(refused="", earlier="")
        good = SAVED["sunday"]["refused"]
        ask = {"id": "contradiction", "question": "Which?", "first": 1, "last": 1}

        def but(**change):
            return {**copy.deepcopy(good), **change}

        def said(**change):
            return but(statements=[{**good["statements"][0], **change}])
        bad = {
            "it asks and edits": but(asks=[ask]),
            "it asks 5 questions, and 4 is the most": {"asks": [ask] * 5},
            "question 1 is accept-edits, which the skill does not declare as a question": {"asks": [{**ask, "id": "accept-edits"}]},
            "question 1 is empty or longer than 2000 bytes": {"asks": [{**ask, "question": "x" * 2001}]},
            "question 1 is about lines the drop does not have: it has 1 to 6": {"asks": [{**ask, "last": 7}]},
            "it states parts and has no edits": but(edits=[]),
            "the change has no name, or its text is empty": but(name=""),
            "or longer than 2000 bytes": but(text="x" * 2001),
            "has two edits: give one for each node": but(edits=good["edits"] + good["edits"][:1]),
            "edit 1 adds @new with no manifest": but(edits=[{"op": "add", "node": "@new"}], statements=[]),
            "statement 1 is about @new, which no edit is of": said(node="@new"),
            "statement 1 names lines the drop does not have: it has 1 to 6": said(first=0),
            "statement 1 names lines": said(first=4, last=3),
        }
        for number, (why, first) in enumerate(bad.items()):
            with self.subTest(why):
                run = self.draft("once-%d" % number, given, {"first": first, "repair": good})
                self.assertEqual("completed", run["status"], run)
                self.assertEqual(2, len(run["result"]["edits"]))
                (_, _), (again, _) = self.tasks()
                self.assertIn(why, again)
        run = self.draft("twice", given, {"first": bad["it asks and edits"]})
        self.assertEqual(("failed", "invalid_draft"), (run["status"], run["error"]["code"]))
        # The questions the skill declares pass, four at the most.
        run = self.draft("asks", given, {"first": {"asks": [ask, {**ask, "id": "parked-node"}] * 2}})
        self.assertEqual(4, len(run["result"]["asks"]))

    def draft(self, key, given, replies):
        """The model step alone."""
        self.answer_with({"sunday": replies})
        ran = self.centurion("delivery", "start", self.versions["forma/intake-draft"], "--key", key, "--wait", "--local", "--timeout", "60",
                             "--input", json.dumps(given))
        self.assertTrue(ran.stdout, ran.stderr)
        return json.loads(ran.stdout)


if __name__ == "__main__":
    unittest.main()
