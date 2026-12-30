"""What the loops' evals and tests share: how to run Centurion with no model.

The only `claude` and `codex` a run can find are the stand-in it is given, and
Centurion's home is a temporary folder.
"""
import os
from pathlib import Path
import shutil
import subprocess
import sys

LOOPS = Path(__file__).resolve().parents[1]


def offline_env(tmp, fake):
    """An environment in which `fake` is the only `claude` and `codex`, and Centurion's home is under tmp."""
    tmp = Path(tmp)
    tools = tmp / "tools"
    tools.mkdir(exist_ok=True)
    for name, path in (("python3", sys.executable), ("git", shutil.which("git"))):
        if path and not (tools / name).exists():
            (tools / name).symlink_to(path)
    path = os.pathsep.join([str(tools), "/usr/bin", "/bin"])
    for vendor in ("claude", "codex"):
        if shutil.which(vendor, path=path):
            raise RuntimeError(f"a real {vendor} is on the PATH {path}")
    home = tmp / "home"
    home.mkdir(exist_ok=True)
    return {"PATH": path, "HOME": str(home), "TMPDIR": str(tmp), "CENTURION_HOME": str(home / "centurion"),
            "CENTURION_CLAUDE": str(fake), "CENTURION_CODEX": str(fake),
            "FORMA_PLANAR": "off", "PLANAR_HOME": str(home / "planar")}


def evaluate(centurion, tmp, fake, loop, *options, cwd=LOOPS):
    """`centurion eval` of one loop's evals, away from any daemon and from the user's Centurion."""
    return subprocess.run([centurion, "--daemon", "never", "--database", str(Path(tmp) / "unused.db"), "eval",
                           "--out", str(Path(tmp) / "out"), *options, f"./{loop}/..."],
                          cwd=cwd, env=offline_env(tmp, fake), capture_output=True, text=True, timeout=300)
