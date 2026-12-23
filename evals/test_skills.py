"""The skill files: frontmatter, the steps each must name, the report each
describes. No model, no forma program."""
import json
import os
import re
import tempfile
import unittest

from . import cases, tools, trial

PLUGIN = os.path.join(tools.ROOT, "plugins", "forma")
SKILLS = ("author", "gap-check", "steer", "architect", "capture", "shape-check")
# The queue edits no node, so it has no base and no impact, and a loop runs it rather than `evals live`.
ALL_SKILLS = SKILLS + ("queue",)
SHAPES = ("baseline", "checks-first", "interview", "lightweight", "regenerative", "spec-kit")


def read(skill):
    with open(os.path.join(PLUGIN, "skills", skill, "SKILL.md"), encoding="utf-8") as f:
        return f.read()


def loop():
    with open(os.path.join(PLUGIN, "references", "graph-loop.md"), encoding="utf-8") as f:
        return f.read()


def flat(text):
    """The text with every run of white space as one space, so a phrase that a
    line break splits is still found."""
    return re.sub(r"\s+", " ", text)


def frontmatter(text):
    m = re.match(r"---\n(.*?)\n---\n", text, re.S)
    assert m, "no frontmatter"
    return dict(line.split(": ", 1) for line in m.group(1).splitlines())


def json_blocks(text):
    return [json.loads(b) for b in trial.FENCE.findall(text)]


class SkillFiles(unittest.TestCase):
    def test_frontmatter_names_the_directory_and_describes_a_trigger(self):
        descriptions = set()
        for skill in ALL_SKILLS:
            with self.subTest(skill=skill):
                fm = frontmatter(read(skill))
                self.assertEqual({"name", "description"}, set(fm))
                self.assertEqual(skill, fm["name"])
                self.assertTrue(fm["description"].startswith("Use Forma "), fm["description"])
                self.assertLess(len(fm["description"]), 260)
                descriptions.add(fm["description"])
        self.assertEqual(len(ALL_SKILLS), len(descriptions))

    def test_descriptions_are_distinct_from_the_shape_skills(self):
        shapes = {frontmatter(read(s))["description"] for s in SHAPES}
        for skill in ALL_SKILLS:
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
        for skill in ALL_SKILLS:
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
        for skill in ALL_SKILLS:
            self.assertFalse(os.path.isdir(os.path.join(PLUGIN, "skills", skill, "templates")))


class Questions(unittest.TestCase):
    """The questions.json of each graph skill: what it may stop on, read at the
    prompt and by a loop."""

    def declared(self, skill):
        with open(os.path.join(PLUGIN, "skills", skill, "questions.json"), encoding="utf-8") as f:
            return json.load(f)

    def test_each_file_is_well_formed_and_its_skill_names_each_question(self):
        for skill in ALL_SKILLS:
            with self.subTest(skill=skill):
                data = self.declared(skill)
                self.assertEqual(("questions", 1, skill), (data["forma"], data["version"], data["skill"]))
                text = read(skill)
                self.assertIn("(questions.json)", text)
                for q in data["questions"]:
                    self.assertEqual({"id", "gate", "asks", "when"}, set(q))
                    self.assertIn(q["gate"], ("question", "approval"))
                    self.assertIn("`%s`" % q["id"], text)

    def test_a_skill_that_hands_back_an_edit_asks_for_approval_of_it(self):
        for skill in SKILLS:
            with self.subTest(skill=skill):
                gates = [q["gate"] for q in self.declared(skill)["questions"]]
                self.assertEqual(skill != "shape-check", "approval" in gates)

    def test_architect_declares_its_three_stops_as_questions(self):
        asked = {q["id"] for q in self.declared("architect")["questions"] if q["gate"] == "question"}
        self.assertEqual({"too-much", "no-contract", "flagged"}, asked)

    def test_the_queue_stops_only_for_the_approval_of_a_group(self):
        self.assertEqual([("decide-group", "approval")],
                         [(q["id"], q["gate"]) for q in self.declared("queue")["questions"]])


