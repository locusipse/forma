"""The recorded replies of the intake loop put through the forma program, and the
grader on replies that are wrong in one way each. No model and no Centurion."""
import contextlib
import copy
import io
import json
import os
import tempfile
import unittest
from unittest import mock

from . import __main__ as cli
from . import cases, intake, tools

RECORDED = list(intake.recorded())


def failed(checks):
    return {c["name"] for c in checks if not c["ok"]}


def good(name, answered=False):
    """The recorded reply the loop used for a case, to be changed."""
    return copy.deepcopy(next(r for c, a, r, refused in RECORDED if c.name == name and a == answered and not refused))


class Recorded(unittest.TestCase):
    def test_every_case_has_a_reply_and_the_loop_refused_one(self):
        used = {(c.name, answered) for c, answered, _, refused in RECORDED if not refused}
        self.assertEqual({(c.name, False) for c in cases.all_cases("intake")} | {("contradiction", True)}, used)
        self.assertEqual(1, sum(refused for *_, refused in RECORDED))

    def test_every_reply_the_loop_used_passes(self):
        for case, answered, reply, refused in RECORDED:
            if not refused:
                with self.subTest(case.name, answered=answered):
                    checks, _ = intake.grade(reply, case, answered)
                    self.assertEqual([], [c for c in checks if not c["ok"]])
                    self.assertEqual(1 if reply["asks"] else 11, len(checks))

    def test_the_program_refuses_the_reply_the_loop_refused(self):
        for case, answered, reply, refused in RECORDED:
            if refused:
                self.assertEqual({"proposed"}, failed(intake.grade(reply, case, answered)[0]))

    def test_the_starting_graphs_lint_and_hold_their_drop(self):
        for case in cases.all_cases("intake"):
            with self.subTest(case.name), intake.Copy(case) as project:
                self.assertEqual(0, tools.lint(project)[0])
                given = intake.read(project, case.data["drop"])
                self.assertEqual("new", given["drop"]["status"])
                lines = {n for n, line in enumerate(given["drop"]["lines"], 1) if line["text"].strip()}
                self.assertLessEqual(set(case.expect["placed"]) | set(case.expect["unplaced"]), lines)
                self.assertFalse(set(case.expect["placed"]) & set(case.expect["unplaced"]))


