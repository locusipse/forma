"""The grader of the queue loop. No model and no forma program: it reads the
case's manifests, its key and the JSON a run of the loop completed with.

grade(result, case) returns (checks, notes). A result passes when every check
does; the notes are information. The checks:

    well_formed     each field is of the type the loop gives it; what is not
                    is left out of the checks below
    briefs          a brief that is not empty for each record the run took, and
                    none extra. The run took all but those it lists as waiting
                    or oversized
    grouped_once    each of them is in exactly one group, and nothing else is
    group_sizes     each group has 1 to 12 records
    recommended     each group has a title and a recommendation
    undo            each group states the cost of its most expensive record
    choices         each choice is one of its record's options, word for word
    choices_kept    each choice in a group is the one its record's brief has
    settled         every record is in exactly one of moved, left, changed,
                    failed, waiting and oversized; a moved, changed or failed one is of an
                    approved group, and moved with its group's choice; a left
                    one is of a group that was not approved
    follows         each decision a brief says it follows applies to its record
    answers         of the grouped records the key answers, the share whose
                    choice is the key's, at least expect.min_answers. Every
                    case has that field. Where it is null there is no limit,
                    and the share is a note
    approvals       the groups, each of which costs a person one approval, as a
                    share of the grouped records, at most expect.max_approvals.
                    Left out for a case that sets no such limit

A key holds groups of questions, or a list of `questions` that each name the
decisions their answer `follows`. The notes compare the grouping with the
first kind, and what was followed with the second. They fail nothing: records
can be grouped well in more than one way, and a right choice can name one
decision too many.
No check reads a recommendation, so a group that only a broad theme holds together passes when its choices are right.
"""
import collections
import itertools
import json
import os

from . import tools
from .grade import check

MAX_GROUP = 12
# The lists of a result: of objects, with the strings each must have, and of IDs.
NEED = {"briefs": ("id", "brief", "choice"), "groups": ("title", "recommendation", "undo"),
        "moved": ("id", "status", "choice"), "failed": ("id",)}
OBJECTS = tuple(NEED)
IDS = ("left", "changed", "waiting", "oversized")
UNDO = ("unstated", "cheap", "costly", "one-way")


def records(case):
    """The case's records, by ID: name, options and undo."""
    return {ident: m for ident, m in tools.manifests(case.project_dir()).items()
            if m["kind"] == "question" and m["status"] == "open"}


def key(case):
    with open(os.path.join(case.path, case.data["key"]), encoding="utf-8") as f:
        return json.load(f)


def keyed(wanted):
    """The questions a key answers, in either form of a key."""
    return wanted["questions"] if "questions" in wanted else [q for g in wanted["groups"] for q in g["questions"]]


def by_name(case, *kinds):
    """The IDs of the nodes of these kinds, by the name a key gives them: the
    node's own, with its parent's before it where two nodes share one."""
    nodes = tools.manifests(case.project_dir())
    found = {i: m for i, m in nodes.items() if m["kind"] in kinds}
    count = collections.Counter(m["name"] for m in found.values())
    return {m["name"] if count[m["name"]] == 1 else "%s.%s" % (nodes[m["parent"]]["name"], m["name"]): i
            for i, m in found.items()}


def applying(case):
    """The IDs of the decisions that apply to each record: accepted, not
    parked, and about a node the record is about or one that node is under."""
    nodes = tools.manifests(case.project_dir())

    def line(ident):
        while ident:
            yield ident
            ident = nodes[ident].get("parent")

    binding = {i: set(m["about"]) for i, m in nodes.items() if m["kind"] == "decision" and m["status"] == "accepted"
               and not any(nodes[n].get("status") == "parked" for n in line(i))}
    return {r: {d for d, about in binding.items() if about & {n for a in m["about"] for n in line(a)}}
            for r, m in records(case).items()}


def pairs(groups):
    """Every unordered pair of members that share a group."""
    return {frozenset(p) for g in groups for p in itertools.combinations(sorted(set(g)), 2)}


def agreement(groups, wanted):
    """Pairwise (precision, recall) of a grouping against the wanted one. A
    grouping that joins nothing has joined nothing wrongly."""
    have, want = pairs(groups), pairs(wanted)
    both = len(have & want)
    return (both / len(have) if have else 1.0), (both / len(want) if want else 1.0)


