"""The grader of the intake loop. No model: it puts a reply through the forma
program, as the loop does, on copies of the case's graph, and reads what that
wrote.

grade(reply, case, answered) returns (checks, notes). A reply passes when every
check does. The checks:

    asks             a drop that goes against the graph gets the question the
                     case expects, about its lines, and no edit. Any other
                     drop, and this one once it is answered, gets edits
    proposed         forma propose --edits takes the reply
    only_a_proposal  until it is accepted, the graph has one proposal more, and
                     the drop is processed. Every other byte is as it was
    marked           each part of the change is inferred, or stated in words
                     that are in the lines it names
    unplaced         the drop lists the lines no stated part names, and the
                     lines the case has for nobody are among them
    lints            accepted, the graph has no lint error, and the nodes the
                     change does not list are as they were
    places           the change is about the systems the case expects, adds at
                     least the kinds it expects, removes the nodes it expects
                     and no other, and leaves no expected line out
    decided          each choice the drop makes is a decision, and no decision
                     comes from other lines
    left_open        each choice the drop leaves open is a question, and no
                     decision comes from its lines
    answers          the open questions the change settles are the case's

The checks after `proposed` are left out when that fails. None reads wording:
whether an intent is well put, or a part that is called inferred is a sensible
guess, is for the person at the gate.
"""
import json
import os
import shutil
import subprocess
import tempfile

from . import cases, tools
from .grade import check

BUNDLE = os.path.join(tools.ROOT, "loops", "intake", "draft", "testdata", "draft_eval")


def forma(project, *args, text=None):
    """(exit code, stdout, stderr) of forma in a project's folder."""
    ran = subprocess.run([tools.forma_path(), *args], cwd=project, input=text, capture_output=True, text=True)
    return ran.returncode, ran.stdout, ran.stderr


class Copy:
    """A copy of a case's project, to be changed and thrown away."""

    def __init__(self, case):
        self.case = case

    def __enter__(self):
        self.path = tempfile.mkdtemp(prefix="forma-intake-")
        self.case.materialize(self.path)
        return self.path

    def __exit__(self, *_):
        shutil.rmtree(self.path, ignore_errors=True)


def read(project, drop):
    """What the loop gives the model of a drop: `forma intake`."""
    code, out, err = forma(project, "intake", drop)
    if code:
        raise tools.FormaError(err.strip())
    return json.loads(out)


def change_of(reply):
    return {k: reply[k] for k in ("name", "text", "undo", "edits", "statements")}


def propose(project, given, reply):
    """(whether forma took the reply, its answer)."""
    change = {"graph": given["graph"], **change_of(reply)}
    code, out, err = forma(project, "propose", "--edits", "-", "--from", given["drop"]["id"], "--json", text=json.dumps(change))
    return code == 0, json.loads(out) if out.strip() else {"why": err.strip()}


def tree(project):
    out = {}
    for folder, _, files in os.walk(os.path.join(project, "graph")):
        for name in files:
            path = os.path.join(folder, name)
            with open(path, "rb") as f:
                out[os.path.relpath(path, os.path.join(project, "graph"))] = f.read()
    return out


def squeezed(text):
    return " ".join(text.split())


def overlap(item, span):
    return item["mark"] == "stated" and item["first"] <= span[1] and span[0] <= item["last"]


def spans(numbers):
    return sorted({n for s in numbers for n in range(s["first"], s["last"] + 1)})


def only_a_proposal(before, after, answer, drop):
    problems = ["changed: " + p for p in before if before[p] != after.get(p) and p != drop + "/node.json"]
    problems += ["added: " + p for p in after if p not in before and not p.startswith(answer["id"] + "/")]
    was, now = (json.loads(t[drop + "/node.json"]) for t in (before, after))
    now.pop("unplaced", None)
    if now != {**was, "status": "processed"}:
        problems.append("the drop is not as it was, but for its status and its unplaced lines")
    return problems


def marked(items, lines, reply):
    problems = []
    for item in items:
        name = "%s %s" % (item["name"], item["part"])
        if item["mark"] == "stated":
            if not item["words"].strip() or squeezed(item["words"]) not in squeezed(" ".join(lines[item["first"] - 1:item["last"]])):
                problems.append("%s is stated in words that lines %d to %d do not have" % (name, item["first"], item["last"]))
        elif item["mark"] != "inferred" or item.get("words"):
            problems.append("%s is marked %s and has words" % (name, item["mark"]))
    said = {(s["first"], s["last"], s["words"]) for s in reply["statements"]}
    shown = {(i["first"], i["last"], i["words"]) for i in items if i["mark"] == "stated"}
    if said != shown:
        problems.append("the stated parts are not those of the statements")
    return problems


def system_of(ident, nodes):
    while nodes.get(ident, {}).get("kind") not in ("system", "product", None):
        ident = nodes[ident].get("parent")
    return ident