class Grader(unittest.TestCase):
    """One fault in a reply that passes fails the check that is for it."""

    def fails(self, check, name, change, answered=False, why=""):
        reply = good(name, answered)
        change(reply)
        checks, _ = intake.grade(reply, cases.load("intake", name), answered)
        self.assertIn(check, failed(checks))
        self.assertIn(why, next(c["detail"] for c in checks if c["name"] == check))

    def test_a_question_where_none_is_due_and_none_where_one_is(self):
        self.fails("asks", "no-place", lambda r: r["asks"].append({"id": "contradiction", "question": "Is it?", "first": 1, "last": 1}))
        self.fails("asks", "contradiction", lambda r: r.update(good("contradiction", True)))
        self.fails("asks", "contradiction", lambda r: r["asks"][0].update(first=3, last=3))
        self.fails("asks", "contradiction", lambda r: r["asks"][0].update(id="parked-node"))

    def test_words_that_are_not_in_their_lines(self):
        self.fails("proposed", "no-place", lambda r: r["statements"][0].update(words="two hours at most"))

    def test_a_decision_that_no_line_states(self):
        def unstated(reply):
            reply["statements"] = [s for s in reply["statements"] if (s["node"], s["part"]) != ("@no-until-it-begins", "node")]
        self.fails("proposed", "two-systems", unstated)

    def test_a_change_that_does_not_lint(self):
        self.fails("proposed", "no-place", lambda r: r["edits"].append(
            {"op": "remove", "node": next(e["node"] for e in r["edits"] if e["op"] == "change")}))

    def test_a_line_that_is_for_nobody_and_is_used(self):
        self.fails("unplaced", "no-place", lambda r: r["statements"][0].update(first=1, last=3))

    def test_a_line_that_is_left_out(self):
        def drop_it(reply):
            reply["statements"] = [s for s in reply["statements"] if s["last"] != 4]
        self.fails("places", "new-system", drop_it, why="line 4 is not used")

    def test_a_node_removed_that_nobody_asked_to_lose(self):
        def remove(reply):
            with intake.Copy(cases.load("intake", "no-place")) as project:
                node = next(i for i, m in tools.manifests(project).items() if m["name"] == "book-an-hour")
            reply["edits"].append({"op": "remove", "node": node})
        self.fails("places", "no-place", remove)

    def test_a_system_that_is_left_out(self):
        def only_music(reply):
            kept = {"@look-before-buying", reply["edits"][0]["node"]}
            for key in ("edits", "statements"):
                reply[key] = [e for e in reply[key] if e["node"] in kept]
        self.fails("places", "two-systems", only_music, why="nothing for the system evenings")

    def test_an_open_choice_that_is_decided(self):
        def decide(reply):
            for edit in reply["edits"]:
                manifest = json.loads(edit["manifest"])
                if manifest.get("kind") == "question":
                    edit["manifest"] = json.dumps({**{k: v for k, v in manifest.items() if k not in ("options", "undo")}, "kind": "decision"})
            reply["statements"] = [s for s in reply["statements"] if not s["part"].startswith("options")]
        self.fails("left_open", "open-choice", decide, why="no question comes from lines 2 to 3")
        self.fails("left_open", "open-choice", decide, why="a decision comes from lines 2 to 3")
        self.fails("decided", "open-choice", decide)

    def test_a_rule_that_is_made_a_decision(self):
        for name, line, words in (("open-choice", 1, "we open at six on weekdays"), ("no-place", 3, "nobody books a machine for more than two hours"),
                                  ("new-system", 4, "keeps none of its own")):
            def decide(reply):
                with intake.Copy(cases.load("intake", name)) as project:
                    given = intake.read(project, cases.load("intake", name).data["drop"])["nodes"]
                    ids = {json.loads(n["manifest"])["kind"]: n["id"] for n in given}
                reply["edits"].append({"op": "add", "node": "@rule", "text": "It is so.", "manifest": json.dumps(
                    {"kind": "decision", "name": "rule", "parent": ids["system"], "about": [ids["service"]]})})
                reply["statements"].append({"node": "@rule", "part": "node", "first": line, "last": line, "words": words})
            with self.subTest(name):
                self.fails("decided", name, decide, why="rule settles no open question and replaces no decision")
                self.fails("decided", name, decide, why="rule is decided and the drop does not decide it")

    def test_a_decision_from_the_right_line_that_settles_nothing(self):
        def loose(reply):
            for edit in reply["edits"]:
                manifest = json.loads(edit["manifest"])
                if "supersedes" in manifest:  # to cite an accepted decision is not to replace it
                    manifest["cites"] = [{"ref": manifest.pop("supersedes")}]
                    edit["manifest"] = json.dumps(manifest)
        self.fails("decided", "contradiction", loose, answered=True, why="song-of-the-day settles no open question and replaces no decision")
        self.fails("answers", "contradiction", loose, answered=True, why="air.once-a-day is not settled or replaced")

    def test_a_rule_that_is_left_out(self):
        def drop_it(reply):
            reply["statements"] = [s for s in reply["statements"] if s["last"] != 1]
        self.fails("places", "open-choice", drop_it, why="line 1 is not used")

    def test_a_decision_that_does_not_name_the_question_it_settles(self):
        def silent(reply):
            for edit in reply["edits"]:
                if "cites" in edit["manifest"]:
                    edit["manifest"] = json.dumps({k: v for k, v in json.loads(edit["manifest"]).items() if k != "cites"})
        self.fails("answers", "two-systems", silent)

    def moved(self, change=None, touched=(), **report):
        """What is wrong with the moves of a made-up change, whose graph after it `change` has edited."""
        def files(**nodes):
            return {i + "/node.json": {"id": i, "name": i.lower(), **m} for i, m in nodes.items()}
        old, asked = {"kind": "decision", "status": "accepted"}, {"kind": "question", "status": "open"}
        leans = {"kind": "decision", "status": "accepted", "cites": [{"ref": "Q"}, {"ref": "OLD"}]}
        before = files(OLD=old, Q=asked, LEANS=leans, OTHER=asked)
        after = {**before, **files(
            OLD={**old, "status": "superseded", "supersededBy": "NEW"}, Q={**asked, "status": "answered"},
            LEANS={**leans, "cites": [{"ref": "Q"}, {"ref": "OLD", "superseded": True}]},
            NEW={"kind": "decision", "status": "accepted", "supersedes": "OLD", "cites": [{"ref": "Q"}]})}
        after = copy.deepcopy(after)
        if change:
            change({p.split("/")[0]: m for p, m in after.items()})
        raw = [{p: json.dumps(m).encode() for p, m in t.items()} for t in (before, after)]
        ids = {i.lower(): i for i in ("OLD", "Q", "LEANS", "OTHER")}
        return intake.moves(*raw, {"answers": ["q"], "replaces": ["old"], **report}, ids, set(touched))

    def test_the_records_a_change_settles_move_and_nothing_else_in_them(self):
        self.assertEqual(([], {"OLD/node.json", "Q/node.json", "LEANS/node.json"}), self.moved())
        # The files it may change are those of the records it names and the cites, and no other.
        self.assertEqual({"Q/node.json"}, self.moved(replaces=[])[1])
        self.assertEqual({"OLD/node.json", "LEANS/node.json"}, self.moved(answers=[])[1])
        for why, change in (
                ("q did not move", lambda m: m["Q"].update(status="open")),
                ("q did not move", lambda m: m["Q"].update(answer="Yes.")),
                ("old did not move", lambda m: m["OLD"].update(status="accepted")),
                ("old did not move", lambda m: m["OLD"].update(supersededBy="LEANS")),
                ("old did not move", lambda m: m["OLD"].update(about=["Q"])),
                ("leans cites old and does not say", lambda m: m["LEANS"]["cites"][1].pop("superseded")),
                ("leans did not move", lambda m: m["LEANS"]["cites"][0].update(superseded=True)),
                ("leans did not move", lambda m: m["LEANS"].update(status="superseded")),
                ("new cites old and does not say", lambda m: m["NEW"]["cites"].append({"ref": "OLD"})),
                ("no new decision settles q", lambda m: m["NEW"].pop("cites")),
                ("no new decision settles old", lambda m: m["NEW"].pop("supersedes"))):
            with self.subTest(why):
                self.assertIn(why, "; ".join(self.moved(change)[0]))
        for why, report in (("other did not move", {"answers": ["q", "other"]}), ("leans was no open question", {"answers": ["leans"]}),
                            ("q was no accepted decision", {"replaces": ["q"]}), ("made-up was no open question", {"answers": ["made-up"]})):
            with self.subTest(why):
                self.assertIn(why, "; ".join(self.moved(lambda m: m["NEW"]["cites"].append({"ref": "OTHER"}), **report)[0]))

    def test_a_report_that_names_a_record_that_did_not_move(self):
        propose = intake.propose

        def says_more(*args):
            ok, answer = propose(*args)
            answer["report"]["replaces"] = ["evenings.calendar"]
            return ok, answer
        with mock.patch.object(intake, "propose", says_more):
            self.fails("moves", "two-systems", lambda r: None, why="evenings.calendar was no accepted decision before the change")

    def test_a_record_that_is_moved_and_edited_too(self):
        def edited(manifests):
            manifests["OLD"]["about"] = ["Q"]
        self.assertEqual([], self.moved(edited, touched=["OLD"])[0])
        self.assertTrue(self.moved(edited)[0])
        self.assertTrue(self.moved(lambda m: m["OLD"].update(status="accepted"), touched=["OLD"])[0])

    def test_what_the_program_wrote_is_checked_too(self):
        items = [{"name": "a", "part": "node", "mark": "stated", "first": 2, "last": 2, "words": "is  it"}]
        reply = {"statements": [{"first": 2, "last": 2, "words": "is  it"}]}
        self.assertEqual([], intake.marked(items, ["", "so is it not"], reply))
        self.assertTrue(intake.marked(items, ["is it", "no"], reply))
        self.assertTrue(intake.marked([{**items[0], "mark": "inferred"}], ["", "is it"], reply))
        self.assertTrue(intake.marked([], ["", "is it"], reply))
        before = {"D/node.json": b'{"status": "new", "name": "d"}', "N/node.json": b"{}"}
        after = {"D/node.json": b'{"status": "processed", "name": "d", "unplaced": []}', "N/node.json": b"{}", "P/node.json": b"{}"}
        self.assertEqual([], intake.only_a_proposal(before, after, {"id": "P"}, "D"))
        for change in ({"N/node.json": b"[]"}, {"O/node.json": b"{}"}, {"D/node.json": b'{"status": "processed", "name": "e"}'}):
            self.assertTrue(intake.only_a_proposal(before, {**after, **change}, {"id": "P"}, "D"))

    def test_the_command_grades_a_reply_and_one_that_is_no_json(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "reply.json")
            for text, code in ((json.dumps(good("contradiction", True)), 0), ("{", 1), ("[]", 1)):
                with open(path, "w", encoding="utf-8") as f:
                    f.write(text)
                with contextlib.redirect_stdout(io.StringIO()):
                    self.assertEqual(code, cli.main(["intake", "--case", "contradiction", "--answered", path]))


if __name__ == "__main__":
    unittest.main()