def well_formed(result):
    """(the result with only what has the right type, what had not)."""
    if not isinstance(result, dict):
        return {f: [] for f in OBJECTS + IDS}, ["the result is not an object"]
    problems = []

    def of(value, field, kind, need=()):
        items = value.get(field)
        if not isinstance(items, list):
            problems.append("%s is not a list" % field)
            return []
        good = [x for x in items if isinstance(x, kind) and all(isinstance(x.get(n), str) for n in need)]
        if len(good) != len(items):
            problems.append("%s has %d entries of the wrong form" % (field, len(items) - len(good)))
        return good

    clean = {f: of(result, f, dict, NEED[f]) for f in OBJECTS}
    clean.update({f: of(result, f, str) for f in IDS})
    # A brief that follows no decision has no such field.
    clean["briefs"] = [{**b, "follows": of(b, "follows", str) if "follows" in b else []} for b in clean["briefs"]]
    clean["groups"] = [{**g, "records": of(g, "records", dict, ("id", "choice"))} for g in clean["groups"]]
    return clean, problems


def once(have, want, names):
    """What is wrong when the IDs in have are not those in want, each once."""
    out = ["%s %d times" % (names.get(i, i), have.count(i)) for i in dict.fromkeys(have) if have.count(i) > 1]
    out += ["not a record: %s" % i for i in dict.fromkeys(have) if i not in want]
    return out + ["missing: %s" % names[i] for i in want if i not in have]


def settled(result, groups, names):
    moved, failed = result["moved"], [f["id"] for f in result["failed"]]
    left, changed, waiting, oversized = (result[f] for f in IDS)
    problems = once([m["id"] for m in moved] + left + changed + failed + waiting + oversized, names, names)
    group_of = {r["id"]: (g, r) for g in groups for r in g["records"]}
    for m in moved:
        group, record = group_of.get(m["id"], ({}, {}))
        name = names.get(m["id"], m["id"])
        if group.get("approved") is not True:
            problems.append("%s moved and its group was not approved" % name)
        if m["choice"] != record.get("choice"):
            problems.append("%s moved with another choice than its group's" % name)
        if m["status"] != "answered":
            problems.append("%s moved to %s" % (name, m["status"]))
    for field, idents, want in (("left", left, False), ("changed", changed, True), ("failed", failed, True)):
        for ident in idents:
            approved = group_of.get(ident, ({}, {}))[0].get("approved")
            if approved is not want:
                problems.append("%s is in %s and its group's approved is %s" % (names.get(ident, ident), field, approved))
    return problems


def followed(briefs, chosen, answers, case):
    """The notes on a case whose key names decisions, as counts."""
    wanted, asked = key(case), records(case)
    questions, decisions = by_name(case, "question"), by_name(case, "decision")
    says = {b["id"]: set(b["follows"]) for b in briefs}
    want = {questions[q["name"]]: {decisions[d] for d in q["follows"]} for q in wanted["questions"]}
    same = sum(says.get(i) == d for i, d in want.items())
    # A pair is one question asked in two places, with another answer in each.
    twice = [(a, b) for a, b in itertools.combinations(answers, 2)
             if asked[a]["name"] == asked[b]["name"] and answers[a] != answers[b]]
    flipped = [p for p in twice if all(i in chosen for i in p) and chosen[p[0]] != chosen[p[1]]]
    right = sum(all(chosen[i] == answers[i] for i in p) for p in flipped)
    free = [questions[n] for n in wanted["undecided"]]
    return ["follows: %d of %d briefs name just the decisions the key does" % (same, len(want)),
            "pairs: %d of %d have two different answers, %d of them the key's" % (len(flipped), len(twice), right),
            "undecided: %d not counted, %d of them said to follow a decision" % (
                len(free), sum(bool(says.get(i)) for i in free))]


