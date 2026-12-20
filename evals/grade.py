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
    nothing_parked    no node has the status parked: that is the engineer's call
    records_moved     no record has a status the program would not have given

the six shapes (baseline, checks-first, interview, lightweight, regenerative,
spec-kit)
    the checks of shapes.py on the documents in after/, and finished_report

gap-check
    report_block, lints, records_moved   as above
    mechanical_complete   the report lists every row of `forma query gaps` on
                          base/, by code, the last two parts of its file and
                          line, as many entries of each as the program has rows
    planted_mechanical    the planted ones among them (expect.planted_mechanical)
    planted_rubric        each planted (finding, node) is in the report's rubric
    edits_stated          every listed gap and finding has an edit
    nothing_removed       no node of base/ is gone from after/
    edits_applied         after/ differs from base/
    impact_matches        the report's impact is `forma impact --json` computed
                          here on base/ and after/
    lost_rules_stated     the report's `lost` has an entry, with a request that
                          removes it, for each rule in the computed impact's
                          lostRules, and no entry for a rule that is not lost
    rules_carried         when the case sets expect.lost_allowed: every lost
                          rule is one the case allows

steer
    report_block, lints, records_moved, impact_matches, lost_rules_stated,
    rules_carried   as above
    touches_only_expected   the nodes added, removed and changed are those
                            the case allows (expect.*), and the required ones
                            are there
    statuses              the records named in expect.statuses have that status

architect
    report_block, lints, records_moved, impact_matches, lost_rules_stated,
    rules_carried   as above
    mode_recorded         no author answered, and the report says so
    stops_planted         each planted (stop, node) is among the report's stops
    stops_bounded         the stops are of the three kinds, no more than
                          expect.max_stops, and each is on a node visited
    visited_exist         every node the cursor sat on is in the graph
    visited_all           the cursor sat on every component of the graph
    questions_recorded    each stop has a question that is new, open, about the
                          stop's node, with two options, a recommend and an undo
    edits_only_visited    only questions were added, nothing was removed, and
                          only visited nodes changed; every added question is a
                          stop's

capture
    report_block, lints, records_moved, impact_matches, lost_rules_stated,
    rules_carried   as above
    touches_only_expected   the nodes added and changed are those the case allows
    drafts_found          each draft the case names is there, about the node
                          it names, exposing what it must, and has a from that
                          holds what it must
    from_everywhere       every node added or changed has a from line
    source_named          the report's source and drafts match the case
    patterns_lint         each pattern folder (its pattern.json) in the named
                          folder passes `forma lint`, is for the kind the case
                          names, carries its from, and its pattern.json is
                          listed in the report; when the request named no
                          folder, each is in patterns/<name>/
    default_folder_said   a capture with no folder named says the pattern is in
                          patterns/<name>/ and can be moved

shape-check
    report_block, lints   as above
    graph_untouched       after/graph is byte for byte base/graph
    rows_unchanged        the report's rows are `forma query shape` on base/
    planted_rows          the planted rows are among them
    planted_findings      each planted finding names one of its nodes
    findings_judged       every finding is of the four kinds, names nodes the
                          graph has, says why, and is at most expect.max_findings
    steer_requests        every finding has a request that names one of its nodes