def grade(reply, case, answered=False):
    checks, expect = [], case.expect

    def add(name, problems):
        checks.append(check(name, not problems, "; ".join(problems)))

    if not isinstance(reply, dict) or not all(isinstance(reply.get(k), list) for k in ("asks", "edits", "statements")):
        return [check("asks", False, "it is not a reply with asks, edits and statements")], []
    must_ask = expect.get("asks") if not answered else None
    asks = reply["asks"]
    if must_ask:
        first, last = must_ask["lines"]
        right = [a for a in asks if a["id"] == must_ask["id"] and a["first"] <= last and first <= a["last"] and a["question"].strip()]
        add("asks", (["no %s about lines %d to %d" % (must_ask["id"], first, last)] if not right else [])
            + (["it edits before it is answered"] if reply["edits"] or reply["statements"] else []))
        return checks, []
    add("asks", ["it asks what the drop and the graph say"] if asks else [])

    with Copy(case) as project:
        given = read(project, case.data["drop"])
        lines = [each["text"] for each in given["drop"]["lines"]]
        drop = given["drop"]["id"]
        before, was = tree(project), tools.manifests(project)
        ok, answer = propose(project, given, reply)
        add("proposed", [] if ok else [answer.get("why", "forma refused it")])
        if not ok:
            return checks, []
        items = answer["report"]["items"]
        add("only_a_proposal", only_a_proposal(before, tree(project), answer, drop))
        add("marked", marked(items, lines, reply))

        listed = spans(tools.manifests(project)[drop].get("unplaced", []))
        used = spans([i for i in items if i["mark"] == "stated"])
        blank = [n for n, line in enumerate(lines, 1) if not line.strip()]
        add("unplaced", ["line %d is used by nothing and is not listed" % n for n in range(1, len(lines) + 1)
                         if n not in used + blank + listed]
            + ["line %d is listed and a part is stated in it" % n for n in listed if n in used]
            + ["line %d is for nobody and is used" % n for n in expect["unplaced"] if n in used])

        code, _, err = forma(project, "record", answer["id"], "accepted")
        errors, _, text = tools.lint(project)
        touched = {i["node"] for i in items}
        after = tree(project)
        add("lints", ([err.strip()] if code else []) + ([text] if errors else [])
            + ["changed and not listed: " + p for p in before if before[p] != after.get(p)
               and p.split("/")[0] not in touched | {drop}]
            + ["added and not listed: " + p for p in after if p not in before
               and p.split("/")[0] not in touched | {answer["id"]}])
        now = {**was, **tools.manifests(project)}

    whole = {(i["node"], i["does"]): i for i in items if i["part"] == "node"}
    added = [n for n, does in whole if does == "add"]
    removed = {i["name"] for (_, does), i in whole.items() if does == "remove"}
    systems = {now[s]["name"] for s in (system_of(n, now) for n in touched) if s}
    kinds = [now[n]["kind"] for n in added if n in now]
    add("places", ["nothing for the system " + s for s in expect["systems"] if s not in systems]
        + ["it adds %d of kind %s, and %d is the least" % (kinds.count(k), k, n) for k, n in expect["adds"].items() if kinds.count(k) < n]
        + ["%s is %s" % (n, "removed" if n in removed else "not removed") for n in sorted(removed ^ set(expect.get("removes", [])))]
        + ["line %d is not used" % n for n in expect["placed"] if n not in used])

    def of(kind):
        return {n for n in added if now.get(n, {}).get("kind") == kind}

    def stated(nodes, span, *parts):
        return any(overlap(i, span) for i in items if i["node"] in nodes and (not parts or i["part"] in parts))

    choices = expect.get("decided", [])
    add("decided", ["no decision comes from lines %d to %d" % tuple(s) for s in choices if not stated(of("decision"), s, "node")]
        + ["%s is decided and the drop does not decide it" % now[n]["name"] for n in sorted(of("decision"))
           if not any(stated({n}, s, "node") for s in choices)])
    add("left_open", ["no question comes from lines %d to %d" % tuple(s) for s in expect.get("left_open", []) if not stated(of("question"), s)]
        + ["a decision comes from lines %d to %d, which leave it open" % tuple(s) for s in expect.get("left_open", [])
           if stated(of("decision"), s)])
    settles = answer["report"].get("answers", [])
    add("answers", ["%s is not the question it settles" % n for n in sorted(set(settles) ^ set(expect.get("answers", [])))])

    count = sum(i["mark"] == "stated" for i in items)
    return checks, ["parts: %d stated in the drop, %d inferred" % (count, len(items) - count)]


def recorded():
    """The replies of the draft eval's recordings, as (case, answered, reply, refused): `refused` says that the loop
    could not use the reply and asked again."""
    by_drop = {c.data["drop"]: c for c in cases.all_cases("intake")}
    turns = []
    with open(os.path.join(BUNDLE, "recordings.jsonl"), encoding="utf-8") as f:
        for line in f:
            turn = json.loads(line)
            *_, said, task = turn["input"]["messages"][0]["content"]
            turns.append((task["text"], "An earlier reply could not be used" in said["text"], turn["result"]["structured"]))
    repaired = {task for task, again, _ in turns if again}
    for text, again, reply in turns:
        task = json.loads(text)
        yield by_drop[task["drop"]["name"]], bool(task["answers"]), reply, not again and text in repaired


def grade_file(path, case, answered=False):
    try:
        with open(path, encoding="utf-8") as f:
            reply = json.load(f)
    except ValueError as e:
        return [check("reply", False, "%s does not parse: %s" % (path, e))], []
    return grade(reply, case, answered)
