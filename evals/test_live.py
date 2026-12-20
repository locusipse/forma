"""The live runner, without a model: what it refuses, what it sets, and the
trial it leaves, with a stand-in for the host that copies a saved trial."""
import argparse
import contextlib
import io
import json
import os
import shutil
import subprocess
import tempfile
import unittest
from unittest import mock

from . import cases, grade, live, tools, trial

FIXTURES = os.path.join(os.path.dirname(os.path.abspath(__file__)), "fixtures")


def args(**kw):
    p = argparse.ArgumentParser()
    live.add_arguments(p)
    return p.parse_args([a for k, v in kw.items() for a in (["--" + k.replace("_", "-")] + ([] if v is True else [str(v)]))])


def main(a, env):
    err, out = io.StringIO(), io.StringIO()
    with contextlib.redirect_stderr(err), contextlib.redirect_stdout(out):
        code = live.main(a, env)
    return code, out.getvalue(), err.getvalue()


class Refusals(unittest.TestCase):
    def setUp(self):
        self.out = tempfile.mkdtemp(prefix="forma-evals-out-")
        self.addCleanup(shutil.rmtree, self.out, ignore_errors=True)
        patcher = mock.patch.object(live.subprocess, "run", side_effect=AssertionError("a process was started"))
        patcher.start()
        self.addCleanup(patcher.stop)

    def test_it_refuses_without_the_flag(self):
        code, _, err = main(args(out=self.out), {})
        self.assertEqual(2, code)
        self.assertIn("--live", err)
        self.assertEqual([], os.listdir(self.out))

    def test_the_environment_variable_stands_for_the_flag_only_when_it_is_1(self):
        for value in ("", "0", "yes", "true"):
            with self.subTest(value=value):
                self.assertFalse(live.authorized(args(), {"FORMA_EVALS_LIVE": value}))
        self.assertTrue(live.authorized(args(), {"FORMA_EVALS_LIVE": "1"}))
        self.assertTrue(live.authorized(args(live=True), {}))

    def test_it_refuses_an_out_folder_inside_the_checkout(self):
        code, _, err = main(args(live=True, out=os.path.join(tools.ROOT, "runs")), {})
        self.assertEqual(2, code)
        self.assertIn("outside this checkout", err)
        self.assertFalse(os.path.exists(os.path.join(tools.ROOT, "runs")))

    def test_it_refuses_an_out_folder_inside_any_git_checkout(self):
        for kind in ("folder", "file"):
            with self.subTest(kind=kind), tempfile.TemporaryDirectory() as repo:
                if kind == "folder":
                    os.mkdir(os.path.join(repo, ".git"))
                else:
                    with open(os.path.join(repo, ".git"), "w") as f:
                        f.write("gitdir: /elsewhere\n")
                out = os.path.join(repo, "deep", "runs")
                code, _, err = main(args(live=True, out=out), {})
                self.assertEqual(2, code)
                self.assertIn("git checkout", err)
                self.assertFalse(os.path.exists(out))

    def test_a_checkout_the_runner_made_itself_is_not_refused(self):
        with tempfile.TemporaryDirectory() as repo:
            os.mkdir(os.path.join(repo, ".git"))
            project = os.path.join(repo, "project")
            self.assertEqual(os.path.realpath(repo), live.git_checkout_above(project))
            self.assertIsNone(live.git_checkout_above(project, own=[repo]))

    def test_a_folder_outside_every_checkout_is_not_refused(self):
        self.assertIsNone(live.git_checkout_above(self.out))

    def test_it_refuses_a_run_folder_inside_a_checkout_before_making_anything(self):
        with tempfile.TemporaryDirectory() as repo:
            os.mkdir(os.path.join(repo, ".git"))
            with self.assertRaises(live.Refused):
                live.run_one("claude", cases.load("steer", "tic-tac-toe-undo"), 1, repo, live.telemetry_env({}))
            self.assertEqual([".git"], os.listdir(repo))

    def test_git_variables_are_not_passed_to_a_host(self):
        env = live.run_environment({"PATH": "/bin", "GIT_DIR": "/x/.git", "GIT_WORK_TREE": "/x", "HOME": "/h"})
        self.assertEqual({"PATH": "/bin", "HOME": "/h"}, env)

    def test_it_refuses_without_an_out_folder(self):
        code, _, err = main(args(live=True), {})
        self.assertEqual(2, code)

    def test_it_refuses_a_plan_larger_than_max_calls(self):
        code, _, err = main(args(live=True, out=self.out, runs=10, max_calls=5), {})
        self.assertEqual(2, code)
        self.assertIn("--max-calls", err)

    def test_a_dry_run_prints_the_plan_and_starts_nothing(self):
        code, out, _ = main(args(dry_run=True, host="claude", skill="steer", runs=2), {})
        self.assertEqual(0, code)
        self.assertIn("claude steer/tic-tac-toe-undo run 2", out)
        self.assertIn("claude steer/chain-authored-undo run 1", out)
        self.assertTrue(out.rstrip().endswith("10 model calls"))

    def test_the_plan_is_every_host_case_and_run(self):
        self.assertEqual(2 * len(cases.all_cases()) * 3, len(live.plan(args(runs=3))))
        self.assertEqual(1, len(live.plan(args(host="codex", case="bookmarks"))))


