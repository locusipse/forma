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

# What runs forma for a test or an eval asks no Planar and reads no home of the
# person's: importing this replaces what their environment names. A caller that
# wants a home or a Planar of its own sets it after.
_home = tempfile.TemporaryDirectory(prefix="forma-evals-home-")
for _name, _folder in (("FORMA_HOME", "forma"), ("PLANAR_HOME", "planar"), ("CENTURION_HOME", "centurion")):
    os.environ[_name] = os.path.join(_home.name, _folder)
os.environ.pop("CENTURION_DATABASE", None)
os.environ["FORMA_PLANAR"] = "off"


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


def skill_file(*named):
    """{"content", "sha256"} of a skill's file, as a workflow reads it with `forma skill show`."""
    code, out, err = run(["skill", "show", "--json", *named])
    if code:
        raise FormaError(err.strip())
    return json.loads(out)


def _copy(project):
    """A copy of the project's graph folder, without any .forma/."""
    tmp = tempfile.mkdtemp(prefix="forma-evals-")
    shutil.copytree(os.path.join(project, "graph"), os.path.join(tmp, "graph"))
    return tmp


def has_graph(project):
    """Whether the project has a graph: a folder of graph/ holds the product
    node."""
    return any(m.get("kind") == "product" for m in manifests(project).values())


def lint(project):
    """(errors, warnings, text) of `forma lint`. A folder with no graph has
    one error."""
    if os.path.isdir(os.path.join(project, "graph")):
        tmp = _copy(project)
        try:
            code, out, err = run(["lint", tmp])
        finally:
            shutil.rmtree(tmp, ignore_errors=True)
    else:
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


def shape(project):
    """The rows of `forma query shape`: code, file, line, col, message."""
    return _query(project, "shape")["shape"]


def nodes(project):
    """Every node as {id, kind, name}."""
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


def manifest(project, ident):
    """The manifest (graph/<ID>/node.json) of the node with this ID, as a
    dict, or None when the graph has no such folder."""
    path = os.path.join(project, "graph", ident, "node.json")
    if not os.path.isfile(path):
        return None
    with open(path, encoding="utf-8") as f:
        return json.load(f)


def manifests(project):
    """Every manifest of the project's graph/, by folder name. Names that
    start with a dot and folders with no node.json are not nodes."""
    out = {}
    graph = os.path.join(project, "graph")
    if not os.path.isdir(graph):
        return out
    for name in sorted(os.listdir(graph)):
        if name.startswith("."):
            continue
        data = manifest(project, name)
        if data is not None:
            out[name] = data
    return out


def listed_files(project, ident):
    """The text of each file the node's manifest lists, by listed path."""
    out = {}
    data = manifest(project, ident) or {}
    for entry in data.get("files", []):
        path = os.path.join(project, "graph", ident, entry["path"])
        if os.path.isfile(path):
            with open(path, encoding="utf-8") as f:
                out[entry["path"]] = f.read()
    return out
