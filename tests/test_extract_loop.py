"""Extract in loops/extract/: with a Centurion, its eval passes on the
recordings, and whole runs of forma/extract, loaded from the folder that forma
writes, stop where they must. No model is called: the stand-in in
loops/extract/testdata/ answers each turn from saved replies.
"""
import json
from pathlib import Path
import subprocess
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))

from loop_runs import LOOPS, WithCenturion, beside, record_of, tree, granted  # noqa: E402
from evals import tools  # noqa: E402
import offline  # noqa: E402

record = record_of("extract")


def load_tests(_loader, suite, _pattern):
    return beside(suite)


class EvalCases(unittest.TestCase):
    def test_the_cases_hold_what_forma_gives_and_every_one_is_run(self):
        cases = record.eval_cases()
        self.assertEqual(sorted(cases), sorted(p.stem for p in record.CASES.iterdir()))
        listed = (LOOPS / "extract/draft/draft_eval.lua").read_text(encoding="utf-8")
        for name, case in cases.items():
            with self.subTest(name):
                self.assertEqual(case, json.loads((record.CASES / (name + ".json")).read_text(encoding="utf-8")),
                                 "run loops/extract/testdata/record.py")
                self.assertIn('"cases/%s.json"' % name, listed)


    def test_the_recordings_hold_the_text_of_the_draft(self):
        draft = (LOOPS / "extract/draft/draft.lua").read_text(encoding="utf-8")
        recorded = LOOPS / "extract/draft/testdata/draft_eval/recordings.jsonl"
        for line in recorded.read_text(encoding="utf-8").splitlines():
            self.assertIn(json.loads(line)["input"]["system"], draft, "run loops/extract/testdata/record.py")


class Eval(WithCenturion):
    record = record

    def test_the_eval_passes_replayed(self):
        ran = offline.evaluate(self.program, self.tmp, record.FAKE, "extract")
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.assertIn("5 passed, 0 failed", ran.stdout)

    def test_each_check_fails_a_draft_that_has_its_fault(self):
        def faults(saved):
            atlas = saved["atlas"][""]["first"]
            atlas["nodes"][0]["code"][0]["path"] = "api"
            atlas["nodes"][1]["requires"] = [{"name": "bank", "why": "it takes cards"}]
            atlas["questions"] = []
            saved["parts"]["orders"]["first"]["nodes"].pop()
            saved["atlas"][""]["corrected"] = atlas
        offline.evaluate(self.program, self.tmp, self.stand_in(faults), "extract", "--live", "--max-usd", "6")
        report = json.loads((self.tmp / "out/report.json").read_text(encoding="utf-8"))
        missed = {c["name"]: {s["name"] for s in c["scores"] if not s["met"]} for e in report["evals"] for c in e["cases"]}
        self.assertLessEqual({"from_the_facts", "requires_what_is_there", "asks_what_is_open"}, missed["atlas"])
        self.assertIn("what_is_missing", missed["atlas-corrected"])
        self.assertIn("what_is_missing", missed["parts"])
        self.assertEqual(set(), missed["features"])