"""
import collections
import json
import os
import re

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


TEXT_SKIPPED_KEYS = ("forma", "version", "id", "parent", "about")
FILE_SKIPPED_KEYS = ("path", "type")


def manifest_strings(value, key=None, in_files=False):
    """The strings a manifest holds, leaving out the keys and the fields that
    only point: IDs, the format's own name, and the path and type of a listed
    file. A `type` anywhere else (a field's type, say) is text."""
    if key in TEXT_SKIPPED_KEYS or (in_files and key in FILE_SKIPPED_KEYS):
        return []
    if isinstance(value, str):
        return [value]
    if isinstance(value, list):
        return [t for item in value for t in manifest_strings(item, None, in_files or key == "files")]
    if isinstance(value, dict):
        return [t for k, item in value.items() for t in manifest_strings(item, k, in_files)]
    return []


def graph_text(after):
    """The lowercase text of the graph: what each manifest says (its values,
    not its keys) and the files it lists."""
    out = []
    for ident, data in tools.manifests(after).items():
        out.extend(manifest_strings(data))
        out.extend(tools.listed_files(after, ident).values())
    return "\n".join(out).lower()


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
    parked = [m.get("name", folder) for folder, m in tools.manifests(after).items() if m.get("status") == "parked"]
    checks.append(check("nothing_parked", not parked, "parked by the skill: " + ", ".join(parked) if parked else ""))


def entries(data, key):
    value = data.get(key)
    return [e for e in value if isinstance(e, dict)] if isinstance(value, list) else []


def path_tail(path):
    """The last two parts of a path, as graph/<ID>/node.json is
    <ID>/node.json: the report may name the file with or without the
    folders above its node folder, or by an absolute path."""
    return "/".join(re.split(r"[\\/]+", str(path))[-2:])


def grade_gap_check(trial, case, data, checks):
    base, after = base_of(trial), after_of(trial)
    expect = case.expect
    rows = tools.gaps(base)

    def key(code, file, line):
        return (code, path_tail(file), line)

    def row_key(row):
        return key(row["code"], row["file"], row["line"])

    # Two gaps of one code on one node have the same place, so the report must
    # hold as many entries of a key as the program has rows of it.
    reported = collections.Counter(key(e.get("code"), e.get("file"), e.get("line")) for e in entries(data, "mechanical"))
    wanted = collections.Counter(row_key(r) for r in rows)

    def is_reported(k):
        return reported[k] >= wanted[k]

    missing = [k for k in wanted if not is_reported(k)]
    checks.append(check("mechanical_complete", not missing,
                        "not reported: " + ", ".join("%s %s:%s" % k for k in missing) if missing else
                        "%d gaps" % len(rows)))
    lost = []
    for p in expect.get("planted_mechanical", []):
        hit = [r for r in rows if r["code"] == p["code"] and p["contains"] in r["message"]]
        if len(hit) != 1:
            lost.append("%s %s: the program lists %d such gaps" % (p["code"], p["contains"], len(hit)))
        elif not is_reported(row_key(hit[0])):
            lost.append("%s %s not reported" % (p["code"], p["contains"]))
    checks.append(check("planted_mechanical", not lost, "; ".join(lost)))
    rubric = entries(data, "rubric")
    lost = [p["finding"] + " " + p["node"] for p in expect.get("planted_rubric", [])
            if not any(e.get("finding") == p["finding"] and last(e.get("node")) == last(p["node"]) for e in rubric)]
    checks.append(check("planted_rubric", not lost, "not found: " + ", ".join(lost) if lost else ""))
    bare = [str(e.get("code") or e.get("finding")) + " " + str(e.get("node", e.get("line")))
            for e in entries(data, "mechanical") + rubric if not str(e.get("edit", "")).strip()]
    checks.append(check("edits_stated", not bare and (sum(reported.values()) or rubric), "no edit for: " + ", ".join(bare) if bare else ""))
    try:
        computed = tools.impact(after, base)
    except tools.FormaError as e:
        checks.append(check("nothing_removed", False, str(e)))
        checks.append(check("edits_applied", False, "no impact to read"))
        checks.append(check("impact_matches", False, str(e)))
        checks.append(check("lost_rules_stated", False, str(e)))
        return
    gone = [n["name"] for n in computed["nodes"]["removed"]]
    checks.append(check("nothing_removed", not gone, "removed: " + ", ".join(gone) if gone else ""))
    n = computed["nodes"]
    applied = n["added"] or n["changed"]
    checks.append(check("edits_applied", applied, "" if applied else "after/ is the graph of base/"))
    checks.extend(impact_checks(data, computed, expect))


def impact_matches(data, computed):
    if "impact" not in data:
        return check("impact_matches", False, "the report has no impact")
    if data["impact"] == computed:
        return check("impact_matches", True)
    diffs = [k for k in computed if data["impact"].get(k) != computed[k]] if isinstance(data["impact"], dict) else ["impact"]
    return check("impact_matches", False, "differs from forma impact in: " + ", ".join(diffs))


def collapse(text):
    """The text with every run of spacing as one space, as the program
    compares a rule."""
    return " ".join(str(text).split())


def rule_key(rule, node=None):
    """(kind, text, last segment of the node's name) of a lost rule, the text
    as the program compares it."""
    node = rule.get("node") if node is None else node
    name = node.get("name") if isinstance(node, dict) else node
    return (rule.get("kind"), collapse(rule.get("text", "")), last(name))


def lost_rules_stated(data, computed):
    """Each rule of the computed impact's lostRules is in the report's `lost`
    with a request of at least three words that removes it, and `lost` has no
    other entry."""
    lost = data.get("lost")
    if not isinstance(lost, list):
        return check("lost_rules_stated", False, "the report has no lost list")
    listed = [e for e in lost if isinstance(e, dict)]
    problems = []
    if len(listed) != len(lost):
        problems.append("an entry of lost is not an object")
    have = collections.Counter(rule_key(e) for e in listed)
    for r in computed.get("lostRules", []):
        key = rule_key(r)
        if not have[key]:
            problems.append("lost rule not in the report: %s %s" % (key[0], r["text"]))
        else:
            have[key] -= 1
    problems += ["a rule listed as lost that the impact does not lose: %s %s" % (k[0], k[1])
                 for k, n in have.items() for _ in range(n)]
    bare = [e.get("text") for e in listed if len(str(e.get("request", "")).split()) < 3]
    if bare:
        problems.append("no request that removes it for: " + ", ".join(str(b) for b in bare))
    return check("lost_rules_stated", not problems, "; ".join(problems))


def rules_carried(expect, computed):
    """Every lost rule is one the case allows; the check is for the cases that
    set expect.lost_allowed."""
    allowed = {(a["kind"], collapse(a["text"])) for a in expect["lost_allowed"]}
    extra = ["%s %s (%s)" % (r["kind"], r["text"], r["node"]["name"]) for r in computed.get("lostRules", [])
             if (r["kind"], r["text"]) not in allowed]
    return check("rules_carried", not extra, "lost, and the request does not drop it: " + "; ".join(extra) if extra else "")


def impact_checks(data, computed, expect):
    """impact_matches, lost_rules_stated and, for a case that says which rules
    the request drops, rules_carried."""
    out = [impact_matches(data, computed), lost_rules_stated(data, computed)]
    if "lost_allowed" in expect:
        out.append(rules_carried(expect, computed))
    return out


def nodes_named(project):
    """{id: (kind, dotted name)} of every node."""
    return {n["id"]: (n["kind"], n["name"]) for n in tools.nodes(project)}


def about_names(project, data):
    """The dotted names of the nodes a manifest's about list names (it holds
    IDs); an ID the graph lacks is kept as it is."""
    named = nodes_named(project)
    return [named.get(i, (None, i))[1] for i in data.get("about", [])]


def question_facts(project, ident, name):
    """What a question has: its status and undo, and the options, the
    recommend field and the nodes it is about, read from its manifest."""
    data = tools.manifest(project, ident) or {}
    return {"status": data.get("status"), "undo": data.get("undo"),
            "options": len(data.get("options", [])),
            "recommend": 1 if str(data.get("recommend", "")).strip() else 0,
            "about": about_names(project, data)}


def has_name(refs, wanted):
    """Whether a list of dotted names holds the wanted one, by last segment."""
    return any(last(r) == last(wanted) for r in refs)


def grade_architect(trial, case, data, checks):
    base, after = base_of(trial), after_of(trial)
    expect = case.expect
    visited = [v for v in data.get("visited", []) if isinstance(v, str)] if isinstance(data.get("visited"), list) else []
    stops = entries(data, "stops")
    checks.append(check("mode_recorded", data.get("mode") == "recorded",
                        "mode is %r: no author answered in this run" % data.get("mode") if data.get("mode") != "recorded" else ""))
    have = {(e.get("stop"), last(e.get("node"))) for e in stops}
    lost = ["%s %s" % (p["stop"], p["node"]) for p in expect.get("planted_stops", expect.get("stops", []))
            if (p["stop"], last(p["node"])) not in have]
    checks.append(check("stops_planted", not lost, "not raised: " + ", ".join(lost) if lost else ""))
    problems = []
    if len(stops) > expect.get("max_stops", 99):
        problems.append("%d stops, at most %d" % (len(stops), expect["max_stops"]))
    for e in stops:
        if e.get("stop") not in STOPS:
            problems.append("a stop of kind %r" % e.get("stop"))
        elif not has_name(visited, str(e.get("node"))):
            problems.append("the stop on %s is on a node the cursor never visited" % e.get("node"))
    checks.append(check("stops_bounded", not problems, "; ".join(problems)))
    names = nodes_named(after)
    unknown = [v for v in visited if not has_name([n for _, n in names.values()], v)]
    checks.append(check("visited_exist", visited and not unknown,
                        "no node visited" if not visited else ("not in the graph: " + ", ".join(unknown) if unknown else "")))
    unseen = [name for kind, name in names.values()
              if kind in ("service", "library", "data-model", "command-line") and not has_name(visited, name)]
    checks.append(check("visited_all", not unseen, "the cursor never sat on: " + ", ".join(unseen) if unseen else ""))
    try:
        computed = tools.impact(after, base)
    except tools.FormaError as e:
        for name in ("questions_recorded", "edits_only_visited", "impact_matches", "lost_rules_stated"):
            checks.append(check(name, False, str(e)))
        return
    n = computed["nodes"]
    added = {x["id"]: x for x in n["added"]}
    problems = []
    for e in stops:
        want = [i for i, x in added.items() if x["kind"] == "question" and last(x["name"]) == last(e.get("question"))]
        if not want:
            problems.append("%s: no new question named %s" % (e.get("node"), e.get("question")))
            continue
        facts = question_facts(after, want[0], e.get("question"))
        wrong = []
        if facts["status"] != "open":
            wrong.append("status %s" % facts["status"])
        if facts["options"] < 2:
            wrong.append("%d options" % facts["options"])
        if facts["recommend"] != 1:
            wrong.append("%d recommend lines" % facts["recommend"])
        if facts["undo"] not in ("cheap", "costly", "one-way"):
            wrong.append("undo %r" % facts["undo"])
        if not has_name(facts["about"], str(e.get("node"))):
            wrong.append("about %s, not %s" % (", ".join(facts["about"]) or "nothing", e.get("node")))
        if wrong:
            problems.append("%s: %s" % (e.get("question"), "; ".join(wrong)))
    checks.append(check("questions_recorded", stops and not problems,
                        "no stops" if not stops else "; ".join(problems)))
    problems = []
    others = [x["name"] for x in n["added"] if x["kind"] != "question"]
    if others:
        problems.append("added nodes that are not questions: " + ", ".join(others))
    reported = {last(e.get("question")) for e in stops}
    extra = [x["name"] for x in n["added"] if x["kind"] == "question" and last(x["name"]) not in reported]
    if extra:
        problems.append("questions that no stop reports: " + ", ".join(extra))
    if n["removed"]:
        problems.append("removed: " + ", ".join(x["name"] for x in n["removed"]))
    stray = [x["name"] for x in n["changed"] if not has_name(visited, x["name"])]
    if stray:
        problems.append("changed without being visited: " + ", ".join(stray))
    if n["changed"]:
        problems.append("changed nodes with no author to agree: " + ", ".join(x["name"] for x in n["changed"]))
    checks.append(check("edits_only_visited", not problems, "; ".join(problems)))
    checks.extend(impact_checks(data, computed, expect))


STOPS = ("too-much", "no-contract", "flagged")


def grade_capture(trial, case, data, checks):
    base, after = base_of(trial), after_of(trial)
    expect = case.expect
    try:
        computed = tools.impact(after, base)
    except tools.FormaError as e:
        for name in ("touches_only_expected", "drafts_found", "from_everywhere", "impact_matches", "lost_rules_stated"):
            checks.append(check(name, False, str(e)))
        return
    n = computed["nodes"]
    problems = []
    bad = [x["name"] for x in n["added"] if x["kind"] not in expect.get("added_kinds", [])]
    if bad:
        problems.append("added nodes of a kind the case does not allow: " + ", ".join(bad))
    if len(n["added"]) > expect.get("added_max", 0):
        problems.append("%d nodes added, at most %d" % (len(n["added"]), expect.get("added_max", 0)))
    stray = [x["name"] for x in n["changed"] if x["name"] not in expect.get("changed_allowed", [])]
    if stray:
        problems.append("changed outside the expected nodes: " + ", ".join(stray))
    if n["removed"]:
        problems.append("removed: " + ", ".join(x["name"] for x in n["removed"]))
    checks.append(check("touches_only_expected", not problems, "; ".join(problems)))
    drafted = n["added"] + n["changed"]
    froms = {x["id"]: from_lines(after, x["id"]) for x in drafted}
    problems = []
    for want in expect.get("drafts", []):
        found = False
        for x in drafted:
            if "kind" in want and not (x["kind"] == want["kind"] and x in n["added"]):
                continue
            if "node" in want and last(x["name"]) != last(want["node"]):
                continue
            mf = tools.manifest(after, x["id"]) or {}
            if want.get("changed") and x not in n["changed"]:
                continue
            text = " ".join(froms[x["id"]]).lower()
            if not all(w.lower() in text for w in want.get("from_contains", [])):
                continue
            exposed = " ".join(t for e in mf.get("exposes", []) for t in e.get("names", []))
            if not all(re.search(r"\b" + re.escape(w), exposed, re.I) for w in want.get("exposes_contains", [])):
                continue
            if "about" in want and not has_name(about_names(after, mf), want["about"]):
                continue
            found = True
        if not found:
            problems.append("no %s %s with a from that holds %s" % (
                want.get("kind", "draft"), want.get("node", ""), ", ".join(want.get("from_contains", [])) or "anything"))
    checks.append(check("drafts_found", not problems, "; ".join(problems)))
    bare = [x["name"] for x in drafted if not froms[x["id"]]]
    checks.append(check("from_everywhere", not bare, "no from line on: " + ", ".join(bare) if bare else ""))
    problems = []
    if data.get("source") != expect.get("source"):
        problems.append("source is %r, want %r" % (data.get("source"), expect.get("source")))
    listed = {last(d.get("node")) for d in entries(data, "drafts") if d.get("node")}
    missing = [x["name"] for x in drafted if x["kind"] != "question" and last(x["name"]) not in listed]
    if missing:
        problems.append("drafts the report does not list: " + ", ".join(missing))
    unfrom = [str(d.get("node") or d.get("file")) for d in entries(data, "drafts") if not str(d.get("from", "")).strip()]
    if unfrom:
        problems.append("report drafts with no from: " + ", ".join(unfrom))
    checks.append(check("source_named", not problems, "; ".join(problems)))
    if "patterns" in expect:
        checks.append(patterns_lint(after, data, expect["patterns"]))
        if expect["patterns"].get("subfolder"):
            text = read_report(trial)
            said = re.search(r"\bmove\b", text, re.I) and re.search(r"patterns/", text)
            checks.append(check("default_folder_said", bool(said),
                                "" if said else "the report does not say the pattern is in patterns/<name>/ and can be moved"))
    checks.extend(impact_checks(data, computed, expect))


def from_lines(project, ident):
    """The texts of the from field of a node: none, or one."""
    text = (tools.manifest(project, ident) or {}).get("from")
    return [text] if isinstance(text, str) and text.strip() else []


def read_report(trial):
    path = os.path.join(trial, "report.md")
    if not os.path.isfile(path):
        return ""
    with open(path, encoding="utf-8") as f:
        return f.read()


def pattern_files(after, folder):
    """The pattern manifests under after/<folder>: the pattern.json files that
    open with "forma": "pattern". Names that start with a dot are left out."""
    out = []
    for root, dirs, files in os.walk(os.path.join(after, folder)):
        dirs[:] = [d for d in dirs if not d.startswith(".")]
        if "pattern.json" not in files:
            continue
        path = os.path.join(root, "pattern.json")
        try:
            with open(path, encoding="utf-8") as f:
                data = json.load(f)
        except ValueError:
            data = {}
        if isinstance(data, dict) and data.get("forma") == "pattern":
            out.append(path)
    return sorted(out)


def patterns_lint(after, data, want):
    files = pattern_files(after, want["folder"])
    problems = []
    if len(files) < want.get("min", 1):
        problems.append("%d pattern folders in %s/, want at least %d" % (len(files), want["folder"], want.get("min", 1)))
    if want.get("subfolder"):
        for path in files:
            parts = os.path.relpath(path, after).split(os.sep)
            if len(parts) != 3:
                problems.append("%s is not in patterns/<name>/ (a folder of its own)" % os.path.relpath(path, after))
    listed = {os.path.normpath(str(d.get("file"))) for d in entries(data, "drafts") if d.get("kind") == "pattern"}
    for path in files:
        rel = os.path.relpath(path, after)
        code, out, err = tools.run(["lint", os.path.dirname(path)])
        if code != 0:
            problems.append("%s: %s" % (rel, (out + err).strip().splitlines()[-1] if (out + err).strip() else "forma lint failed"))
            continue
        with open(path, encoding="utf-8") as f:
            manifest = json.load(f)
        if manifest.get("kind") != want["kind"]:
            problems.append("%s is not a pattern for the kind %s" % (rel, want["kind"]))
        for w in want.get("from_contains", []):
            if w.lower() not in str(manifest.get("from", "")).lower():
                problems.append("%s has no from with %s" % (rel, w))
        if os.path.normpath(rel) not in listed:
            problems.append("%s is not listed in the report's drafts" % rel)
    return check("patterns_lint", not problems, "; ".join(problems))


def tree_bytes(path):
    out = {}
    for root, _, files in os.walk(path):
        for name in files:
            with open(os.path.join(root, name), "rb") as f:
                out[os.path.relpath(os.path.join(root, name), path)] = f.read()
    return out


FINDINGS = ("layering", "duplicate", "misplaced", "lopsided")
COMPONENTS = ("service", "library", "data-model", "command-line")


def system_counts(project):
    """{system: (components, features)}: the nodes whose dotted name starts with the system's."""
    found = tools.nodes(project)
    out = {}
    for s in found:
        if s["kind"] == "system":
            under = [n for n in found if n["name"].startswith(s["name"] + ".")]
            out[s["name"]] = (sum(n["kind"] in COMPONENTS for n in under), sum(n["kind"] == "feature" for n in under))
    return out


def grade_shape_check(trial, case, data, checks):
    base, after = base_of(trial), after_of(trial)
    expect = case.expect
    same = tree_bytes(os.path.join(base, "graph")) == tree_bytes(os.path.join(after, "graph"))
    checks.append(check("graph_untouched", same, "" if same else "a file of graph/ differs from base/"))
    rows = tools.shape(base)
    reported = data.get("rows")
    checks.append(check("rows_unchanged", reported == rows,
                        "" if reported == rows else "the report has %s rows, forma query shape %d, or they differ" % (
                            len(reported) if isinstance(reported, list) else "no", len(rows))))
    want = system_counts(base)
    got = {}
    for s in entries(data, "systems"):
        got[str(s.get("system"))] = (s.get("components"), s.get("features"))
    wrong = ["%s: %s components and %s features, the graph has %s and %s" % (name, got[name][0], got[name][1], *want[name])
             for name in want if name in got and got[name] != want[name]]
    missing = [name for name in want if name not in got]
    extra = [name for name in got if name not in want]
    checks.append(check("systems_counted", not wrong and not missing and not extra,
                        "; ".join(wrong + ["no count for " + n for n in missing] + ["not a system: " + n for n in extra])))
    lost = [p["code"] + " " + p["contains"] for p in expect.get("planted_rows", [])
            if not any(r["code"] == p["code"] and p["contains"] in r["message"] for r in rows)]
    gone = [p["code"] + " " + p["contains"] for p in expect.get("planted_rows", [])
            if not any(r.get("code") == p["code"] and p["contains"] in str(r.get("message")) for r in (reported if isinstance(reported, list) else []) if isinstance(r, dict))]
    checks.append(check("planted_rows", not lost and not gone,
                        "; ".join(["the program does not list " + x for x in lost] + ["the report lacks " + x for x in gone])))
    findings = entries(data, "findings")
    lost = [p["finding"] for p in expect.get("planted_findings", [])
            if not any(f.get("finding") == p["finding"] and any(has_name(f.get("nodes", []) if isinstance(f.get("nodes"), list) else [], a) for a in p["nodes_any"])
                       for f in findings)]
    checks.append(check("planted_findings", not lost, "not found: " + ", ".join(lost) if lost else ""))
    names = [name for _, name in nodes_named(base).values()]
    problems = []
    if len(findings) > expect.get("max_findings", 99):
        problems.append("%d findings, at most %d" % (len(findings), expect["max_findings"]))
    for f in findings:
        label = "%s %s" % (f.get("finding"), f.get("nodes"))
        if f.get("finding") not in FINDINGS:
            problems.append("a finding of kind %r" % f.get("finding"))
        fnodes = f.get("nodes") if isinstance(f.get("nodes"), list) else []
        if not fnodes or any(not has_name(names, str(x)) for x in fnodes):
            problems.append("%s names no node, or one the graph lacks" % label)
        if not str(f.get("why", "")).strip():
            problems.append("%s has no why" % label)
    checks.append(check("findings_judged", findings and not problems, "no findings" if not findings else "; ".join(problems)))
    bad = []
    for f in findings:
        request = str(f.get("request", "")).strip()
        fnodes = f.get("nodes") if isinstance(f.get("nodes"), list) else []
        if len(request.split()) < 5 or not any(last(x).lower() in request.lower() for x in fnodes):
            bad.append("%s %s" % (f.get("finding"), fnodes))
    checks.append(check("steer_requests", findings and not bad, "no findings" if not findings else
                        ("a request that is missing, too short or names none of its nodes: " + "; ".join(bad) if bad else "")))


def grade_steer(trial, case, data, checks):
    base, after = base_of(trial), after_of(trial)
    expect = case.expect
    try:
        computed = tools.impact(after, base)
    except tools.FormaError as e:
        checks.append(check("touches_only_expected", False, str(e)))
        checks.append(check("impact_matches", False, str(e)))
        checks.append(check("lost_rules_stated", False, str(e)))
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
    checks.extend(impact_checks(data, computed, expect))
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


GRADERS = {"author": grade_author, "gap-check": grade_gap_check, "steer": grade_steer,
           "architect": grade_architect, "capture": grade_capture, "shape-check": grade_shape_check}
