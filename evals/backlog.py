"""The grader of the queue loop. No model and no forma program: it reads the
case's manifests, its key and the JSON a run of the loop completed with.

grade(result, case) returns (checks, notes). A result passes when every check
does; the notes are information. The checks:

    well_formed     each field is of the type the loop gives it; what is not
                    is left out of the checks below
    briefs          a brief that is not empty for each record the run took, and
                    none extra. The run took all but those it lists as waiting
    grouped_once    each of them is in exactly one group, and nothing else is
    group_sizes     each group has 1 to 12 records
    recommended     each group has a title and a recommendation
    undo            each group states the cost of its most expensive record
    choices         each choice is one of its record's options, word for word
    choices_kept    each choice in a group is the one its record's brief has
    settled         every record is in exactly one of moved, left, changed,
                    failed and waiting; a moved, changed or failed one is of an
                    approved group, and moved with its group's choice; a left
                    one is of a group that was not approved
    answers         of the grouped records, the share whose choice is the key's,
                    at least expect.min_answers
    approvals       the groups, each of which costs a person one approval, as a
                    share of the grouped records, at most expect.max_approvals

The notes compare the grouping with the key's. It fails nothing, since records can be grouped well in more than one way.
No check reads a recommendation, so a group that only a broad theme holds together passes when its choices are right.
"""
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
IDS = ("left", "changed", "waiting")
UNDO = ("unstated", "cheap", "costly", "one-way")


def records(case):
    """The case's records, by ID: name, options and undo."""
    return {ident: m for ident, m in tools.manifests(case.project_dir()).items()
            if m["kind"] == "question" and m["status"] == "open"}


def key(case):
    with open(os.path.join(case.path, case.data["key"]), encoding="utf-8") as f:
        return json.load(f)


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
    clean["groups"] = [{**g, "records": of(g, "records", dict, ("id", "choice"))} for g in clean["groups"]]
    return clean, problems


def once(have, want, names):
    """What is wrong when the IDs in have are not those in want, each once."""
    out = ["%s %d times" % (names.get(i, i), have.count(i)) for i in dict.fromkeys(have) if have.count(i) > 1]
    out += ["not a record: %s" % i for i in dict.fromkeys(have) if i not in want]
    return out + ["missing: %s" % names[i] for i in want if i not in have]


def settled(result, groups, names):
    moved, failed = result["moved"], [f["id"] for f in result["failed"]]
    left, changed, waiting = (result[f] for f in IDS)
    problems = once([m["id"] for m in moved] + left + changed + failed + waiting, names, names)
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


def grade(result, case):
    asked = records(case)
    names = {i: m["name"] for i, m in asked.items()}
    ids = {name: i for i, name in names.items()}
    result, malformed = well_formed(result)
    groups = result["groups"]
    members = [g["records"] for g in groups]
    checks = []

    def add(name, problems):
        checks.append(check(name, not problems, "; ".join(problems)))

    add("well_formed", malformed)
    taken = {i: name for i, name in names.items() if i not in result["waiting"]}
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

    wanted = key(case)["groups"]
    answers = {ids[q["name"]]: q["choice"] for g in wanted for q in g["questions"]}
    chosen = {r["id"]: r["choice"] for m in members for r in m if r["id"] in asked}
    other = [names[i] for i in names if i in chosen and chosen[i] != answers[i]]
    # A result that grouped nothing has shown neither, so it fails both.
    least, most = case.expect["min_answers"], case.expect["max_approvals"]
    share = (len(chosen) - len(other)) / len(chosen) if chosen else 0.0
    checks.append(check("answers", share >= least, "%.2f, at least %.2f: %d of %d are the key's%s" % (
        share, least, len(chosen) - len(other), len(chosen), "; not " + ", ".join(other) if other else "")))
    share = len(groups) / len(chosen) if chosen else 1.0
    checks.append(check("approvals", share <= most, "%.2f, at most %.2f: %d groups for %d records" % (
        share, most, len(groups), len(chosen))))

    precision, recall = agreement([[r["id"] for r in m] for m in members],
                                  [[ids[q["name"]] for q in g["questions"]] for g in wanted])
    notes = ["precision: %.2f of the pairs grouped together are together in the key" % precision,
             "recall: %.2f of the pairs together in the key are grouped together" % recall,
             "groups: %d, the key has %d (%s)" % (len(groups), len(wanted), key(case)["status"])]
    if key(case)["status"] != "approved":
        notes.insert(0, "the key is a %s that the maintainer has not approved, so `answers` is measured against a proposal"
                     % key(case)["status"])
    return checks, notes


def grade_file(path, case):
    try:
        with open(path, encoding="utf-8") as f:
            result = json.load(f)
    except ValueError as e:
        return [check("result", False, "%s does not parse: %s" % (path, e))], []
    return grade(result, case)
