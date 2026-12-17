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
        self.assertTrue(out.rstrip().endswith("6 model calls"))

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
        self.assertLessEqual(len(runs), 30)
        self.assertEqual(6 * 2, len([r for r in runs if r[1].skill in cases.SHAPES]))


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

    def test_claude_may_write_only_in_the_project_and_the_base_folder(self):
        with tempfile.TemporaryDirectory() as project, tempfile.TemporaryDirectory() as base:
            cmd = live.claude_command("go", project, base)
            allowed = cmd[cmd.index("--allowedTools") + 1:cmd.index("--add-dir")]
            edits = [a for a in allowed if a.startswith("Edit(")]
            self.assertEqual(["Edit(/%s/**)" % os.path.realpath(d) for d in (project, base)], edits)
            self.assertNotIn("Write", allowed)
            self.assertIn("Skill", allowed)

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
                for name in ("graph", "specs"):
                    shutil.rmtree(os.path.join(project, name), ignore_errors=True)
                    if os.path.isdir(os.path.join(FIXTURES, fixture, "after", name)):
                        shutil.copytree(os.path.join(FIXTURES, fixture, "after", name), os.path.join(project, name))
                shutil.copy(os.path.join(FIXTURES, fixture, "report.md"), os.path.join(project, "forma-report.md"))
                return subprocess.CompletedProcess(cmd, 0, "{}", "")
            return real(cmd, **kw)
        return fake

    def run_case(self, host, skill, name, fixture):
        out = tempfile.mkdtemp(prefix="forma-evals-out-")
        self.addCleanup(shutil.rmtree, out, ignore_errors=True)
        case = cases.load(skill, name)
        with mock.patch.object(live.subprocess, "run", side_effect=self.stand_in(fixture)):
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
                for name in ("trial.json", "report.md", "base/graph/atlas.kdl", "after/graph/atlas.kdl"):
                    self.assertTrue(os.path.exists(os.path.join(tdir, name)), name)
                for name in ("result.json", "grade.json", "logs/prompt.txt", "logs/stdout"):
                    self.assertTrue(os.path.exists(os.path.join(root, name)), name)
                self.assertEqual(checks, grade.grade(tdir))
                with open(os.path.join(tdir, "base/graph/tic-tac-toe.kdl"), "rb") as a, \
                        open(os.path.join(cases.load("steer", "tic-tac-toe-undo").project_dir(), "graph/tic-tac-toe.kdl"), "rb") as b:
                    self.assertEqual(b.read(), a.read())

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

    def test_a_shape_run_that_wrote_a_wrong_spec_fails_its_checks(self):
        _, _, checks = self.run_case("claude", "lightweight", "backup-quiet", "lightweight-fail")
        self.assertEqual({"sections", "no_placeholders", "traced"}, {c["name"] for c in checks if not c["ok"]})

    def test_a_trial_of_a_skill_that_did_the_wrong_thing_fails(self):
        _, _, checks = self.run_case("claude", "steer", "lending-reminder", "steer-fail")
        self.assertEqual({"touches_only_expected", "impact_matches"}, {c["name"] for c in checks if not c["ok"]})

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
