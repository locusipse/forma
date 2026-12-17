"""Graders. None calls a model: each runs the forma program on the folders a
trial left and reads the report the skill wrote.

grade(trial) returns a list of checks, each {"name", "ok", "detail"}. A trial
passes when every check does. The checks, per skill:

author
    report_block      report.md ends in a json block that names the skill
    lints             the graph in after/ has no lint errors, and the report's
                      error count is the program's
    features_accept   every feature has at least one accept line
    shape             at least the case's components, features, questions and
                      outside nodes (expect.min_*), and each group of
                      expect.terms has a word somewhere in the graph's text
    questions_open    every question is still open: a skill decides nothing
    records_moved     no record has a status the program would not have given

the six shapes (baseline, checks-first, interview, lightweight, regenerative,
spec-kit)
    the checks of shapes.py on the documents in after/, and finished_report

gap-check
    report_block, lints, records_moved   as above
    mechanical_complete   the report lists every row of `forma query gaps` on
                          base/, by code, file and line
    planted_mechanical    the planted ones among them (expect.planted_mechanical)
    planted_rubric        each planted (finding, node) is in the report's rubric
    edits_stated          every listed gap and finding has an edit
    nothing_removed       no node of base/ is gone from after/
    edits_applied         after/ differs from base/
    impact_matches        the report's impact is `forma impact --json` computed
                          here on base/ and after/

steer
    report_block, lints, records_moved, impact_matches   as above
    touches_only_expected   the nodes added, removed and changed are those
                            the case allows (expect.*), and the required ones
                            are there
    statuses              the records named in expect.statuses have that status
"""
import os

from . import cases, shapes, tools, trial as trials

RECORD_KINDS = ("question", "proposal", "decision")
MOVES = {("question", "open", "answered"), ("proposal", "open", "accepted"),
         ("proposal", "open", "rejected"), ("decision", "accepted", "superseded")}


def check(name, ok, detail=""):
    return {"name": name, "ok": bool(ok), "detail": detail}


def passed(checks):
    return all(c["ok"] for c in checks)


def last(name):
    """The last dotted segment of a node's name."""
    return str(name).split(".")[-1]


def base_of(trial):
    return os.path.join(trial, "base")


def after_of(trial):
    return os.path.join(trial, "after")


def grade(trial):
    case, _ = trials.read(trial)
    if case.skill in cases.SHAPES:
        return shapes.grade_shape(trial, case)
    checks = []
    data, why = trials.report_block(trial)
    checks.append(check("report_block", data is not None and data.get("skill") == case.skill,
                        why or ("skill is %r" % data.get("skill") if data.get("skill") != case.skill else "")))
    data = data or {}
    after = after_of(trial)
    errors, _, text = tools.lint(after)
    detail = text.splitlines()[-1] if text else "no output"
    if errors == 0 and "lint" in data and (data["lint"] or {}).get("errors") != 0:
        errors_claimed = (data["lint"] or {}).get("errors")
        checks.append(check("lints", False, "the report says %r errors, forma lint says 0" % errors_claimed))
    else:
        checks.append(check("lints", errors == 0, detail))
    if errors:
        # Nothing below can be computed on a graph that does not lint.
        checks.append(check("graph_readable", False, "the later checks need a graph with no lint errors"))
        return checks
    GRADERS[case.skill](trial, case, data, checks)
    checks.append(records_moved(trial, case))
    return checks


def counts(after):
    by_kind = {}
    for n in tools.nodes(after):
        by_kind.setdefault(n["kind"], []).append(n)
    return by_kind


def graph_text(after):
    out = []
    graph = os.path.join(after, "graph")
    for name in sorted(os.listdir(graph)):
        with open(os.path.join(graph, name), encoding="utf-8") as f:
            out.append(f.read().lower())
    return "\n".join(out)


def grade_author(trial, case, data, checks):
    after = after_of(trial)
    expect = case.expect
    by_kind = counts(after)
    missing = [f["name"] for f in by_kind.get("feature", [])
               if not any(e["kind"] == "accept" for e in tools.evals(after, f["id"]))]
    checks.append(check("features_accept", by_kind.get("feature") and not missing,
                        "no features" if not by_kind.get("feature") else
                        ("features without an accept line: " + ", ".join(missing) if missing else "")))
    components = sum(len(by_kind.get(k, [])) for k in ("service", "library", "data-model", "command-line"))
    problems = []
    if not by_kind.get("system"):
        problems.append("no system node")
    for label, have, key in (("components", components, "min_components"),
                             ("features", len(by_kind.get("feature", [])), "min_features"),
                             ("questions", len(by_kind.get("question", [])), "min_questions"),
                             ("outside nodes", len(by_kind.get("outside", [])), "min_outside")):
        if have < expect.get(key, 0):
            problems.append("%d %s, want at least %d" % (have, label, expect[key]))
    text = graph_text(after)
    for group in expect.get("terms", []):
        if not any(w in text for w in group):
            problems.append("none of %s in the graph" % "/".join(group))
    checks.append(check("shape", not problems, "; ".join(problems)))
    not_open = [q["name"] for q in by_kind.get("question", [])
                if tools.node(after, q["id"]).get("status") != "open"]
    checks.append(check("questions_open", not not_open, "answered by the skill: " + ", ".join(not_open) if not_open else ""))


def entries(data, key):
    value = data.get(key)
    return [e for e in value if isinstance(e, dict)] if isinstance(value, list) else []


