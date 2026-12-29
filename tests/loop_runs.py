"""What the tests of the loops share: a Centurion with no model, a loop
installed for a copy of a project, and a suite that runs such tests beside each
other, since each has a folder, a home and a database of its own.

No model is called. The only `claude` and `codex` a run can find are the loop's
stand-in. Every database and folder is temporary, and Centurion is always run
with `--daemon never`.
"""
from concurrent.futures import ThreadPoolExecutor
import functools
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
LOOPS = ROOT / "loops"
SKILLS = ROOT / "plugins/forma/skills"
sys.path[:0] = [str(ROOT), str(LOOPS / "testdata")]

from evals import tools  # noqa: E402
import offline  # noqa: E402


def record_of(loop):
    """The module of a loop's record.py."""
    spec = importlib.util.spec_from_file_location("record_" + loop, LOOPS / loop / "testdata/record.py")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


class Later(unittest.TestResult):
    """Keeps what a test reports, to report it to another result."""

    def __init__(self):
        super().__init__()
        self.calls = []

    def replay(self, result):
        for name, args in self.calls:
            getattr(result, name)(*args)


def keep(name):
    def method(self, *args):
        self.calls.append((name, args))
    return method


for each in ("startTest", "stopTest", "addSuccess", "addFailure", "addError", "addSkip", "addSubTest", "addExpectedFailure",
             "addUnexpectedSuccess"):
    setattr(Later, each, keep(each))