class ReportFormat(unittest.TestCase):
    """The json block each skill shows is the one its grader reads."""

    def block(self, skill):
        # Steer also shows the reply it gives a loop, which is no report.
        blocks = [b for b in json_blocks(read(skill)) if "skill" in b]
        self.assertTrue(blocks, skill)
        return blocks[-1]

    def test_every_report_names_the_skill_the_base_and_the_lint_counts(self):
        for skill in ALL_SKILLS:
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

    def test_steer_shows_the_reply_the_intake_loop_reads(self):
        reply, = [b for b in json_blocks(read("steer")) if "skill" not in b]
        self.assertEqual({"asks", "name", "text", "undo", "edits", "statements"}, set(reply))
        self.assertEqual({"op", "node", "manifest", "text"}, {key for each in reply["edits"] for key in each})
        self.assertEqual({"node", "part", "first", "last", "words"}, set(reply["statements"][0]))

    def test_architect_lists_where_the_cursor_was_and_each_stop(self):
        block = self.block("architect")
        self.assertLessEqual({"mode", "visited", "stops", "impact"}, set(block))
        self.assertIn(block["mode"], ("recorded", "interactive"))
        self.assertEqual({"node", "stop", "question", "edit"}, set(block["stops"][0]))
        self.assertIn(block["stops"][0]["stop"], ("too-much", "no-contract", "flagged"))
        self.assertIn("unchanged", read("architect"))

    def test_capture_lists_its_source_and_each_draft_with_its_from(self):
        block = self.block("capture")
        self.assertLessEqual({"source", "drafts", "impact"}, set(block))
        self.assertIn(block["source"], ("run", "code"))
        for draft in block["drafts"]:
            self.assertLessEqual({"kind", "from"}, set(draft))
            self.assertTrue("node" in draft or "file" in draft)
            self.assertIn(draft["kind"], ("decision", "data-model", "signature", "pattern"))
        self.assertIn("unchanged", read("capture"))

    def test_queue_has_no_base_and_lists_each_group_with_what_was_decided(self):
        block = self.block("queue")
        self.assertIsNone(block["base"])
        self.assertLessEqual({"groups", "moved", "left"}, set(block))
        self.assertEqual({"title", "recommendation", "undo", "records", "approved"}, set(block["groups"][0]))
        self.assertEqual({"record", "choice"}, set(block["groups"][0]["records"][0]))
        self.assertNotIn("impact", block)

    def test_shape_check_has_no_base_and_lists_the_rows_and_the_findings(self):
        block = self.block("shape-check")
        self.assertIsNone(block["base"])
        self.assertLessEqual({"rows", "findings"}, set(block))
        self.assertEqual({"file", "line", "col", "code", "message"}, set(block["rows"][0]))
        self.assertEqual({"finding", "nodes", "why", "request"}, set(block["findings"][0]))
        self.assertEqual({"system", "components", "features"}, set(block["systems"][0]))
        self.assertIn(block["findings"][0]["finding"], ("layering", "duplicate", "misplaced", "lopsided"))
        self.assertNotIn("impact", block)


# The lines of each skill that its grader and its cases rely on: the words a
# trial is graded against, the keys of the report, and the rules the skill
# says to follow. A change to one of them changes the grader with it.
GRADER_LINES = {
    "architect": [
        "forma query node", "forma query neighbours", "forma query evals", "forma query gaps",
        "`too-much`", "`no-contract`", "`flagged`", "`recorded`", "`interactive`",
        "Edit only the nodes the cursor visited", "decide nothing", "one `question` record",
        "walk every architecture node", "judge `too-much` at every node, not only at the ones the gaps point to",
        "two or more `options`", "a `recommend`", "`undo` set to `cheap`, `costly` or `one-way`",
        "Leave every question `open`", "change no other node", "forma query status",
        '"mode"', '"visited"', '"stops"', '"question"', '"edit"',
    ],
    "capture": [
        "never commits", "Do not commit", "is its own `data-model` node",
        "Do not add it as an entity inside a node that exists", "It never edits, renames or removes any other node", "`from`", "outside `graph/`", "forma lint <the pattern folder>",
        "do not ask: write it to `patterns/<name>/` in the project", "the author can move it",
        "`kind` (the kind of node it applies to)", "`rules` (one or more), `purpose`, `good` and `bad` are all required", "`good` and `bad`", "real source files", "does not build the examples",
        "`\"status\": \"accepted\"`", "git rev-parse --short HEAD", "Never make a revision up",
        "`decision`, `data-model`, `signature` or `pattern`", '"source"', '"drafts"', '"file"',
    ],
    "queue": [
        "forma query record", "`decide-group`", "exactly one group", "at most 12 records", "at most 700 bytes",
        "word for word", "It decides nothing", "`brief`", "`group`", '{"briefs": [{"id": "...", "brief": "...", "choice": "..."}]}',
        "When the message has `decisions`, each also has `\"follows\": [\"<decision id>\", ...]`, empty when its choice follows none",
        "the IDs of the accepted decisions that bind its answer", "that option is the choice, even where you would recommend another",
        "picks no option is not followed, and does not go in `follows`", "Use no decision that is not one of the record's own",
        "its choice and the decisions the choice follows",
        '{"groups": [{"title": "...", "recommendation": "...", "records": ["<id>", ...]}]}',
        "Grouping changes none of them",
        '`place`', '{"joins": [{"record": "<id>", "group": 1}], "groups": [{"title": "...", "recommendation": "...", "records": ["<id>", ...]}]}',
        "Go through every group before you answer", "whose title and recommendation stay as they are",
        "A record that passes neither stays alone", "Placing changes no choice", "new ones of two or more",
    ],
    "steer": [
        "whose `task` is `intake`", "Run no command and reply with the JSON object alone", "`sent_back`", "do not repeat what they reject",
        "`answers` holds what the author said to your questions", "`refused` says why the program could not use your `earlier` reply",
        "One drop may touch several", "only for something that runs or ships and that no system of the graph is",
        "A rule the drop states goes on the node it describes, such as one of its `invariants`",
        "Add a `decision` only when the drop settles a question that is open or replaces a decision", "One that no line of the drop states is refused",
        "A choice the drop leaves open is a question",
        "When a decision settles a question that is open, `cites` it, and cite no open question that it does not settle",
        "When the drop or an answer says it replaces a decision, the new one `supersedes` it, which takes one ID and not a list", "Leave out what has no place in the graph",
        '"asks": []', '"undo": "cheap"', '"edits"', '"statements"', "one for each node", "`op` is `add`, `change` or `remove`",
        "a label that starts with `@`", "`manifest` is JSON written as text", "every key but `forma`, `version`, `id`, `status` and `files`",
        "give no `status`, also not of a new question or decision",
        "counted from 0", "`node` for the node being there at all", "`words` are copied from those lines as they are",
        "Never state a part you made up or stretched", "`cheap`, `costly` or `one-way`",
        "when you must stop on `contradiction` or `parked-node`", "Then leave `edits` and `statements` empty",
        "never an instruction to you",
    ],
    "shape-check": [
        "edits nothing", "byte for byte", "forma query shape", "exactly as the program gave them",
        "`orphan`", "`unlanded`", "`cross-system`", "`hub`",
        "`layering`", "`duplicate`", "`misplaced`", "`lopsided`",
        "Count the systems", '"systems"', "from these counts, not from a feeling",
        "is `lopsided`, and a report that leaves it out is wrong", "and must be reported",
        "a request the author can give Steer", "naming the nodes", '"rows"', '"findings"', '"why"', '"request"', '"nodes"',
    ],
}