class ShapePrompts(unittest.TestCase):
    def test_a_shape_is_given_the_brief_the_default_path_and_a_place_for_the_closing_note(self):
        for c in cases.all_cases():
            if c.skill not in cases.SHAPES:
                continue
            with self.subTest(case=c.skill):
                for host in ("claude", "codex"):
                    text = live.prompt(c, host, "/p", "/b")
                    self.assertIn(c.task(), text)
                    self.assertIn("default output path", text)
                    self.assertIn("forma-report.md", text)
                    self.assertNotIn("base copy", text)
                    self.assertNotIn("graph", text)
                self.assertIn("skills/%s/SKILL.md" % c.skill, live.prompt(c, "codex", "/p", "/b"))

    def test_the_interview_is_given_the_engineers_answers_and_told_to_leave_the_rest_open(self):
        c = cases.load("interview", "quiet-hours")
        text = live.prompt(c, "claude", "/p", "/b")
        for a in c.answers:
            self.assertIn(a["answer"], text)
            self.assertIn(a["ask"], text)
        self.assertIn("stays open", text)

    def test_only_the_interview_is_given_answers(self):
        for c in cases.all_cases():
            self.assertEqual(c.skill == "interview", "engineer's answers" in live.prompt(c, "claude", "/p", "/b"))

    def test_the_plan_covers_every_shape_and_fits_the_default_limit(self):
        runs = live.plan(args())
        self.assertEqual(set(cases.SHAPES), {c.skill for _, c, _ in runs} & set(cases.SHAPES))
        self.assertLessEqual(len(runs), args().max_calls)
        self.assertEqual(6 * 2, len([r for r in runs if r[1].skill in cases.SHAPES]))
        self.assertEqual(set(cases.GRAPH_SKILLS), {c.skill for _, c, _ in runs} & set(cases.GRAPH_SKILLS))


