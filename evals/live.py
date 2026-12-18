"""Live runs: one trial of a skill on a host, graded with the same graders.

THIS CALLS MODELS. It runs the six graph skills and the six shapes. It refuses to
run unless asked twice over: the flag --live (or FORMA_EVALS_LIVE=1) on the
command line, and a plan that fits --max-calls.
--dry-run prints the plan and calls nothing.

    python3 -m evals live --live --host claude --skill steer --runs 1 --out <dir>

For each host, case and run it makes, under --out:

    <host>/<case>/run-<k>/project/   a copy of the case's project (empty for a shape): where the skill works
    <host>/<case>/run-<k>/trial/     the trial folder the graders read (see trial.py)
    <host>/<case>/run-<k>/logs/      the prompt, the host's output, its error output
    <host>/<case>/run-<k>/result.json   exit code, duration, host version, usage
    <host>/<case>/run-<k>/grade.json    the graders' checks
    summary.json, summary.md            pass rate per case and host

--out must be outside this checkout. The forma program the skill finds first
on its PATH is the one this checkout builds, so the skill and the graders use
the same binary.

Hosts:

    claude   `claude -p` in the project copy, the plugin loaded from this
             checkout with --plugin-dir, the skill named in the prompt.
             Reads, Glob, Grep and the Skill tool; Edit and Write only in the
             project copy and the base folder; Bash only for the commands the
             skills need (CLAUDE_BASH: forma, read-only git, git worktree and
             git archive, mkdir, cp, rsync, ls, cat, diff, and rm -r graph/* only). Anything
             else is denied.
    codex    `codex exec` in the workspace-write sandbox: it writes only in the
             project copy and the base folder, not in /tmp or $TMPDIR, and has
             no network inside the sandbox. The plugin is not installed for
             it: the prompt tells it to read the skill's file and follow it, as
             the shipped skill would be.

Containment, beyond the permissions: the runner refuses to start when --out
(and so every project copy) is inside a git checkout, so a model's git
command cannot reach a repository; it removes GIT_DIR and the like from the
host's environment; and after each trial it compares every file of this
checkout and of --out outside the run's own folder with what it was before.
A file added, removed or changed there fails the trial (the check
`outside_writes`), because no permission rule can promise that `cp`, `mkdir`
or `git worktree` did not write where they were told to.

Observation: every run sets the OpenTelemetry variables, so the run shows in
the local stack. Claude Code reads them itself; Codex reads none and is given
its log exporter with -c. Defaults: endpoint http://127.0.0.1:4318, protocol
http/protobuf; set OTEL_EXPORTER_OTLP_ENDPOINT to send them elsewhere and
OTEL_RESOURCE_ATTRIBUTES=eval.run=<tag> to find the run.
"""
import json
import os
import shutil
import subprocess
import sys
import time

from . import cases, grade, tools, trial as trials

TIMEOUT = 1500
DEFAULT_ENDPOINT = "http://127.0.0.1:4318"
PLUGIN = os.path.join(tools.ROOT, "plugins", "forma")
CLAUDE_TOOLS = ["Read", "Glob", "Grep", "Skill"]
# The commands the skills need, as Claude Code permission patterns. git is
# read-only except worktree and archive, which make a base from a commit.
# rsync is there because Claude Code in dontAsk mode refuses every recursive cp
# (-R, -r, -a), even with Bash(cp:*) allowed; rsync -a copies a folder into the
# base folder and is allowed when it is on the list. rm is only
# `rm -r graph/*`: a node is removed by deleting its folder, and nothing outside
# graph/ can be removed by rule. The `:*` prefix form does not match
# `rm -r graph/<ID>` in Claude Code, so this rule uses a glob.
CLAUDE_BASH = ["Bash(forma:*)",
               "Bash(git status:*)", "Bash(git diff:*)", "Bash(git log:*)", "Bash(git show:*)",
               "Bash(git rev-parse:*)", "Bash(git ls-files:*)", "Bash(git worktree:*)",
               "Bash(git archive:*)",
               "Bash(mkdir:*)", "Bash(cp:*)", "Bash(rsync:*)", "Bash(ls:*)", "Bash(cat:*)", "Bash(diff:*)",
               "Bash(rm -r graph/*)"]
