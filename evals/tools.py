"""The forma program, as the graders and the live runner use it.

`forma_path()` is the binary: $FORMA when set, else one built from this
checkout (offline, the modules are vendored), else the one on PATH. Every
helper reads a project folder (the folder that holds graph/) and leaves it
as it was: commands that keep a view in .forma/ run in a copy.
"""
import atexit
import json
import os
import shutil
import subprocess
import tempfile

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
_built = None


class FormaError(Exception):
    """forma refused or failed; the message is its error output."""


def forma_path():
    global _built
    if os.environ.get("FORMA"):
        return os.environ["FORMA"]
    if _built is None:
        if shutil.which("go"):
            out = tempfile.mkdtemp(prefix="forma-evals-bin-")
            atexit.register(shutil.rmtree, out, ignore_errors=True)
            target = os.path.join(out, "forma")
            proc = subprocess.run(["go", "build", "-o", target, "./cmd/forma"], cwd=ROOT,
                                  capture_output=True, text=True)
            if proc.returncode != 0:
                raise FormaError("go build failed: " + proc.stderr.strip())
            _built = target
        else:
            _built = shutil.which("forma")
        if _built is None:
            raise FormaError("no forma program: set FORMA, install go, or put forma on PATH")
    return _built


def run(args, cwd=None):
    """Run forma; return (exit code, stdout, stderr)."""
    proc = subprocess.run([forma_path(), *args], cwd=cwd, capture_output=True, text=True)
    return proc.returncode, proc.stdout, proc.stderr


def _copy(project):
    """A copy of the project's graph folder, without any .forma/."""
    tmp = tempfile.mkdtemp(prefix="forma-evals-")
    shutil.copytree(os.path.join(project, "graph"), os.path.join(tmp, "graph"))
    return tmp


def has_graph(project):
    return os.path.isfile(os.path.join(project, "graph", "atlas.kdl"))


def lint(project):
    """(errors, warnings, text) of `forma lint`. A folder with no graph has
    one error."""
    code, out, err = run(["lint", project])
    text = (out + err).strip()
    last = text.splitlines()[-1] if text else ""
    parts = last.replace(",", "").split()
    if code in (0, 1) and len(parts) >= 4 and parts[1] == "errors":
        return int(parts[0]), int(parts[2]), text
    return 1, 0, text


def _query(project, *args):
    tmp = _copy(project)
    try:
        code, out, err = run(["query", ".", *args], cwd=tmp)
    finally:
        shutil.rmtree(tmp, ignore_errors=True)
    if code != 0:
        raise FormaError("forma query %s: %s" % (" ".join(args), err.strip()))
    return json.loads(out)


def gaps(project):
    """The rows of `forma query gaps`: code, file, line, col, message."""
    return _query(project, "gaps")["gaps"]


def nodes(project):
    """Every node as {id, kind, name}, in file order."""
    return [{k: n[k] for k in ("id", "kind", "name")} for n in _query(project, "status")["nodes"]]


def node(project, ref):
    return _query(project, "node", ref)


def evals(project, ref):
    return _query(project, "evals", ref)["evals"]


def impact(project, base):
    """`forma impact --json` of project against base, as a dict. Raises
    FormaError when either graph has lint errors or none exists."""
    code, out, err = run(["impact", "--json", project, base])
    if code != 0:
        raise FormaError("forma impact: " + err.strip())
    return json.loads(out)