class GraphSkillPrompts(unittest.TestCase):
    def test_the_architect_is_told_that_nobody_can_answer(self):
        c = cases.load("architect", "tic-tac-toe-stops")
        for host in ("claude", "codex"):
            text = live.prompt(c, host, "/p", "/b")
            self.assertIn("Nobody can answer", text)
            self.assertIn("no author", text)
            self.assertIn("Make the base copy", text)
            self.assertIn(c.task(), text)
        self.assertIn("skills/architect/SKILL.md", live.prompt(c, "codex", "/p", "/b"))

    def test_claude_is_told_to_run_each_command_alone_and_codex_is_not(self):
        for c in cases.all_cases():
            with self.subTest(case=c.name):
                text = live.prompt(c, "claude", "/p", "/b")
                self.assertIn(live.BASH_RULE, text)
                for word in ("own Bash call", "no cd", "no pipes", "Read tool"):
                    self.assertIn(word, text)
                self.assertNotIn(live.BASH_RULE, live.prompt(c, "codex", "/p", "/b"))

    def test_claude_is_told_to_copy_the_graph_with_rsync_and_codex_is_not(self):
        for c in cases.all_cases():
            if c.skill in cases.SHAPES or c.skill == "shape-check":
                continue
            with self.subTest(case=c.name):
                text = live.prompt(c, "claude", "/p", "/b")
                self.assertIn("refuses a recursive cp", text)
                self.assertIn("`rsync -a graph/ /b/graph/`", text)
                codex = live.prompt(c, "codex", "/p", "/b")
                self.assertNotIn("rsync", codex)
                self.assertNotIn("recursive cp", codex)
        text = live.prompt(cases.load("shape-check", "bookshop-planted"), "claude", "/p", "/b")
        self.assertNotIn("rsync", text)

    def test_the_allow_list_is_not_widened_to_take_a_compound_command(self):
        for pattern in live.CLAUDE_BASH:
            for joiner in (";", "&&", "|"):
                self.assertNotIn(joiner, pattern)

    def test_shape_check_is_told_to_make_no_base(self):
        c = cases.load("shape-check", "bookshop-planted")
        text = live.prompt(c, "claude", "/p", "/b")
        self.assertIn("edits nothing", text)
        self.assertNotIn("Make the base copy", text)
        self.assertIn("forma-report.md", text)

    def test_capture_is_given_its_revision_and_its_folder_where_the_case_has_them(self):
        code = live.prompt(cases.load("capture", "code-pattern"), "claude", "/p", "/b")
        self.assertIn("revision 4c1e9b2", code)
        self.assertIn("pattern folder under patterns/", code)
        self.assertIn("inputs/play.go", code)
        bare = live.prompt(cases.load("capture", "code-pattern-default-folder"), "claude", "/p", "/b")
        self.assertNotIn("pattern folder under", bare)
        self.assertNotIn("patterns/", bare)
        run = live.prompt(cases.load("capture", "run-decision"), "claude", "/p", "/b")
        self.assertNotIn("revision", run)
        self.assertNotIn("pattern folder", run)
        self.assertIn("inputs/run.txt", run)

    def test_the_inputs_of_a_capture_case_are_put_in_the_project(self):
        c = cases.load("capture", "code-graph")
        with tempfile.TemporaryDirectory() as tmp:
            c.materialize(tmp)
            self.assertTrue(os.path.isfile(os.path.join(tmp, "inputs", "undo.go")))
            self.assertTrue(tools.has_graph(tmp))

    def test_the_claude_allow_list_lets_a_skill_lint_a_pattern_folder_and_write_it_in_the_project(self):
        self.assertIn("Bash(forma:*)", live.CLAUDE_BASH)
        with tempfile.TemporaryDirectory() as project, tempfile.TemporaryDirectory() as base:
            cmd = live.claude_command("go", project, base)
            self.assertIn("Write(/%s/**)" % os.path.realpath(project), cmd)


class Observation(unittest.TestCase):
    def test_the_telemetry_variables_are_set(self):
        env = live.telemetry_env({"PATH": "/bin"})
        self.assertEqual("1", env["CLAUDE_CODE_ENABLE_TELEMETRY"])
        for kind in ("METRICS", "LOGS", "TRACES"):
            self.assertEqual("otlp", env["OTEL_%s_EXPORTER" % kind])
        self.assertEqual("http://127.0.0.1:4318", env["OTEL_EXPORTER_OTLP_ENDPOINT"])
        self.assertEqual("/bin", env["PATH"])

    def test_a_caller_may_point_it_elsewhere(self):
        env = live.telemetry_env({"OTEL_EXPORTER_OTLP_ENDPOINT": "http://collector:4318"})
        self.assertEqual("http://collector:4318", env["OTEL_EXPORTER_OTLP_ENDPOINT"])

    def test_codex_is_given_its_log_exporter_and_the_run_tag(self):
        opts = live.codex_otel({"OTEL_EXPORTER_OTLP_ENDPOINT": "http://127.0.0.1:4318/",
                                "OTEL_RESOURCE_ATTRIBUTES": "a=b,eval.run=t1"})
        self.assertIn('otel.environment="t1"', opts)
        self.assertTrue(any("http://127.0.0.1:4318/v1/logs" in o for o in opts))