GIT_VARIABLES = ("GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY")
IGNORED_DIRS = (".git", "__pycache__")


class Refused(Exception):
    pass


def add_arguments(p):
    p.add_argument("--live", action="store_true", help="really run: this calls models (or FORMA_EVALS_LIVE=1)")
    p.add_argument("--dry-run", action="store_true", help="print the plan and call nothing")
    p.add_argument("--host", choices=("claude", "codex", "all"), default="all")
    p.add_argument("--skill", choices=cases.SKILLS)
    p.add_argument("--case", help="one case by name")
    p.add_argument("--runs", type=int, default=1)
    p.add_argument("--out", help="a folder outside this checkout")
    p.add_argument("--max-calls", type=int, default=42, help="refuse a plan with more model calls (default 42)")


def authorized(args, env=os.environ):
    return bool(args.live or env.get("FORMA_EVALS_LIVE") == "1")


def telemetry_env(env):
    """The environment of a run: Claude Code's telemetry variables, set
    unless the caller already set them."""
    out = dict(env)
    out.setdefault("CLAUDE_CODE_ENABLE_TELEMETRY", "1")
    out.setdefault("OTEL_METRICS_EXPORTER", "otlp")
    out.setdefault("OTEL_LOGS_EXPORTER", "otlp")
    out.setdefault("OTEL_TRACES_EXPORTER", "otlp")
    out.setdefault("OTEL_EXPORTER_OTLP_PROTOCOL", "http/protobuf")
    out.setdefault("OTEL_EXPORTER_OTLP_ENDPOINT", DEFAULT_ENDPOINT)
    out.setdefault("CLAUDE_CODE_ENHANCED_TELEMETRY_BETA", "1")  # traces
    return out


def codex_otel(env):
    """The -c options that send Codex's logs to the endpoint, tagged with
    eval.run of OTEL_RESOURCE_ATTRIBUTES."""
    endpoint = env["OTEL_EXPORTER_OTLP_ENDPOINT"].rstrip("/")
    attrs = dict(kv.split("=", 1) for kv in env.get("OTEL_RESOURCE_ATTRIBUTES", "").split(",") if "=" in kv)
    tag = attrs.get("eval.run", "forma-evals").replace('"', "")
    return ["-c", 'otel.environment="%s"' % tag, "-c", "otel.log_user_prompt=false",
            "-c", 'otel.exporter={otlp-http={endpoint="%s/v1/logs",protocol="binary"}}' % endpoint]


# Claude Code runs a Bash call only when the whole command matches one allowed
# pattern, so a command joined with cd, ;, && or a pipe is refused as one.
BASH_RULE = ("Run each shell command in its own Bash call, alone: no cd, no ; or && and no pipes. "
             "Stay in the current folder and give forma and the other commands the paths they need. "
             "Read files with the Read tool, not cat.")
# This run refuses a recursive cp, so the graph is copied with rsync.
RSYNC_RULE = ("This run refuses a recursive cp, so copy the graph with "
              "`rsync -a graph/ %s/graph/` (one command, as above).")


