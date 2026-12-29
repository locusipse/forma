#!/usr/bin/env python3
"""Install a loop into Centurion for one project.

A bundle's grants name absolute paths: the project whose graph the loop reads,
the forma program it runs and this checkout, whose plugin files it follows.
The bundles in this folder hold placeholders. This script fills them in, in a
temporary copy, installs the copies and prints how to start the loop. Its last
line is the bundle to start. It starts no run and calls no model.

    python3 loops/install.py [--loop queue|intake] --project DIR [--forma BIN] [--centurion BIN] [--database FILE]
"""

import argparse
import json
import os
from pathlib import Path
import shlex
import shutil
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parents[1]
LOOPS = Path(__file__).resolve().parent
# A conductor pins the versions of the bundles it starts, so it is installed last.
BUNDLES = {"queue": ("brief", "group", "queue"), "intake": ("draft", "intake")}


def program(given, name):
    found = given or shutil.which(name)
    if not found or not os.access(found, os.X_OK):
        sys.exit(f"install: no {name} program: give its path with --{name}")
    return Path(found).resolve()


def fill(value, paths):
    if isinstance(value, dict):
        return {key: fill(item, paths) for key, item in value.items()}
    if isinstance(value, list):
        return [fill(item, paths) for item in value]
    return paths.get(value, value) if isinstance(value, str) else value


def main():
    parser = argparse.ArgumentParser(description="Install a loop into Centurion for one project.")
    parser.add_argument("--loop", choices=sorted(BUNDLES), default="queue", help="the loop to install (default: queue)")
    parser.add_argument("--project", required=True, help="the folder that holds graph/")
    parser.add_argument("--forma", help="the forma program (default: the one on the PATH)")
    parser.add_argument("--centurion", help="the centurion program (default: the one on the PATH)")
    parser.add_argument("--database", help="Centurion's database file (default: Centurion's own)")
    parser.add_argument("--daemon", choices=("never", "join", "auto"), help="passed to centurion")
    args = parser.parse_args()

    project = Path(args.project).resolve()
    if not (project / "graph").is_dir():
        sys.exit(f"install: {project} has no graph/ folder")
    if not (ROOT / ".git").exists():
        sys.exit(f"install: {ROOT} is not a git checkout, and Centurion reads the plugin's files only from one")
    forma = program(args.forma, "forma")
    if forma.name != "forma":
        sys.exit(f"install: the loop runs a program named forma, not {forma.name}")
    centurion = [str(program(args.centurion, "centurion"))]
    if args.database:
        centurion += ["--database", str(Path(args.database).resolve())]
    if args.daemon:
        centurion += ["--daemon", args.daemon]

    # A Centurion without this command answers with the help of `workflow`, and takes no manifest of the loops' form.
    known = subprocess.run([*centurion, "workflow", "convert", "--help"], capture_output=True, text=True)
    if "workflow convert" not in known.stdout:
        sys.exit(f"install: {centurion[0]} is older than the loops: they need one that has `centurion workflow convert`")

    paths = {
        "/REPLACE/WITH/PROJECT": str(project),
        "/REPLACE/WITH/FORMA/PROGRAM": str(forma),
        "/REPLACE/WITH/FORMA/CHECKOUT": str(ROOT),
    }
    with tempfile.TemporaryDirectory(prefix="forma-loops-") as scratch:
        for name in BUNDLES[args.loop]:
            manifest = json.loads((LOOPS / args.loop / name / "bundle.json").read_text())
            copy = Path(scratch) / name
            copy.mkdir()
            shutil.copy(LOOPS / args.loop / name / manifest["entry"], copy)
            (copy / "bundle.json").write_text(json.dumps(fill(manifest, paths), indent=2) + "\n")
            ran = subprocess.run([*centurion, "bundle", "install", str(copy)], capture_output=True, text=True)
            if ran.returncode:
                said = ran.stderr or ran.stdout
                if "cannot be redefined" in said:
                    said += "This database holds the loop for other paths or from another checkout: give --database another file."
                sys.exit(f"install: centurion refused {manifest['name']}:\n{said}")
    bundle = f"{manifest['name']}@{manifest['version']}"
    print("Start the loop, which calls a model, with:")
    start = shlex.join([*centurion, "delivery", "start", bundle])
    if args.loop == "intake":
        # A step has an empty home: what it needs of the person's git settings is read when they start the run.
        start += ' --input "$(%s)"' % shlex.join([str(forma), "intake", "--start-input", str(project)])
    print("  " + start + " --wait")
    print(bundle)


if __name__ == "__main__":
    main()