class Commands(unittest.TestCase):
    def test_claude_loads_the_plugin_from_this_checkout_and_names_the_skill(self):
        for c in cases.all_cases():
            with self.subTest(case=c.name):
                text = live.prompt(c, "claude", "/p", "/b")
                cmd = live.claude_command(text, "/p", "/b")
                self.assertEqual(os.path.join(tools.ROOT, "plugins", "forma"), cmd[cmd.index("--plugin-dir") + 1])
                self.assertIn("forma:%s skill" % c.skill, text)
                self.assertNotIn("--dangerously-skip-permissions", cmd)
                self.assertIn(c.task(), text)

    def allowed_tools(self, project="/p", base="/b"):
        cmd = live.claude_command("go", project, base)
        return cmd[cmd.index("--allowedTools") + 1:cmd.index("--add-dir")]

    def test_claude_may_write_only_in_the_project_and_the_base_folder(self):
        with tempfile.TemporaryDirectory() as project, tempfile.TemporaryDirectory() as base:
            allowed = self.allowed_tools(project, base)
            for tool in ("Edit", "Write"):
                self.assertEqual(["%s(/%s/**)" % (tool, os.path.realpath(d)) for d in (project, base)],
                                 [a for a in allowed if a.startswith(tool + "(")])
            for bare in ("Edit", "Write"):
                self.assertNotIn(bare, allowed)
            self.assertIn("Skill", allowed)

    def test_claude_is_given_no_unrestricted_bash_and_only_the_commands_the_skills_need(self):
        allowed = self.allowed_tools()
        self.assertNotIn("Bash", allowed)
        self.assertEqual(sorted(live.CLAUDE_BASH), sorted(a for a in allowed if a.startswith("Bash")))
        self.assertEqual(["Read", "Glob", "Grep", "Skill"], [a for a in allowed if "(" not in a])
        commands = {a[len("Bash("):-len(":*)")] for a in live.CLAUDE_BASH if a.endswith(":*)")}
        self.assertEqual({"forma", "git worktree", "git archive", "mkdir", "cp", "rsync", "ls", "cat", "diff"},
                         commands - {"git status", "git diff", "git log", "git show", "git rev-parse", "git ls-files"})
        for a in live.CLAUDE_BASH:
            self.assertTrue(a.startswith("Bash(") and a.endswith(")"), a)
        # rm is allowed only as the glob that deletes a node folder under graph/.
        self.assertEqual(["Bash(rm -r graph/*)"], [a for a in allowed if a.startswith("Bash(rm")])
        # Nothing that writes to a repository, installs, runs a script or reaches the network.
        for banned in ("git commit", "git push", "git add", "git checkout", "git reset", "git clean", "git init",
                       "rm", "mv", "sh", "bash", "python", "python3", "curl", "tar", "sed", "chmod", "git config"):
            self.assertNotIn("Bash(%s:*)" % banned, allowed)
        cmd = live.claude_command("go", "/p", "/b")
        self.assertEqual("dontAsk", cmd[cmd.index("--permission-mode") + 1])

    def test_codex_writes_only_in_the_project_and_the_base_folder_with_no_tmp_and_no_network(self):
        cmd = live.codex_command("go", "/p", "/b", "/l", live.telemetry_env({}))
        self.assertEqual("workspace-write", cmd[cmd.index("-s") + 1])
        self.assertEqual("/p", cmd[cmd.index("-C") + 1])
        self.assertEqual(["/b"], [cmd[i + 1] for i, a in enumerate(cmd) if a == "--add-dir"])
        for setting in ("sandbox_workspace_write.exclude_slash_tmp=true",
                        "sandbox_workspace_write.exclude_tmpdir_env_var=true",
                        "sandbox_workspace_write.network_access=false"):
            self.assertIn(setting, cmd)
        self.assertNotIn("danger-full-access", cmd)
        self.assertNotIn("--dangerously-bypass-approvals-and-sandbox", cmd)

    def test_codex_is_told_to_read_the_skill_file(self):
        c = cases.load("gap-check", "tic-tac-toe-planted")
        text = live.prompt(c, "codex", "/p", "/b")
        self.assertIn("skills/gap-check/SKILL.md", text)
        cmd = live.codex_command(text, "/p", "/b", "/l", live.telemetry_env({}))
        self.assertEqual("workspace-write", cmd[cmd.index("-s") + 1])
        self.assertEqual("/p", cmd[cmd.index("-C") + 1])

    def test_the_prompt_fixes_where_the_report_goes(self):
        for c in cases.all_cases():
            self.assertIn("forma-report.md", live.prompt(c, "claude", "/p", "/b"))