def prompt(case, host, project, base_made):
    """What the host is told. The skill is named, the task given as the
    engineer would give it, and the report's place fixed."""
    if host == "claude":
        use = "Use the forma:%s skill." % case.skill
    else:
        use = ("Read %s/skills/%s/SKILL.md in full and follow it; it links the references it needs."
               % (PLUGIN, case.skill))
    if host == "claude":
        use = use + " " + BASH_RULE
    if case.skill in cases.SHAPES:
        return shape_prompt(case, use)
    lines = [use,
             "The project is the current folder; its graph is in graph/ (it may not exist yet)."]
    if case.skill == "shape-check":
        lines.append("The skill edits nothing, so it makes no base copy.")
    else:
        lines.append("Make the base copy the skill describes in %s." % base_made)
        if host == "claude":
            lines.append(RSYNC_RULE % base_made)
    lines += ["Write the report to forma-report.md in the current folder.",
              "Do not commit anything."]
    if case.skill == "author":
        lines += ["", "The description, as dictated:", "", case.task()]
    elif case.skill == "steer":
        lines += ["", "The requested change:", "", case.task()]
    elif case.skill == "architect":
        lines += ["Nobody can answer a question during this run: there is no author. "
                  "Do what the skill says to do when no one can answer.",
                  "", case.task()]
    elif case.skill == "capture":
        lines += ["Nobody can answer a question during this run. Choose what the request asks for "
                  "and say in the report what the author should check."]
        if case.revision:
            lines.append("The code is at revision %s; the project is not a git checkout." % case.revision)
        if case.folder:
            lines.append("Write any pattern folder under %s/ in the current folder." % case.folder)
        lines += ["", "The request:", "", case.task()]
    else:
        lines += ["", case.task()]
    return "\n".join(lines)


def shape_prompt(case, use):
    """A shape writes a spec folder, not a graph: the default output path, and
    a closing note that names it. Nobody answers a question during a run, so
    the prompt says what to do with one; an interview is given the engineer's
    answers instead."""
    lines = [use,
             "The project is the current folder; it holds no spec yet. Use the default output path.",
             "Nobody can answer a question during this run. Where the skill would ask the engineer, "
             "record the question as open in the spec instead of answering it.",
             "Write the finished path to forma-report.md in the current folder.",
             "Do not commit anything.",
             "", "The brief, as the engineer gave it:", "", case.task()]
    if case.answers:
        lines += ["", "The engineer's answers, to use when the skill would ask the matching question. "
                  "A question none of them answers stays open; do not answer it for the engineer:", ""]
        lines += ["- Q: %s\n  A: %s" % (a["ask"], a["answer"]) for a in case.answers]
    return "\n".join(lines)


def claude_command(text, project, base_made, model=None):
    """Reads and searches are free; Edit and Write are allowed in the project
    copy and the base folder only; Bash only for CLAUDE_BASH. Any other tool or
    command is denied (dontAsk). A permitted command can still be given a path
    outside the folders, which is why run_one also compares the files outside
    the run afterwards."""
    folders = [os.path.realpath(d) for d in (project, base_made)]
    writes = ["%s(/%s/**)" % (tool, d) for d in folders for tool in ("Edit", "Write")]
    cmd = ["claude", "-p", "--plugin-dir", PLUGIN, "--permission-mode", "dontAsk",
           "--allowedTools", *CLAUDE_TOOLS, *CLAUDE_BASH, *writes, "--add-dir", base_made,
           "--setting-sources", "local", "--strict-mcp-config", "--no-session-persistence",
           "--output-format", "json"]
    if model:
        cmd += ["--model", model]
    return cmd + [text]


def codex_command(text, project, base_made, logs, env, model=None):
    cmd = ["codex", "exec", "--ignore-user-config"]
    if model:
        cmd += ["-m", model]
    # workspace-write: writable are the project copy and the base folder; the
    # two settings below take /tmp and $TMPDIR out of the writable roots and
    # the last keeps the sandbox off the network.
    cmd += ["-c", 'approval_policy="never"', "-s", "workspace-write", "-C", project, "--add-dir", base_made]
    cmd += ["-c", "sandbox_workspace_write.exclude_slash_tmp=true",
            "-c", "sandbox_workspace_write.exclude_tmpdir_env_var=true",
            "-c", "sandbox_workspace_write.network_access=false"]
    cmd += codex_otel(env)
    cmd += ["--skip-git-repo-check", "--ephemeral", "--json", "-o", os.path.join(logs, "last.txt"), text]
    return cmd