class Beside(unittest.TestSuite):
    """Runs its tests beside each other and reports them in order. They may have no fixture of a class or a module."""

    def run(self, result, debug=False):
        def one(test):
            later = Later()
            test.run(later)
            return later
        if centurion()[0]:
            tools.forma_path()  # built once, before the tests ask for it
        with ThreadPoolExecutor(max(1, min(6, (os.cpu_count() or 2) // 2))) as pool:
            for later in pool.map(one, self):
                later.replay(result)
        return result


def beside(suite):
    """The suite of a module with the tests that need Centurion beside each other. A test named on the command line runs
    alone."""
    apart, together = unittest.TestSuite(), Beside()

    def sort(tests):
        for test in tests:
            if isinstance(test, unittest.TestSuite):
                sort(test)
            else:
                (together if isinstance(test, WithCenturion) else apart).addTest(test)
    sort(suite)
    return unittest.TestSuite([apart, together])


@functools.lru_cache(maxsize=None)
def centurion():
    """(program, None), or (None, why these tests cannot run)."""
    program = os.environ.get("CENTURION") or shutil.which("centurion")
    if not program:
        return None, "no Centurion: set CENTURION to its program, or put centurion on the PATH"
    if not shutil.which(program):
        return None, "CENTURION names no program: " + program
    with tempfile.TemporaryDirectory(prefix="forma-loops-") as tmp:
        def help_of(*command):
            return subprocess.run([program, *command, "--help"], env=offline.offline_env(tmp, os.devnull), capture_output=True,
                                  text=True, timeout=60)
        ran, convert = help_of("eval"), help_of("workflow", "convert")
    if ran.returncode or "--live" not in ran.stdout:
        return None, "the Centurion at %s has no `eval` command" % program
    # One that lacks the command answers with the help of the group, and succeeds.
    if convert.returncode or "workflow convert" not in convert.stdout + convert.stderr:
        return None, "the Centurion at %s is older than the workflows: it has no `workflow convert` command" % program
    if not (ROOT / ".git").exists():
        return None, "Centurion reads the plugin's files only from a git checkout, and this is none"
    return str(Path(shutil.which(program)).resolve()), None


class WithCenturion(unittest.TestCase):
    record = None  # the module of the loop's record.py: where its stand-in is

    def setUp(self):
        self.program, missing = centurion()
        if missing:
            self.skipTest(missing)
        # Resolved, because a grant's worktree must not go through a link, and macOS's temporary folder does.
        self.tmp = Path(tempfile.mkdtemp(prefix="forma-loops-")).resolve()
        self.addCleanup(shutil.rmtree, self.tmp, ignore_errors=True)

    def stand_in(self, change=None, afterwards=""):
        """A copy of the stand-in whose saved replies `change` has edited, and which ends with some Python of its own."""
        folder = self.tmp / "stand-in"
        folder.mkdir(exist_ok=True)
        saved = json.loads((self.record.HERE / "replies.json").read_text(encoding="utf-8"))
        if change:
            change(saved)
        (folder / "replies.json").write_text(json.dumps(saved), encoding="utf-8")
        # Each prompt is kept, so a test can tell what a turn was asked and why it was asked again.
        reads = "    prompt = sys.stdin.read()\n"
        text = self.record.FAKE.read_text(encoding="utf-8")
        self.assertEqual(1, text.count(reads))
        text = text.replace(reads, reads + "    with open(HERE + '/prompts.jsonl', 'a') as f:\n"
                                           "        f.write(json.dumps(prompt) + '\\n')\n")
        (folder / "prompts.jsonl").unlink(missing_ok=True)
        ending = "    sys.exit(main())\n"
        self.assertTrue(text.endswith(ending))
        path = folder / "claude"
        path.write_text(text[:-len(ending)] + "    code = main()\n" + afterwards + "    sys.exit(code)\n", encoding="utf-8")
        path.chmod(0o755)
        return path

    def checkout(self):
        """A git checkout with the plugin's files and the loops, for a test that changes them."""
        root = self.tmp / "checkout"
        for folder in ("plugins", "loops"):
            shutil.copytree(ROOT / folder, root / folder, ignore=shutil.ignore_patterns("__pycache__"))
        subprocess.run(["git", "init", "-q", str(root)], check=True, env=offline.offline_env(self.tmp, self.record.FAKE))
        return root


# What a test writes in the person's git configuration, and reads back from a commit.
PERSON = "Ada Person <ada@example.test>"


def as_a_person(env):
    """The environment of a person whose identity is only in their git configuration, with a global ignore file."""
    for name in ("GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "GIT_CONFIG_GLOBAL",
                 "GIT_CONFIG_NOSYSTEM"):
        env.pop(name, None)
    home = Path(env["HOME"])
    (home / "ignored").write_text("*.local\n", encoding="utf-8")
    name, email = PERSON.rstrip(">").split(" <")
    (home / ".gitconfig").write_text("[user]\n\tname = %s\n\temail = %s\n[core]\n\texcludesFile = ~/ignored\n" % (name, email),
                                     encoding="utf-8")


def tree(project):
    """Every file of the project's graph with its bytes."""
    return {p.relative_to(project).as_posix(): p.read_bytes() for p in (project / "graph").rglob("*") if p.is_file()}


class Runs(WithCenturion):
    """Whole runs of a loop on a copy of a project, answered by the stand-in."""
    loop = bundle = None  # the folder in loops/, and the bundle to start
    input = None  # the run's input, as JSON

    def install(self, source, root=ROOT, wrapper=None):
        """Install the loops of a checkout for a copy of a project. A wrapper is a script that runs in forma's place and
        is given the program as FORMA."""
        self.project = self.tmp / "project"
        shutil.copytree(source / "graph", self.project / "graph")
        self.before = tree(self.project)
        self.env = offline.offline_env(self.tmp, self.record.FAKE)
        self.database = self.tmp / "loop.db"
        forma = Path(shutil.copy(tools.forma_path(), self.tmp / "forma"))
        if wrapper:
            (self.tmp / "wrapper").mkdir()
            real, forma = forma, self.tmp / "wrapper/forma"
            forma.write_text("#!/bin/sh\nFORMA='%s'\n%s" % (real, wrapper), encoding="utf-8")
            forma.chmod(0o755)
        self.register(forma, root)

    def register(self, forma, root=ROOT):
        """Put the loops of a checkout into the run's database, for the project and a forma program."""
        ran = subprocess.run([sys.executable, str(root / "loops/install.py"), "--loop", self.loop, "--project", str(self.project),
                              "--forma", str(forma), "--centurion", self.program, "--database", str(self.database),
                              "--daemon", "never"], env=self.env, capture_output=True, text=True, timeout=120)
        self.assertEqual(0, ran.returncode, ran.stdout + ran.stderr)
        self.assertEqual(self.bundle, ran.stdout.splitlines()[-1])
        self.forma, self.printed = forma, ran.stdout

    def centurion(self, *args):
        return subprocess.run([self.program, "--database", str(self.database), "--daemon", "never", "--json", *args],
                              env=self.env, cwd=self.tmp, capture_output=True, text=True, timeout=120)

    def go_on(self, key="run"):
        """Start the run, or go on with it, until it waits at a gate or ends, and return it as Centurion shows it."""
        given = ["--input", self.input] if self.input else []
        ran = self.centurion("delivery", "start", self.bundle, *given, "--key", key, "--wait", "--local", "--timeout", "60")
        self.assertTrue(ran.stdout, ran.stderr)
        return json.loads(ran.stdout)

    def result(self):
        run = self.go_on()
        self.assertEqual("completed", run["status"], run)
        return run["result"]

    def manifest(self, ident):
        return json.loads((self.project / "graph" / ident / "node.json").read_text(encoding="utf-8"))

    def changed_nodes(self):
        now = tree(self.project)
        return {path.split("/")[1] for path in set(self.before) | set(now) if self.before.get(path) != now.get(path)}

    def prompts(self):
        return [json.loads(line) for line in (self.tmp / "stand-in/prompts.jsonl").read_text(encoding="utf-8").splitlines()]

    @staticmethod
    def task_of(prompt):
        return json.loads(prompt[prompt.index('{"'):prompt.rindex("}") + 1])
