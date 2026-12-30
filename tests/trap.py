"""Runs a command with a trap for the person's home: `python3 tests/trap.py COMMAND...`.

HOME is a new folder whose Forma home holds the record of a change that was
cut short, which every forma command that opens that home removes. The command
fails the run when it left the homes of the trap other than it found them.
"""

import hashlib
import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path

HOMES = (".forma", ".planar", ".centurion")


def plant(home):
    """A home in which any use of Forma shows."""
    folder = home / "left"
    folder.mkdir()
    changes = home / ".forma" / "changes"
    changes.mkdir(parents=True)
    name = hashlib.sha256(str(folder.resolve()).encode()).hexdigest()[:16]
    (changes / (name + ".json")).write_text(json.dumps({"folder": str(folder.resolve())}), encoding="utf-8")


def held(home):
    """What the homes of the trap hold."""
    found = {}
    for name in HOMES:
        root = home / name
        for path in [root, *root.rglob("*")]:
            if path.exists():
                found[str(path.relative_to(home))] = path.read_bytes() if path.is_file() else None
    return found


def environment(home):
    """The command's environment: the trap for a home, and Go's own folders as they were."""
    env = dict(os.environ, HOME=str(home))
    for name in ("FORMA_HOME", "PLANAR_HOME", "CENTURION_HOME", "CENTURION_DATABASE"):
        env.pop(name, None)
    names = ("GOCACHE", "GOPATH", "GOMODCACHE", "GOENV")
    said = subprocess.run(["go", "env", *names], check=True, capture_output=True, text=True).stdout.splitlines()
    env.update(zip(names, said))
    return env


def main(command):
    if not command:
        sys.exit(__doc__)
    with tempfile.TemporaryDirectory(prefix="forma-trap-", ignore_cleanup_errors=True) as tmp:
        home = Path(tmp).resolve()
        plant(home)
        before = held(home)
        status = subprocess.run(command, env=environment(home)).returncode
        after = held(home)
    changed = sorted(k for k in before.keys() | after.keys() if before.get(k, 0) != after.get(k, 0))
    if changed:
        print("trap: the home that stands for yours was changed: " + ", ".join(changed), file=sys.stderr)
        return status or 1
    return status


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