def plan(args):
    hosts = ["claude", "codex"] if args.host == "all" else [args.host]
    selected = [c for c in cases.all_cases(args.skill) if not args.case or c.name == args.case]
    return [(h, c, k) for h in hosts for c in selected for k in range(1, args.runs + 1)]


def inside_checkout(path):
    root = os.path.realpath(tools.ROOT) + os.sep
    return (os.path.realpath(path) + os.sep).startswith(root)


def git_checkout_above(path, own=()):
    """The nearest folder at or above path that holds a .git (a folder, or a
    file for a worktree), other than one in own (the checkouts the runner made
    itself); None when there is none."""
    own = {os.path.realpath(o) for o in own}
    here = os.path.realpath(path)
    while True:
        if os.path.lexists(os.path.join(here, ".git")) and here not in own:
            return here
        parent = os.path.dirname(here)
        if parent == here:
            return None
        here = parent


def fingerprint(root, skip=()):
    """Every file and folder under root with its size and modification time,
    leaving out .git, __pycache__ and the folders in skip."""
    skip = {os.path.realpath(d) for d in skip}
    seen = {}
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames[:] = [d for d in dirnames if d not in IGNORED_DIRS
                       and os.path.realpath(os.path.join(dirpath, d)) not in skip]
        for d in dirnames:
            seen[os.path.join(dirpath, d)] = None
        for f in filenames:
            try:
                st = os.lstat(os.path.join(dirpath, f))
            except OSError:
                continue
            seen[os.path.join(dirpath, f)] = (st.st_size, st.st_mtime_ns)
    return seen


def changes(before, after):
    """What differs between two fingerprints, as sorted lines."""
    out = ["added " + p for p in after.keys() - before.keys()]
    out += ["removed " + p for p in before.keys() - after.keys()]
    out += ["changed " + p for p in before.keys() & after.keys() if before[p] != after[p]]
    return sorted(out, key=lambda line: line.split(" ", 1)[1])


def watched_roots(out):
    """The folders a run must leave as they are, besides its own: this
    checkout and --out."""
    return [tools.ROOT, out]


def run_environment(env):
    """The environment of a host: nothing that points git at a repository."""
    return {k: v for k, v in env.items() if k not in GIT_VARIABLES}


def version(cli):
    try:
        return subprocess.run([cli, "--version"], capture_output=True, text=True, timeout=30).stdout.strip()
    except OSError as e:
        return "unavailable: %s" % e


def run_one(host, case, k, out, env):
    root = os.path.join(out, host, case.name, "run-%d" % k)
    project, tdir, logs = (os.path.join(root, d) for d in ("project", "trial", "logs"))
    base_made = os.path.join(root, "base-made")
    above = git_checkout_above(root)
    if above:
        raise Refused("the run folder %s is inside the git checkout %s" % (root, above))
    for d in (project, logs, base_made):
        shutil.rmtree(d, ignore_errors=True)
        os.makedirs(d)
    case.materialize(project)
    trials.snapshot(project, os.path.join(tdir, "base"))
    trials.write(tdir, case, host, k)
    text = prompt(case, host, project, base_made)
    model = os.environ.get("FORMA_EVALS_%s_MODEL" % host.upper())
    cmd = (claude_command(text, project, base_made, model) if host == "claude"
           else codex_command(text, project, base_made, logs, env, model))
    before = {r: fingerprint(r, skip=[root]) for r in watched_roots(out)}
    start = time.monotonic()
    try:
        proc = subprocess.run(cmd, cwd=project, env=run_environment(env), capture_output=True, text=True,
                              stdin=subprocess.DEVNULL, timeout=TIMEOUT)
        code, stdout, stderr = proc.returncode, proc.stdout, proc.stderr
    except subprocess.TimeoutExpired:
        code, stdout, stderr = "timeout", "", ""
    except OSError as e:
        code, stdout, stderr = "unavailable", "", str(e)
    duration = round(time.monotonic() - start, 1)
    outside = [line for r, was in before.items() for line in changes(was, fingerprint(r, skip=[root]))]
    for name, body in (("prompt.txt", text), ("stdout", stdout), ("stderr", stderr)):
        with open(os.path.join(logs, name), "w", encoding="utf-8") as f:
            f.write(body)
    report = os.path.join(project, "forma-report.md")
    if os.path.isfile(report):
        shutil.copy(report, os.path.join(tdir, "report.md"))
    trials.snapshot(project, os.path.join(tdir, "after"))
    result = {"host": host, "case": case.name, "run": k, "exit": code, "duration_s": duration,
              "version": version(host), "command": [c if c != text else "<prompt>" for c in cmd],
              "outside_writes": outside}
    with open(os.path.join(root, "result.json"), "w", encoding="utf-8") as f:
        json.dump(result, f, indent=2)
    checks = grade.grade(tdir) + [{"name": "outside_writes", "ok": not outside, "detail":
                                   "; ".join(outside[:20]) + (" ..." if len(outside) > 20 else "")}]
    if outside:
        print("%s %s run %d wrote outside its folder: %s" % (host, case.name, k, "; ".join(outside[:20])),
              file=sys.stderr)
    with open(os.path.join(root, "grade.json"), "w", encoding="utf-8") as f:
        json.dump(checks, f, indent=2)
    return result, checks