class Trial(unittest.TestCase):
    """run_one with a stand-in for the host: it does what a skill would, from
    a saved trial, and the harness collects and grades it."""

    def stand_in(self, fixture):
        real = subprocess.run

        def fake(cmd, **kw):
            if cmd[0] in ("claude", "codex") and "--version" in cmd:
                return subprocess.CompletedProcess(cmd, 0, "9.9.9\n", "")
            if cmd[0] in ("claude", "codex"):
                project = kw["cwd"]
                for name in ("graph", "specs", "patterns"):
                    shutil.rmtree(os.path.join(project, name), ignore_errors=True)
                    if os.path.isdir(os.path.join(FIXTURES, fixture, "after", name)):
                        shutil.copytree(os.path.join(FIXTURES, fixture, "after", name), os.path.join(project, name))
                shutil.copy(os.path.join(FIXTURES, fixture, "report.md"), os.path.join(project, "forma-report.md"))
                return subprocess.CompletedProcess(cmd, 0, "{}", "")
            return real(cmd, **kw)
        return fake

    def run_case(self, host, skill, name, fixture, strays=()):
        """strays: files the stand-in writes, as a host that left its folder
        would: a dict of path to text (a path may be an existing file)."""
        out = tempfile.mkdtemp(prefix="forma-evals-out-")
        self.addCleanup(shutil.rmtree, out, ignore_errors=True)
        self.watched = tempfile.mkdtemp(prefix="forma-evals-watched-")
        self.addCleanup(shutil.rmtree, self.watched, ignore_errors=True)
        with open(os.path.join(self.watched, "kept.txt"), "w") as f:
            f.write("as it was")
        case = cases.load(skill, name)
        fake = self.stand_in(fixture)

        def host_that_strays(cmd, **kw):
            proc = fake(cmd, **kw)
            if cmd[0] in ("claude", "codex") and "--version" not in cmd:
                for path, text in strays:
                    with open(path.replace("WATCHED", self.watched), "w") as f:
                        f.write(text)
            return proc
        # The checkout and --out are not watched in a test: a temporary folder stands in.
        with mock.patch.object(live.subprocess, "run", side_effect=host_that_strays), \
                mock.patch.object(live, "watched_roots", return_value=[self.watched]), \
                contextlib.redirect_stderr(io.StringIO()):
            result, checks = live.run_one(host, case, 1, out, live.telemetry_env({}))
        return out, result, checks

    def test_a_run_leaves_a_trial_the_graders_pass(self):
        for host in ("claude", "codex"):
            with self.subTest(host=host):
                out, result, checks = self.run_case(host, "steer", "tic-tac-toe-undo", "steer-pass")
                self.assertTrue(grade.passed(checks), checks)
                root = os.path.join(out, host, "tic-tac-toe-undo", "run-1")
                tdir = os.path.join(root, "trial")
                self.assertEqual(0, result["exit"])
                for name in ("trial.json", "report.md"):
                    self.assertTrue(os.path.exists(os.path.join(tdir, name)), name)
                for side in ("base", "after"):
                    self.assertTrue(tools.has_graph(os.path.join(tdir, side)), side)
                for name in ("result.json", "grade.json", "logs/prompt.txt", "logs/stdout"):
                    self.assertTrue(os.path.exists(os.path.join(root, name)), name)
                self.assertEqual(checks[:-1], grade.grade(tdir))
                self.assertEqual({"name": "outside_writes", "ok": True, "detail": ""}, checks[-1])
                project = cases.load("steer", "tic-tac-toe-undo").project_dir()
                self.assertEqual(grade.tree_bytes(os.path.join(project, "graph")),
                                 grade.tree_bytes(os.path.join(tdir, "base", "graph")))

    def test_a_run_that_collapses_a_region_and_states_the_lost_rules_is_graded_on_them(self):
        for host in ("claude", "codex"):
            with self.subTest(host=host):
                out, result, checks = self.run_case(host, "steer", "game-engine-collapse-math", "steer-collapse-pass")
                self.assertTrue(grade.passed(checks), checks)
                self.assertTrue({"lost_rules_stated", "rules_carried"} <= {c["name"] for c in checks})
                tdir = os.path.join(out, host, "game-engine-collapse-math", "run-1", "trial")
                self.assertEqual(grade.tree_bytes(os.path.join(cases.load("steer", "game-engine-collapse-math").project_dir(), "graph")),
                                 grade.tree_bytes(os.path.join(tdir, "base", "graph")))

    def test_a_run_of_a_shape_leaves_the_spec_folder_in_the_trial_and_it_is_graded(self):
        for shape, case in (("baseline", "retry-command"), ("interview", "quiet-hours")):
            for host in ("claude", "codex"):
                with self.subTest(shape=shape, host=host):
                    out, result, checks = self.run_case(host, shape, case, shape + "-pass")
                    self.assertTrue(grade.passed(checks), checks)
                    tdir = os.path.join(out, host, case, "run-1", "trial")
                    self.assertTrue(os.path.isfile(os.path.join(tdir, "after", "specs", case, "v1", "spec.md" if shape == "interview" else "prd.md")))
                    self.assertTrue(os.path.isfile(os.path.join(tdir, "report.md")))
                    self.assertFalse(os.path.exists(os.path.join(tdir, "after", "graph")))

    def test_a_run_of_each_new_graph_skill_leaves_a_trial_the_graders_pass(self):
        for skill, case, fixture in (("architect", "tic-tac-toe-stops", "architect-pass"),
                                     ("shape-check", "bookshop-planted", "shape-check-pass"),
                                     ("capture", "code-pattern", "capture-pattern-pass"),
                                     ("capture", "code-pattern-default-folder", "capture-pattern-default-pass"),
                                     ("capture", "run-decision", "capture-run-pass")):
            for host in ("claude", "codex"):
                with self.subTest(skill=skill, case=case, host=host):
                    out, result, checks = self.run_case(host, skill, case, fixture)
                    self.assertTrue(grade.passed(checks), checks)
                    tdir = os.path.join(out, host, case, "run-1", "trial")
                    self.assertTrue(os.path.isfile(os.path.join(tdir, "report.md")))
                    self.assertTrue(tools.has_graph(os.path.join(tdir, "base")))

    def test_a_pattern_file_a_run_wrote_is_kept_in_the_trial(self):
        out, _, _ = self.run_case("claude", "capture", "code-pattern", "capture-pattern-pass")
        tdir = os.path.join(out, "claude", "code-pattern", "run-1", "trial")
        self.assertTrue(os.path.isfile(os.path.join(tdir, "after", "patterns", "game-state-library", "pattern.json")))
        self.assertFalse(os.path.exists(os.path.join(tdir, "base", "patterns")))
        self.assertFalse(os.path.exists(os.path.join(tdir, "after", "inputs")))

    def test_a_shape_run_that_wrote_a_wrong_spec_fails_its_checks(self):
        _, _, checks = self.run_case("claude", "lightweight", "backup-quiet", "lightweight-fail")
        self.assertEqual({"sections", "no_placeholders", "traced"}, {c["name"] for c in checks if not c["ok"]})

    def test_a_trial_of_a_skill_that_did_the_wrong_thing_fails(self):
        _, _, checks = self.run_case("claude", "steer", "lending-reminder", "steer-fail")
        self.assertEqual({"touches_only_expected", "impact_matches"}, {c["name"] for c in checks if not c["ok"]})

    def test_a_file_written_outside_the_trial_folder_fails_the_trial_even_when_the_skill_passed(self):
        for what, strays in (("a new file", [("WATCHED/stray.txt", "x")]),
                             ("a changed file", [("WATCHED/kept.txt", "changed")])):
            with self.subTest(what=what):
                out, result, checks = self.run_case("claude", "steer", "tic-tac-toe-undo", "steer-pass", strays)
                self.assertFalse(grade.passed(checks))
                self.assertEqual(["outside_writes"], [c["name"] for c in checks if not c["ok"]])
                detail = checks[-1]["detail"]
                self.assertIn("stray.txt" if "new" in what else "kept.txt", detail)
                self.assertEqual(1, len(result["outside_writes"]))
                with open(os.path.join(out, "claude", "tic-tac-toe-undo", "run-1", "grade.json"), encoding="utf-8") as f:
                    self.assertIn("outside_writes", [c["name"] for c in json.load(f) if not c["ok"]])

    def test_a_run_that_stays_in_its_folder_has_nothing_outside(self):
        _, result, checks = self.run_case("codex", "steer", "tic-tac-toe-undo", "steer-pass")
        self.assertEqual([], result["outside_writes"])
        self.assertTrue(grade.passed(checks))

    def test_the_watch_covers_this_checkout_and_the_out_folder(self):
        self.assertEqual([tools.ROOT, "/out"], live.watched_roots("/out"))