def grade_gap_check(trial, case, data, checks):
    base, after = base_of(trial), after_of(trial)
    expect = case.expect
    rows = tools.gaps(base)
    reported = {(e.get("code"), os.path.basename(str(e.get("file"))), e.get("line")) for e in entries(data, "mechanical")}

    def key(row):
        return (row["code"], os.path.basename(row["file"]), row["line"])

    missing = [key(r) for r in rows if key(r) not in reported]
    checks.append(check("mechanical_complete", not missing,
                        "not reported: " + ", ".join("%s %s:%s" % k for k in missing) if missing else
                        "%d gaps" % len(rows)))
    lost = []
    for p in expect.get("planted_mechanical", []):
        hit = [r for r in rows if r["code"] == p["code"] and p["contains"] in r["message"]]
        if len(hit) != 1:
            lost.append("%s %s: the program lists %d such gaps" % (p["code"], p["contains"], len(hit)))
        elif key(hit[0]) not in reported:
            lost.append("%s %s not reported" % (p["code"], p["contains"]))
    checks.append(check("planted_mechanical", not lost, "; ".join(lost)))
    rubric = entries(data, "rubric")
    lost = [p["finding"] + " " + p["node"] for p in expect.get("planted_rubric", [])
            if not any(e.get("finding") == p["finding"] and last(e.get("node")) == last(p["node"]) for e in rubric)]
    checks.append(check("planted_rubric", not lost, "not found: " + ", ".join(lost) if lost else ""))
    bare = [str(e.get("code") or e.get("finding")) + " " + str(e.get("node", e.get("line")))
            for e in entries(data, "mechanical") + rubric if not str(e.get("edit", "")).strip()]
    checks.append(check("edits_stated", not bare and (reported or rubric), "no edit for: " + ", ".join(bare) if bare else ""))
    try:
        computed = tools.impact(after, base)
    except tools.FormaError as e:
        checks.append(check("nothing_removed", False, str(e)))
        checks.append(check("edits_applied", False, "no impact to read"))
        checks.append(check("impact_matches", False, str(e)))
        return
    gone = [n["name"] for n in computed["nodes"]["removed"]]
    checks.append(check("nothing_removed", not gone, "removed: " + ", ".join(gone) if gone else ""))
    n = computed["nodes"]
    applied = n["added"] or n["changed"]
    checks.append(check("edits_applied", applied, "" if applied else "after/ is the graph of base/"))
    checks.append(impact_matches(data, computed))


def impact_matches(data, computed):
    if "impact" not in data:
        return check("impact_matches", False, "the report has no impact")
    if data["impact"] == computed:
        return check("impact_matches", True)
    diffs = [k for k in computed if data["impact"].get(k) != computed[k]] if isinstance(data["impact"], dict) else ["impact"]
    return check("impact_matches", False, "differs from forma impact in: " + ", ".join(diffs))


def grade_steer(trial, case, data, checks):
    base, after = base_of(trial), after_of(trial)
    expect = case.expect
    try:
        computed = tools.impact(after, base)
    except tools.FormaError as e:
        checks.append(check("touches_only_expected", False, str(e)))
        checks.append(check("impact_matches", False, str(e)))
        return
    n = computed["nodes"]
    problems = []
    added_kinds = [x["kind"] for x in n["added"]]
    bad = [x["name"] for x in n["added"] if x["kind"] not in expect.get("added_kinds", [])]
    if bad:
        problems.append("added nodes of a kind the case does not allow: " + ", ".join(bad))
    if len(n["added"]) > expect.get("added_max", 0):
        problems.append("%d nodes added, at most %d" % (len(n["added"]), expect.get("added_max", 0)))
    if added_kinds.count("feature") < expect.get("min_added_features", 0):
        problems.append("fewer than %d features added" % expect["min_added_features"])
    if added_kinds.count("decision") < expect.get("min_added_decisions", 0):
        problems.append("fewer than %d decisions added" % expect["min_added_decisions"])
    stray = [x["name"] for x in n["changed"] if x["name"] not in expect.get("changed_allowed", [])]
    if stray:
        problems.append("changed outside the expected nodes: " + ", ".join(stray))
    changed = {x["name"] for x in n["changed"]}
    problems += ["not changed: " + r for r in expect.get("changed_required", []) if r not in changed]
    removed = {x["name"] for x in n["removed"]}
    problems += ["removed outside the expected nodes: " + r for r in sorted(removed) if r not in expect.get("removed_allowed", [])]
    problems += ["not removed: " + r for r in expect.get("removed_required", []) if r not in removed]
    checks.append(check("touches_only_expected", not problems, "; ".join(problems)))
    checks.append(impact_matches(data, computed))
    wrong = []
    for ref, status in expect.get("statuses", {}).items():
        try:
            have = tools.node(after, ref).get("status")
        except tools.FormaError as e:
            have = str(e)
        if have != status:
            wrong.append("%s is %s, want %s" % (ref, have, status))
    checks.append(check("statuses", not wrong, "; ".join(wrong)))


def statuses(project):
    """Every record's (kind, status), by ID."""
    return {n["id"]: (n["kind"], tools.node(project, n["id"]).get("status"))
            for n in tools.nodes(project) if n["kind"] in RECORD_KINDS}


def records_moved(trial, case):
    """A record in both graphs may change status only along a move that
    `forma record` makes."""
    base, after = base_of(trial), after_of(trial)
    if not tools.has_graph(base):
        return check("records_moved", True, "no base graph")
    try:
        before, now = statuses(base), statuses(after)
    except tools.FormaError as e:
        return check("records_moved", False, str(e))
    bad = []
    for ident, (kind, old) in before.items():
        new = now.get(ident, (kind, old))[1]
        if new != old and (kind, old, new) not in MOVES:
            bad.append("%s %s -> %s" % (kind, old, new))
    return check("records_moved", not bad, "moves forma record does not make: " + "; ".join(bad) if bad else "")


GRADERS = {"author": grade_author, "gap-check": grade_gap_check, "steer": grade_steer}