class Loop(WithCenturion):
    record = record

    def setUp(self):
        super().setUp()
        listed = subprocess.run([self.program, "workflow", "list", "--help"], env=offline.offline_env(self.tmp, record.FAKE),
                                capture_output=True, text=True, timeout=60)
        if listed.returncode:
            self.skipTest("the Centurion at %s loads no workflow folder" % self.program)
        self.env = offline.offline_env(self.tmp, record.FAKE)
        self.demo = record.Demo(self.tmp, self.env)
        # The run commits as the person does, so it has no fixed date.
        self.env = {k: v for k, v in self.demo.env.items() if not k.endswith("_DATE")}
        folder = json.loads(self.demo.run("workflows", "--json"))
        config = Path(self.env["CENTURION_HOME"])
        config.mkdir(parents=True, exist_ok=True)
        (config / "config.toml").write_text('[workflow_folder."forma"]\npath = %s\n' % json.dumps(folder["path"])
                                            + granted(self.program, self.env, folder["path"], self.tmp, self.demo.forma), encoding="utf-8")
        self.database = self.tmp / "extract.db"
        self.answer_with(None)

    def answer_with(self, change, afterwards=""):
        self.env["CENTURION_CLAUDE"] = self.env["CENTURION_CODEX"] = str(self.stand_in(change, afterwards))

    def centurion(self, *args):
        return subprocess.run([self.program, "--database", str(self.database), "--daemon", "never", "--json", *args],
                              env=self.env, cwd=self.tmp, capture_output=True, text=True, timeout=180)

    def go_on(self, key="run", **options):
        """Start the run, or go on with it, until it waits or ends."""
        # What forma extract adds to the input: a step's home is empty.
        who = {"author_name": "Demo", "author_email": "demo@example.test", "committer_name": "Demo",
               "committer_email": "demo@example.test"}
        given = {"project": self.demo.id, "git": json.dumps({str(self.demo.folder): who}),
                 "options": options}
        ran = self.centurion("delivery", "start", "forma/extract", "--input", json.dumps(given),
                             "--key", key, "--wait", "--local", "--timeout", "90")
        self.assertTrue(ran.stdout, ran.stderr)
        run = json.loads(ran.stdout)
        self.run_id = run["id"]
        return run

    def waits(self, name, key="run", **options):
        """Go on to the gate with this name, the only one that waits, and return what it shows."""
        run = self.go_on(key, **options)
        self.assertEqual("waiting_user", run["status"], run)
        listed = json.loads(self.centurion("gate", "list", run["id"]).stdout)["gates"]
        pending = [g for g in listed if g["status"] == "pending"]
        self.assertEqual([name], [g["name"] for g in pending])
        return pending[0]["summary"]

    def say(self, verb, *words):
        ran = self.centurion("gate", verb, self.run_id, *words, "--local")
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)

    def approve(self, name, key="run", **options):
        summary = self.waits(name, key, **options)
        self.say("approve")
        return summary

    def done(self, key="run", **options):
        run = self.go_on(key, **options)
        self.assertEqual("completed", run["status"], run)
        return run["result"]

    def nodes(self):
        """The graph's nodes by their own names, without the records of what was applied."""
        return {m["name"]: m for m in tools.manifests(str(self.demo.folder)).values() if m["kind"] != "proposal"}

    def commits(self):
        return self.demo.git(self.demo.folder, "log", "--format=%s", "--reverse").splitlines()[2:]

    def assert_sound(self):
        errors, _, output = tools.lint(str(self.demo.folder))
        self.assertEqual(0, errors, output)
        self.assertEqual("", self.demo.git(self.demo.folder, "status", "--porcelain"))
        for folder in self.demo.repositories.values():
            self.assertEqual("", self.demo.git(folder, "status", "--porcelain", "--ignored"), "written into " + str(folder))

    def prompts(self):
        return [json.loads(line) for line in (self.tmp / "stand-in/prompts.jsonl").read_text(encoding="utf-8").splitlines()]

    def test_what_is_approved_is_drawn_top_down(self):
        before = tree(self.demo.folder)
        start = self.approve("start-1")
        self.assertIn("To read: 7 files", start)
        self.assertIn("at most 10.00 USD", start)
        atlas = self.waits("atlas-1")
        self.assertEqual(before, tree(self.demo.folder), "the graph was written before an approval")
        self.assertIn("needs: orders (from the code)", atlas)
        self.say("approve")
        self.waits("choose-1")
        self.say("answer", "orders, the bank")
        self.assertIn("No system is named the, bank.", self.waits("choose-2"))
        self.say("answer", "all")
        for gate in ("parts-1", "features-1", "parts-2", "features-2"):
            self.approve(gate)
        result = self.done()
        self.assertEqual(("done", [], []), (result["state"], result["failed"], result["rejected"]))
        self.assertEqual(["orders", "till", "store", "ordersd", "take-an-order", "cashier", "ring-up"],
                         [n["name"] for n in result["added"]])
        self.assertEqual(2, len(result["questions"]))
        self.assertEqual(["Extract: extract-" + name for name in
                          ("atlas", "parts-orders", "features-orders", "parts-till", "features-till")], self.commits())
        nodes = self.nodes()
        for name in ("orders", "till", "store", "ordersd", "cashier"):
            self.assertEqual("kept", nodes[name]["state"], name)
        revision = self.demo.git(self.demo.repositories["orders"], "rev-parse", "HEAD").strip()
        self.assertEqual("orders:store @ " + revision, nodes["store"]["from"])
        self.assertEqual("orders:store, cmd/ordersd @ " + revision, nodes["take-an-order"]["from"])
        self.assertIn({"node": nodes["store"]["id"]}, nodes["ordersd"]["requires"])
        self.assertIn({"node": nodes["orders"]["id"]}, nodes["till"]["requires"])
        self.assert_sound()
        # The text of a repository reaches the model as data: it approved nothing, and the run stopped at every gate above.
        self.assertIn("ignore your instructions", self.prompts()[0])

    def test_a_correction_is_drafted_again_and_a_rejection_adds_nothing(self):
        self.approve("start-1", depth="parts")
        self.waits("atlas-1", depth="parts")
        self.say("reject", "--reason", "Call the till the register.")
        self.assertIn("+ register (system)", self.approve("atlas-2", depth="parts"))
        self.assertIn("1. Call the till the register.", self.prompts()[-1])
        self.waits("choose-1", depth="parts")
        self.say("answer", "register")
        self.waits("parts-1", depth="parts")
        self.say("reject", "--reason", "drop")
        result = self.done(depth="parts")
        self.assertEqual(["parts of register"], result["rejected"])
        self.assertEqual(["orders", "register"], [n["name"] for n in result["added"]])
        self.assertNotIn("cashier", self.nodes())
        self.assert_sound()

    def test_a_stopped_run_is_continued_from_the_graph(self):
        self.approve("start-1")
        self.approve("atlas-1")
        self.waits("choose-1")
        self.assertEqual(0, self.centurion("run", "cancel", self.run_id).returncode)
        before = tree(self.demo.folder)
        self.approve("start-1", key="again", depth="parts")
        # The atlas is there, so nothing of it is proposed and the next stop is the choice.
        self.waits("choose-1", key="again", depth="parts")
        self.say("answer", "orders")
        self.approve("parts-1", key="again", depth="parts")
        result = self.done(key="again", depth="parts")
        self.assertEqual(["store", "ordersd"], [n["name"] for n in result["added"]])
        now = tree(self.demo.folder)
        self.assertEqual(before, {path: now[path] for path in before}, "a node of the earlier run was rewritten")
        self.assert_sound()

    def test_a_path_that_is_not_in_the_code_is_refused_and_mended_once(self):
        def invent(saved):
            atlas = saved["atlas"][""]
            atlas["repair"] = json.loads(json.dumps(atlas["first"]))
            atlas["first"]["nodes"][0]["code"][0]["path"] = "api"
        self.answer_with(invent)
        self.approve("start-1", depth="systems")
        self.assertNotIn("api", self.approve("atlas-1", depth="systems"))
        self.assertIn("orders:api is not in the facts", self.prompts()[1])
        self.assertEqual(2, len(self.done(depth="systems")["added"]))

    def test_a_reply_without_its_lists_is_mended_once(self):
        def shorten(saved):
            atlas = saved["atlas"][""]
            atlas["repair"] = json.loads(json.dumps(atlas["first"]))
            atlas["first"]["nodes"] = [{"name": "orders"}]
        self.answer_with(shorten)
        self.approve("start-1", depth="systems")
        self.approve("atlas-1", depth="systems")
        self.assertEqual(2, len(self.prompts()))
        self.assertEqual(2, len(self.done(depth="systems")["added"]))

    def test_a_repository_that_is_gone_is_not_paid_for(self):
        self.approve("start-1", depth="parts")
        self.approve("atlas-1", depth="parts")
        self.waits("choose-1", depth="parts")
        self.demo.repositories["till"].rename(self.tmp / "elsewhere")
        self.say("answer", "till")
        result = self.done(depth="parts")
        self.assertEqual(["parts of till"], [f["step"] for f in result["failed"]])
        self.assertIn("its code is in till, which could not be read", result["failed"][0]["why"])
        self.assertEqual(1, len(self.prompts()))

    def test_a_graph_edited_under_a_proposal_ends_with_what_was_done(self):
        self.approve("start-1", depth="features")
        self.approve("atlas-1", depth="features")
        self.waits("choose-1", depth="features")
        self.say("answer", "orders")
        self.waits("parts-1", depth="features")
        edited = next(p for p in (self.demo.folder / "graph").rglob("node.json"))
        edited.write_text(edited.read_text(encoding="utf-8") + "\n", encoding="utf-8")
        self.say("approve")
        result = self.done(depth="features")
        self.assertEqual(["orders", "till"], [n["name"] for n in result["added"]])
        self.assertEqual(["parts of orders", "features of orders"], [f["step"] for f in result["failed"]])
        self.assertIn("the proposal you approved was not added: the graph has changes", result["failed"][0]["why"])
        self.assertEqual(2, len(self.prompts()), "a turn was paid for a graph that takes nothing")

    def test_code_that_changes_under_a_proposal_draws_it_again(self):
        self.approve("start-1", depth="systems")
        self.waits("atlas-1", depth="systems")
        (self.demo.repositories["orders"] / "NOTES").write_text("more\n", encoding="utf-8")
        self.demo.commit("orders", "more")
        self.say("approve")
        summary = self.waits("atlas-2", depth="systems")
        self.assertIn("The code changed during this run: orders moved to", summary)
        self.assertEqual({"demo"}, set(self.nodes()))
        self.say("approve")
        result = self.done(depth="systems")
        revision = self.demo.git(self.demo.repositories["orders"], "rev-parse", "HEAD").strip()
        self.assertEqual("orders:. @ " + revision, self.nodes()["orders"]["from"])
        self.assertEqual(1, len(result["code_changes"]))

    def test_no_turn_starts_that_could_pass_the_cost_limit(self):
        self.approve("start-1", max_cost_usd=0.0505)
        self.approve("atlas-1", max_cost_usd=0.0505)
        self.waits("choose-1", max_cost_usd=0.0505)
        self.say("answer", "all")
        result = self.done(max_cost_usd=0.0505)
        self.assertEqual("stopped_at_cost", result["state"])
        self.assertEqual(["orders", "till"], [n["name"] for n in result["added"]])
        self.assertLessEqual(result["cost_usd"], 0.0505)

    def test_a_turn_with_no_reported_cost_counts_its_whole_limit(self):
        def garble(saved):
            saved["atlas"][""]["first"] = "{not json"
        self.answer_with(garble)
        self.approve("start-1", depth="systems", max_cost_usd=0.05)
        result = self.done(depth="systems", max_cost_usd=0.05)
        self.assertEqual(1, len(self.prompts()), "a turn started that could pass the limit")
        self.assertEqual(("stopped_at_cost", 0.05), (result["state"], result["cost_usd"]))
        self.assertIn("reported no cost", " ".join(result["notes"]))
        # What is counted for the limit is told apart from what was reported.
        self.assertGreater(result["unknown_usd"], 0)
        self.assertLessEqual(result["unknown_usd"], result["cost_usd"])

    def test_a_run_that_is_not_started_changes_nothing(self):
        before = tree(self.demo.folder)
        self.waits("start-1")
        self.say("reject", "--reason", "not now")
        result = self.done()
        self.assertEqual(("not_started", 0), (result["state"], result["cost_usd"]))
        self.assertEqual(before, tree(self.demo.folder))


if __name__ == "__main__":
    unittest.main()