class Fingerprints(unittest.TestCase):
    def setUp(self):
        self.root = tempfile.mkdtemp(prefix="forma-evals-fp-")
        self.addCleanup(shutil.rmtree, self.root, ignore_errors=True)
        os.makedirs(os.path.join(self.root, "a", "own"))
        os.makedirs(os.path.join(self.root, ".git"))
        for rel in ("a/one.txt", "a/own/inside.txt", ".git/HEAD"):
            with open(os.path.join(self.root, rel), "w") as f:
                f.write("1")

    def test_added_removed_and_changed_files_are_found_and_the_skipped_folder_and_git_are_not_read(self):
        skip = [os.path.join(self.root, "a", "own")]
        before = live.fingerprint(self.root, skip)
        self.assertNotIn(os.path.join(self.root, "a", "own", "inside.txt"), before)
        self.assertNotIn(os.path.join(self.root, ".git", "HEAD"), before)
        self.assertEqual([], live.changes(before, live.fingerprint(self.root, skip)))
        with open(os.path.join(self.root, "a", "own", "inside.txt"), "w") as f:
            f.write("allowed")
        with open(os.path.join(self.root, ".git", "HEAD"), "w") as f:
            f.write("ignored")
        self.assertEqual([], live.changes(before, live.fingerprint(self.root, skip)))
        with open(os.path.join(self.root, "a", "one.txt"), "w") as f:
            f.write("longer")
        open(os.path.join(self.root, "new"), "w").close()
        os.mkdir(os.path.join(self.root, "newdir"))
        got = live.changes(before, live.fingerprint(self.root, skip))
        self.assertEqual(["changed " + os.path.join(self.root, "a", "one.txt"),
                          "added " + os.path.join(self.root, "new"),
                          "added " + os.path.join(self.root, "newdir")], sorted(got, key=lambda l: (l.split()[0] != "changed", l)))
        os.remove(os.path.join(self.root, "a", "one.txt"))
        self.assertIn("removed " + os.path.join(self.root, "a", "one.txt"),
                      live.changes(before, live.fingerprint(self.root, skip)))


class Summary(unittest.TestCase):
    def test_the_summary_counts_runs_and_failed_checks(self):
        out = tempfile.mkdtemp(prefix="forma-evals-out-")
        self.addCleanup(shutil.rmtree, out, ignore_errors=True)
        case = cases.load("steer", "tic-tac-toe-undo")
        live.summarize(out, [("claude", case, True, []), ("claude", case, False, ["impact_matches"])])
        with open(os.path.join(out, "summary.json"), encoding="utf-8") as f:
            data = json.load(f)
        self.assertEqual([{"skill": "steer", "case": "tic-tac-toe-undo", "host": "claude", "runs": 2, "passed": 1,
                           "failed": {"impact_matches": 1}}], data)
        with open(os.path.join(out, "summary.md"), encoding="utf-8") as f:
            self.assertIn("| 1/2 | impact_matches x1 |", f.read())


if __name__ == "__main__":
    unittest.main()