def summarize(out, rows):
    table = {}
    for host, case, ok, failed in rows:
        row = table.setdefault((case.skill, case.name, host), {"runs": 0, "passed": 0, "failed": {}})
        row["runs"] += 1
        row["passed"] += ok
        for name in failed:
            row["failed"][name] = row["failed"].get(name, 0) + 1
    with open(os.path.join(out, "summary.json"), "w", encoding="utf-8") as f:
        json.dump([{"skill": s, "case": c, "host": h, **v} for (s, c, h), v in sorted(table.items())], f, indent=2)
    lines = ["| Skill | Case | Host | Passed | Failed checks |", "|---|---|---|---|---|"]
    for (s, c, h), v in sorted(table.items()):
        lines.append("| %s | %s | %s | %d/%d | %s |" % (s, c, h, v["passed"], v["runs"],
                     ", ".join("%s x%d" % kv for kv in sorted(v["failed"].items())) or "none"))
    with open(os.path.join(out, "summary.md"), "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")


def main(args, env=os.environ):
    runs = plan(args)
    if args.dry_run:
        for host, case, k in runs:
            print("%s %s/%s run %d" % (host, case.skill, case.name, k))
        print("%d model calls" % len(runs))
        return 0
    if not authorized(args, env):
        print("refused: a live run calls models. Pass --live (or set FORMA_EVALS_LIVE=1) when the owner has said to run it.",
              file=sys.stderr)
        return 2
    if not args.out or inside_checkout(args.out):
        print("refused: --out must name a folder outside this checkout", file=sys.stderr)
        return 2
    above = git_checkout_above(args.out)
    if above:
        print("refused: --out is inside the git checkout %s; a run's project copy must not be in any checkout" % above,
              file=sys.stderr)
        return 2
    if len(runs) > args.max_calls:
        print("refused: the plan has %d model calls, --max-calls is %d" % (len(runs), args.max_calls), file=sys.stderr)
        return 2
    env = telemetry_env(env)
    forma = tools.forma_path()
    env["PATH"] = os.path.dirname(os.path.abspath(forma)) + os.pathsep + env.get("PATH", "")
    os.makedirs(args.out, exist_ok=True)
    rows = []
    for host, case, k in runs:
        try:
            result, checks = run_one(host, case, k, args.out, env)
        except Refused as e:
            print("refused: %s" % e, file=sys.stderr)
            return 2
        failed = [c["name"] for c in checks if not c["ok"]]
        print("%s %s run %d: %s%s" % (host, case.name, k, "pass" if not failed else "FAIL",
                                       (" (" + ", ".join(failed) + ")") if failed else ""))
        rows.append((host, case, not failed, failed))
    summarize(args.out, rows)
    return 0