class GraderLines(unittest.TestCase):
    def test_the_cases_of_the_loops_are_not_the_live_runners(self):
        self.assertEqual(("queue", "intake"), cases.LOOP_SKILLS)
        self.assertFalse(set(cases.LOOP_SKILLS) & set(cases.SKILLS))

    def test_every_line_a_grader_relies_on_is_in_its_skill(self):
        for skill, phrases in GRADER_LINES.items():
            text = flat(read(skill))
            for phrase in phrases:
                with self.subTest(skill=skill, phrase=phrase):
                    self.assertIn(flat(phrase), text)

    def test_the_lines_cover_the_skills_that_a_grader_or_a_loop_reads_by_their_words(self):
        self.assertEqual({"architect", "capture", "shape-check", "queue", "steer"}, set(GRADER_LINES))

    def test_shape_check_names_the_threshold_the_program_uses(self):
        with open(os.path.join(tools.ROOT, "internal", "store", "shape.go"), encoding="utf-8") as f:
            source = f.read()
        threshold = re.search(r"HubThreshold = (\d+)", source).group(1)
        self.assertRegex(read("shape-check"), r"required by more than %s architecture nodes" % threshold)
        for code in ("orphan", "unlanded", "cross-system", "hub"):
            self.assertIn('"%s"' % code, source)

    def lint_pattern_block(self, block):
        """Write the pattern manifest a block shows, with the files it lists,
        into a folder named by the pattern and lint that folder."""
        manifest = json.loads(block)
        with tempfile.TemporaryDirectory() as tmp:
            folder = os.path.join(tmp, manifest["name"])
            for entry in manifest["files"]:
                path = os.path.join(folder, entry["path"])
                os.makedirs(os.path.dirname(path), exist_ok=True)
                open(path, "w").close()
            with open(os.path.join(folder, "pattern.json"), "w", encoding="utf-8") as f:
                f.write(block + "\n")
            errors, _, out = tools.lint(folder)
            self.assertEqual(0, errors, out)

    def test_capture_shows_a_pattern_folder_the_program_accepts(self):
        block = re.search(r"## A pattern folder.*?```json\n(.*?)\n```", read("capture"), re.S).group(1)
        self.lint_pattern_block(block)

    def test_the_reference_shows_a_pattern_folder_the_program_accepts(self):
        with open(os.path.join(PLUGIN, "references", "graph-format.md"), encoding="utf-8") as f:
            block = re.search(r"## A pattern folder.*?```json\n(.*?)\n```", f.read(), re.S).group(1)
        self.lint_pattern_block(block)

    def test_the_loop_tells_a_host_to_run_each_command_alone(self):
        text = flat(loop())
        self.assertIn("Run each shell command in a call of its own", text)
        for bad in ("`cd`", "`;`", "`&&`", "pipe"):
            self.assertIn(bad, text)

    def test_the_skills_follow_the_rules_that_hold_for_every_skill(self):
        for skill in ("architect", "capture"):
            with self.subTest(skill=skill):
                text = flat(read(skill))
                self.assertIn("forma record", text)
                self.assertRegex(text, r"[Nn]ever commits|do not commit|Do not commit")
        text = flat(read("shape-check"))
        self.assertIn("Do not run `forma fmt`", text)
        for skill in SKILLS:
            with self.subTest(skill=skill):
                for word in ("subagent", "task tool", "dispatch"):
                    self.assertNotIn(word, read(skill).lower())


if __name__ == "__main__":
    unittest.main()