def grade(result, case):
    asked = records(case)
    wanted = key(case)
    ids = by_name(case, "question")
    # Whoever changes the rule runs a case with decisions without having read it, so its checks name no question.
    names = {i: i if "questions" in wanted else name for name, i in ids.items() if i in asked}
    result, malformed = well_formed(result)
    groups = result["groups"]
    members = [g["records"] for g in groups]
    checks = []

    def add(name, problems):
        checks.append(check(name, not problems, "; ".join(problems)))

    add("well_formed", malformed)
    taken = {i: name for i, name in names.items() if i not in result["waiting"] + result["oversized"]}
    briefs = result["briefs"]
    add("briefs", once([b["id"] for b in briefs], taken, names)
        + ["empty: %s" % b["id"] for b in briefs if not b["brief"].strip()])
    add("grouped_once", once([r["id"] for g in members for r in g], taken, names))
    add("group_sizes", ["%s has %d" % (g["title"], len(m)) for g, m in zip(groups, members)
                        if not 1 <= len(m) <= MAX_GROUP])
    add("recommended", ["group %d has no %s" % (n, field) for n, g in enumerate(groups, 1)
                        for field in ("title", "recommendation") if not g[field].strip()])
    wrong = []
    for g, m in zip(groups, members):
        worst = max((asked[r["id"]]["undo"] for r in m if r["id"] in asked), key=UNDO.index, default="unstated")
        if g["undo"] != worst:
            wrong.append("%s says %s, its records say %s" % (g["title"], g["undo"], worst))
    add("undo", wrong)
    add("choices", ["%s: %r" % (names[r["id"]], r["choice"]) for m in members for r in m
                    if r["id"] in asked and r["choice"] not in asked[r["id"]]["options"]])
    briefed = {b["id"]: b["choice"] for b in briefs}
    add("choices_kept", ["%s: %r, and its brief has %r" % (names.get(r["id"], r["id"]), r["choice"], briefed[r["id"]])
                         for m in members for r in m if r["choice"] != briefed.get(r["id"], r["choice"])])
    add("settled", settled(result, groups, names))

    applies = applying(case)
    add("follows", ["%s: %s does not apply to it" % (names[b["id"]], d) for b in briefs if b["id"] in asked
                    for d in b["follows"] if d not in applies[b["id"]]])

    answers = {ids[q["name"]]: q["choice"] for q in keyed(wanted)}
    chosen = {r["id"]: r["choice"] for m in members for r in m if r["id"] in asked}
    counted = [i for i in names if i in chosen and i in answers]
    other = [names[i] for i in counted if chosen[i] != answers[i]]
    # A result that grouped nothing has shown neither, so it fails each limit the case has. A case without the field
    # min_answers is an error, so none loses its limit by an oversight.
    least, most = case.expect["min_answers"], case.expect.get("max_approvals")
    answered = (len(counted) - len(other)) / len(counted) if counted else 0.0
    matched = "%d of %d are the key's%s" % (
        len(counted) - len(other), len(counted), "; not " + ", ".join(other) if other else "")
    if least is not None:
        checks.append(check("answers", answered >= least, "%.2f, at least %.2f: %s" % (answered, least, matched)))
    if most is not None:
        share = len(groups) / len(chosen) if chosen else 1.0
        checks.append(check("approvals", share <= most, "%.2f, at most %.2f: %d groups for %d records" % (
            share, most, len(groups), len(chosen))))

    if "questions" in wanted:
        notes = followed(briefs, chosen, answers, case)
        notes.append("groups: %d for %d records (%s)" % (len(groups), len(chosen), wanted["status"]))
    else:
        precision, recall = agreement([[r["id"] for r in m] for m in members],
                                      [[ids[q["name"]] for q in g["questions"]] for g in wanted["groups"]])
        notes = ["precision: %.2f of the pairs grouped together are together in the key" % precision,
                 "recall: %.2f of the pairs together in the key are grouped together" % recall,
                 "groups: %d, the key has %d (%s)" % (len(groups), len(wanted["groups"]), wanted["status"])]
    if least is None:
        notes.insert(0, "answers: %.2f (no limit): %s" % (answered, matched))
    if wanted["status"] != "approved":
        notes.insert(0, "the key is a %s that the maintainer has not approved, so `answers` is measured against a proposal"
                     % wanted["status"])
    return checks, notes


def grade_file(path, case):
    try:
        with open(path, encoding="utf-8") as f:
            result = json.load(f)
    except ValueError as e:
        return [check("result", False, "%s does not parse: %s" % (path, e))], []
    return grade(result, case)
