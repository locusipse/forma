"""Graders for the six shape skills. None calls a model: each reads the
Markdown documents a shape wrote into a trial's after/ folder.

The required files and sections come from the shape's own templates
(plugins/forma/skills/<shape>/templates/), read at grading time, so a changed
template changes the grader. What the templates cannot say is how the
documents trace to each other; that is KINDS and RULES below, written from the
shape's SKILL.md and the shared authoring protocol, and test_shapes.py checks
every name they use against the templates.

check_documents(shape, folder, expect) returns the checks; grade_shape(trial,
case) finds the folder in after/ and adds the checks that need the trial.

    files            every template's file is in the spec folder
    sections         every template's second-level heading is in its file,
                     with something under it
    no_placeholders  no empty table, empty cell, repeated header row or
                     marker (TODO, TBD, an <angle placeholder>) is left
    provenance       the first document names the shape and the version
    ids_defined      every kind of ID the shape defines has at least one
                     definition, and at least expect.min_ids of the case
    ids_unique       no ID is defined as two kinds
    ids_resolve      every ID cited has a definition
    traced           each definition cites what the shape says it must
    covered          each ID the shape says must be linked or reached is
    checked          a shape that writes checks: every requirement has one;
                     interview and spec-kit: its row has an acceptance cell;
                     regenerative: every unit has an acceptance check and
                     every requirement belongs to a unit
    acyclic          a task's dependencies form no cycle
    shape            the case's terms are in the documents
    finished_report  report.md names the spec folder
    plus, for a shape that has them, fenced_checks (checks-first), and
    answers_kept and open_decisions (interview)
"""
import collections
import os
import re

from . import tools

SKILLS = os.path.join(tools.ROOT, "plugins", "forma", "skills")
SHAPES = ("baseline", "checks-first", "interview", "lightweight", "regenerative", "spec-kit")

# Where an ID is written. A kind is defined in one file: in the cells of the
# template's ID column, or at the start of a list item or heading. The pattern
# is the form the shape's skill or the authoring protocol fixes (PRD-R1,
# TEST-1, TS-1, LAY-1, T-001); the others are free, one to four capitals and
# a number, because no text fixes them. A free kind's definitions in lists and
# headings must carry the prefix its own ID column shows (C in C1..C8), so an
# open question OQ1 in the same file is not a clause.
FREE = r"[A-Z]{1,4}(?:-[A-Z])?-?\d+"
# Any ID that is not a requirement: the lightweight shape's skill fixes no
# form for its checks (TEST-1, AC-1, PRD-C1).
NOT_REQUIREMENT = r"(?!PRD-R\d)" + FREE
FREE_KINDS = {FREE, NOT_REQUIREMENT}
REQUIREMENT = r"PRD-R\d+"
KINDS = {
    "baseline": {
        "requirement": ("prd.md", "Requirement ID", REQUIREMENT),
        "design": ("tech-spec.md", "Design ID", r"TS-\d+"),
        "layout": ("layout.md", "Layout ID", r"LAY-\d+"),
        "check": ("testing-spec.md", "Check ID", r"TEST-\d+"),
        "task": ("tasks.md", "Task ID", r"T-\d+"),
    },
    "checks-first": {
        "check": ("checks.md", "Check ID", r"TEST-\d+"),
        "requirement": ("spec.md", "Requirement ID", REQUIREMENT),
    },
    "interview": {
        "decision": ("interview.md", "Decision ID", FREE),
        "requirement": ("spec.md", "Requirement ID", REQUIREMENT),
    },
    "lightweight": {
        "requirement": ("spec.md", "Requirement ID", REQUIREMENT),
        "check": ("spec.md", "Acceptance check ID", NOT_REQUIREMENT),
    },
    "regenerative": {
        "clause": ("clauses.md", "Clause ID", FREE),
        "requirement": ("requirements.md", "Requirement ID", REQUIREMENT),
        "unit": ("units.md", "Unit ID", FREE),
    },
    "spec-kit": {
        "principle": ("constitution.md", "Principle ID", FREE),
        "requirement": ("spec.md", "Requirement ID", REQUIREMENT),
        "design": ("plan.md", "Design ID", FREE),
        "task": ("tasks.md", "Task ID", FREE),
    },
}

# What each shape's skill says must be traced. "cites": the block of each
# definition of the first kind (its table row, list item or heading section)
# names an ID of one of the others. "linked": each ID of the first kind is
# named by, or names, one of the second. "reached": each ID of the first kind
# is named in a definition of the second kind's file, or reached by following
# citations from one of its definitions.
RULES = {
    "baseline": {
        "cites": [("design", ("requirement",)), ("layout", ("design", "requirement")),
                  ("check", ("requirement",)), ("task", ("design", "requirement")),
                  ("task", ("layout",))],
        "linked": [("requirement", "check")],
        "reached": [("requirement", "task"), ("check", "task")],
        "depends": "task",
        "requirement_check": "kind",
    },
    "checks-first": {
        "cites": [("requirement", ("check",))],
        "linked": [("requirement", "check"), ("check", "requirement")],
        "reached": [],
        "requirement_check": "kind",
    },
    "interview": {
        "cites": [("requirement", ("decision",))],
        "linked": [],
        "reached": [],
        "requirement_check": "column",
    },
    "lightweight": {
        "cites": [("check", ("requirement",))],
        "linked": [("requirement", "check"), ("check", "requirement")],
        "reached": [],
        "requirement_check": "kind",
    },
    "regenerative": {
        "cites": [("requirement", ("clause",)), ("unit", ("requirement",))],
        "linked": [("clause", "requirement"), ("requirement", "unit")],
        "reached": [],
        "requirement_check": "units",
    },
    "spec-kit": {
        "cites": [("design", ("requirement",)), ("design", ("principle",)),
                  ("task", ("design", "requirement"))],
        "linked": [("requirement", "design"), ("principle", "design")],
        "reached": [("requirement", "task")],
        "depends": "task",
        "requirement_check": "column",
    },
}

TOKEN = re.compile(r"(?<![A-Za-z0-9-])([A-Z]{1,4}(?:-[A-Z])?-?\d+)(?![A-Za-z0-9])")
RANGE = re.compile(r"(?<![A-Za-z0-9-])([A-Z]{1,4}(?:-[A-Z])?-?)(\d+)\s*(through|to|–|—|\.\.|-)\s*([A-Z]{1,4}(?:-[A-Z])?-?|[A-Z]-?|)(\d+)(?![A-Za-z0-9])")
MARKER = re.compile(r"\b(?:TODO|TBD|FIXME|XXX)\b|lorem ipsum|<[A-Za-z][A-Za-z -]*>|"
                    r"\[(?:describe|fill|insert|add|your)[^\]]*\]", re.I)
EMPTY_CELLS = {"", "-", "...", "…", "?", "tbd", "todo"}
NO_CHECK = EMPTY_CELLS | {"none", "n/a", "na", "no check", "no checks"}
LIST_ITEM = re.compile(r"^(\s*)(?:[-*+]|\d+[.)])\s+")
SEPARATOR = re.compile(r"^\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?$")


def check(name, ok, detail=""):
    return {"name": name, "ok": bool(ok), "detail": detail}


# ---- Markdown ---------------------------------------------------------------

class Doc:
    """One Markdown file: its lines with fenced code blanked out (the source
    lines keep it), the number of fenced blocks, its headings and its
    tables."""

    def __init__(self, name, text):
        self.name = name
        self.raw = text
        self.source = text.splitlines()
        self.lines, self.fences = [], 0
        fence = None
        for line in text.splitlines():
            m = re.match(r"^\s*(```|~~~)", line)
            if fence is None and m:
                fence = m.group(1)
                self.fences += 1
                self.lines.append("")
            elif fence is not None:
                if line.strip().startswith(fence):
                    fence = None
                self.lines.append("")
            else:
                self.lines.append(line)
        self.headings = [(i, len(m.group(1)), m.group(2).strip())
                         for i, line in enumerate(self.lines)
                         for m in [re.match(r"^(#{1,6})\s+(.*?)\s*#*\s*$", line)] if m]
        self.tables = self._tables()

    def _tables(self):
        out, i = [], 0
        while i < len(self.lines):
            if self.lines[i].lstrip().startswith("|"):
                j = i
                while j < len(self.lines) and self.lines[j].lstrip().startswith("|"):
                    j += 1
                block = self.lines[i:j]
                if len(block) >= 2 and SEPARATOR.match(block[1].strip()):
                    rows = [(i + 2 + k, cells(line)) for k, line in enumerate(block[2:])]
                    out.append({"start": i, "header": cells(block[0]), "rows": rows})
                i = j
            else:
                i += 1
        return out

    def in_table(self, i):
        return any(t["start"] <= i < t["start"] + 2 + len(t["rows"]) for t in self.tables)

    def body(self, k):
        """The lines under heading k up to the next heading of its level or
        higher, minus the tables that have no data row."""
        start, level = self.headings[k][0], self.headings[k][1]
        end = len(self.lines)
        for i, lv, _ in self.headings[k + 1:]:
            if lv <= level:
                end = i
                break
        skip = set()
        for t in self.tables:
            if not t["rows"]:
                skip.update(range(t["start"], t["start"] + 2))
        return [self.source[i] for i in range(start + 1, end) if i not in skip]

    def block(self, i, kind):
        """The text a definition at line i owns: the table row, the list item
        with its continuation lines, or the heading's section."""
        if kind == "row":
            return self.lines[i]
        if kind == "heading":
            level = next(lv for j, lv, _ in self.headings if j == i)
            end = len(self.lines)
            for j, lv, _ in self.headings:
                if j > i and lv <= level:
                    end = j
                    break
            return "\n".join(self.lines[i:end])
        out = [self.lines[i]]
        for line in self.lines[i + 1:]:
            if not line.strip() or LIST_ITEM.match(line) or re.match(r"^#{1,6}\s", line) or line.lstrip().startswith("|"):
                break
            out.append(line)
        return "\n".join(out)


def cells(line):
    line = line.strip()
    if line.startswith("|"):
        line = line[1:]
    if line.endswith("|"):
        line = line[:-1]
    return [c.strip() for c in line.split("|")]


def norm(text):
    return " ".join(re.sub(r"[^a-z0-9]+", " ", text.lower()).split())


def expand(text):
    """Write out a range of IDs: TEST-1 through TEST-3, TEST-1..3, TEST-1-TEST-3
    and PRD-R1..R3 are each TEST-1 TEST-2 TEST-3 (or PRD-R1 PRD-R2 PRD-R3). The
    second ID may drop the start of its prefix; a bare hyphen needs both IDs
    in full."""
    def spell(m):
        prefix, a, sep, second, b = m.groups()
        if second != prefix and (sep == "-" or (second and not prefix.endswith(second))):
            return m.group(0)
        lo, hi = int(a), int(b)
        if hi < lo or hi - lo > 200:
            return m.group(0)
        return " ".join("%s%0*d" % (prefix, len(a), n) for n in range(lo, hi + 1))
    return RANGE.sub(spell, text)


def tokens(text):
    return TOKEN.findall(expand(text))


def prefix(token):
    return re.sub(r"\d+$", "", token)


# ---- Templates --------------------------------------------------------------

def template_names(shape):
    """The template files, in the order the shape's SKILL.md lists them."""
    with open(os.path.join(SKILLS, shape, "SKILL.md"), encoding="utf-8") as f:
        names = re.findall(r"\]\(templates/([^)]+)\)", f.read())
    return list(dict.fromkeys(names))


def template(shape, name):
    with open(os.path.join(SKILLS, shape, "templates", name), encoding="utf-8") as f:
        return Doc(name, f.read())


def sections(doc):
    """The second-level headings of a template."""
    return [t for _, lv, t in doc.headings if lv == 2]


# ---- Documents --------------------------------------------------------------

def load(shape, folder):
    docs = {}
    for name in template_names(shape):
        path = os.path.join(folder, name)
        if os.path.isfile(path):
            with open(path, encoding="utf-8") as f:
                docs[name] = Doc(name, f.read())
    return docs


def spec_folder(after, shape):
    """The folder of after/ that holds most of the shape's files; the latest
    version when two tie."""
    names = set(template_names(shape))
    best = None
    for root, _, files in os.walk(after):
        n = len(names & set(files))
        if n and (best is None or (n, root) > (best[0], best[1])):
            best = (n, root)
    return best[1] if best else None


def check_files(shape, docs):
    missing = [n for n in template_names(shape) if n not in docs]
    return check("files", not missing, "missing: " + ", ".join(missing) if missing else "")


def check_sections(shape, docs):
    problems = []
    for name in template_names(shape):
        doc = docs.get(name)
        if doc is None:
            continue
        for want in sections(template(shape, name)):
            ks = [k for k, (_, lv, t) in enumerate(doc.headings) if lv >= 2 and " %s " % norm(want) in " %s " % norm(t)]
            if not ks:
                problems.append("%s has no section %r" % (name, want))
            elif not any(any(line.strip() for line in doc.body(k)) for k in ks):
                problems.append("%s: section %r is empty" % (name, want))
    return check("sections", not problems, "; ".join(problems))


def check_placeholders(shape, docs):
    problems = []
    for name, doc in docs.items():
        headers = [[norm(c) for c in t["header"]] for t in template(shape, name).tables]
        for t in doc.tables:
            if not t["rows"]:
                problems.append("%s: a table with header %s has no row" % (name, " | ".join(t["header"])))
            for i, row in t["rows"]:
                if [norm(c) for c in row] in headers:
                    problems.append("%s line %d repeats the template's header row" % (name, i + 1))
                for c in row:
                    if c.strip().lower() in EMPTY_CELLS:
                        problems.append("%s line %d has an empty cell" % (name, i + 1))
                        break
        text = re.sub(r"`[^`\n]*`", "", "\n".join(doc.lines))
        found = sorted({m.group(0) for m in MARKER.finditer(text)})
        if found:
            problems.append("%s has %s" % (name, ", ".join(found)))
    return check("no_placeholders", not problems, "; ".join(problems))


def check_provenance(shape, docs):
    first = next((docs[n] for n in template_names(shape) if n in docs), None)
    if first is None:
        return check("provenance", False, "no document")
    text = "\n".join(first.lines)
    word = re.compile(shape.replace("-", "[- ]"), re.I)
    ok = word.search(text) and re.search(r"\bv\d+\b|version \d+", text, re.I)
    return check("provenance", ok, "" if ok else "%s does not name the shape and the version" % first.name)


# ---- IDs --------------------------------------------------------------------

class IDs:
    """The IDs of a spec folder: where each is defined, its kind, and the IDs
    each definition's block cites."""

    def __init__(self, shape, docs):
        self.shape = shape
        self.docs = docs
        self.defs = {}      # kind -> {token}
        self.edges = {}     # token -> {token cited in its blocks}
        self.kind_of = {}   # token -> [kinds]
        self.listed = set() # every token that starts a list item or heading
        kinds = KINDS[shape]
        column = {}         # kind -> {token defined in its ID column}
        prefixes = {}
        for kind, (file, col, pattern) in kinds.items():
            self.defs[kind] = set()
            doc = docs.get(file)
            column[kind] = self.collect_column(kind, doc, col, pattern) if doc is not None else []
            prefixes[kind] = self.prefix_pattern(pattern, column[kind])
        for kind, (file, col, pattern) in kinds.items():
            doc = docs.get(file)
            if doc is not None:
                other = {t for k, cells_ in column.items() if k != kind for t, _ in cells_}
                self.collect_items(kind, doc, prefixes[kind], other)
        for doc in docs.values():
            self.listed |= {t for t, _, _ in self.items(doc, FREE)}
        for kind, found in self.defs.items():
            for t in found:
                self.kind_of.setdefault(t, []).append(kind)

    @staticmethod
    def prefix_pattern(pattern, found):
        """A free kind's definitions in lists and headings take the prefix of
        the IDs its own column shows; a fixed pattern is its own prefix."""
        if pattern not in FREE_KINDS or not found:
            return pattern
        common = collections.Counter(prefix(t) for t, _ in found).most_common(1)[0][0]
        return re.escape(common) + r"\d+"

    def collect_column(self, kind, doc, column, pattern):
        start = re.compile(r"^\s*[*_`(]*(%s)(?![A-Za-z0-9])" % pattern)
        found = []
        for t in doc.tables:
            cols = [k for k, h in enumerate(t["header"]) if norm(column) in norm(h)]
            for i, row in t["rows"]:
                for k in cols:
                    m = start.match(row[k]) if k < len(row) else None
                    if m:
                        found.append((m.group(1), i))
                        self.add(kind, m.group(1), doc.block(i, "row"))
        return found

    def items(self, doc, pattern):
        """The list items and headings outside tables that start with an ID
        of the pattern: (token, line, how)."""
        start = re.compile(r"^\s*[*_`(]*(%s)(?![A-Za-z0-9])" % pattern)
        out = []
        for i, line in enumerate(doc.lines):
            if doc.in_table(i):
                continue
            m = LIST_ITEM.match(line)
            if m:
                found, how = start.match(line[m.end():]), "item"
            else:
                h = re.match(r"^#{1,6}\s+", line)
                found, how = (start.match(line[h.end():]), "heading") if h else (None, "")
            if found:
                out.append((found.group(1), i, how))
        return out

    def collect_items(self, kind, doc, pattern, other):
        for token, i, how in self.items(doc, pattern):
            if token not in other:
                self.add(kind, token, doc.block(i, how))

    def add(self, kind, token, block):
        self.defs[kind].add(token)
        cited = {t for t in tokens(block) if t != token}
        self.edges.setdefault(token, set()).update(cited)

    def all(self):
        return set().union(*self.defs.values()) if self.defs else set()

    def mentioned(self, file):
        doc = self.docs.get(file)
        return set(tokens("\n".join(doc.lines))) if doc else set()

    def kinds_of(self, tokens_):
        return {k for t in tokens_ for k in self.kind_of.get(t, [])}

    def reach(self, start):
        seen, todo = set(), list(start)
        while todo:
            t = todo.pop()
            for n in self.edges.get(t, ()):
                if n not in seen:
                    seen.add(n)
                    todo.append(n)
        return seen


def check_ids(shape, ids, expect):
    out = []
    kinds = KINDS[shape]
    short = []
    for kind, (file, column, _) in kinds.items():
        want = max(1, expect.get("min_ids", {}).get(kind, 0))
        if len(ids.defs[kind]) < want:
            short.append("%d %s IDs in %s, want at least %d" % (len(ids.defs[kind]), kind, file, want))
    out.append(check("ids_defined", not short, "; ".join(short)))
    twice = sorted(t for t, ks in ids.kind_of.items() if len(ks) > 1)
    out.append(check("ids_unique", not twice, "defined as two kinds: " + ", ".join(twice) if twice else ""))
    # A family is every prefix some document defines: a kind's IDs, and any
    # other ID that starts a list item or a heading (an assumption A1, an open
    # question OQ1). A cited ID of a family nothing defines is unresolved.
    defined = ids.all() | ids.listed
    families = {prefix(t) for t in defined}
    unknown = set()
    for doc in ids.docs.values():
        for t in tokens("\n".join(doc.lines)):
            if prefix(t) in families and t not in defined:
                unknown.add(t)
    out.append(check("ids_resolve", not unknown, "cited, never defined: " + ", ".join(sorted(unknown)) if unknown else ""))
    return out


def check_traces(shape, ids):
    rules = RULES[shape]
    out = []
    bad = []
    for src, dst in rules["cites"]:
        for t in sorted(ids.defs[src]):
            if not ids.kinds_of(ids.edges.get(t, ())) & set(dst):
                bad.append("%s %s cites no %s" % (src, t, "/".join(dst)))
    out.append(check("traced", not bad, "; ".join(bad)))
    bad = []
    for a, b in rules["linked"]:
        for t in sorted(ids.defs[a]):
            linked = any(t in ids.edges.get(u, ()) or u in ids.edges.get(t, ()) for u in ids.defs[b])
            if not linked:
                bad.append("%s %s is not linked to a %s" % (a, t, b))
    for a, b in rules["reached"]:
        file = KINDS[shape][b][0]
        got = ids.reach(ids.defs[b]) | ids.mentioned(file)
        bad += ["%s %s is not reached from a %s" % (a, t, b) for t in sorted(ids.defs[a]) if t not in got]
    out.append(check("covered", not bad, "; ".join(bad)))
    out.append(check_requirement_checks(shape, ids))
    if "depends" in rules:
        out.append(check_acyclic(shape, ids, rules["depends"]))
    return out


def acceptance_cells(ids, kind, empty=EMPTY_CELLS):
    """The IDs of a kind whose table row has no filled acceptance, check or
    verification cell."""
    doc = ids.docs.get(KINDS[ids.shape][kind][0])
    bad = []
    for t in sorted(ids.defs[kind]):
        rows = [(h, row) for tb in (doc.tables if doc else []) for h in [tb["header"]]
                for _, row in tb["rows"] if row and tokens(row[0]) == [t]]
        cols = [k for h, row in rows for k, name in enumerate(h) if re.search(r"accept|check|verif", name, re.I)]
        if not any(k < len(row) and row[k].strip().lower() not in empty for h, row in rows for k in cols):
            bad.append(t)
    return bad


def check_requirement_checks(shape, ids):
    how = RULES[shape]["requirement_check"]
    if how == "units":
        # No check IDs: a unit's acceptance checks are its own cell. Each
        # unit has one, and each requirement belongs to a unit.
        no_check = acceptance_cells(ids, "unit", NO_CHECK)
        in_a_unit = set().union(*(ids.edges.get(u, set()) for u in ids.defs["unit"]))
        orphans = [t for t in sorted(ids.defs["requirement"]) if t not in in_a_unit]
        problems = (["no acceptance check for unit: " + ", ".join(no_check)] if no_check else []) + \
                   (["requirement in no unit: " + ", ".join(orphans)] if orphans else [])
        return check("checked", not problems, "; ".join(problems))
    reqs = sorted(ids.defs["requirement"])
    if how == "kind":
        bad = [t for t in reqs if not any(t in ids.edges.get(c, ()) or c in ids.edges.get(t, ())
                                          for c in ids.defs["check"])]
        return check("checked", not bad, "no check for: " + ", ".join(bad) if bad else "")
    bad = acceptance_cells(ids, "requirement")
    return check("checked", not bad, "no acceptance cell in the table row of: " + ", ".join(bad) if bad else "")


def check_acyclic(shape, ids, kind):
    file, column, pattern = KINDS[shape][kind]
    doc = ids.docs.get(file)
    deps = {}
    for t in (doc.tables if doc else []):
        ident = next((k for k, h in enumerate(t["header"]) if norm(column) in norm(h)), None)
        dep = next((k for k, h in enumerate(t["header"]) if re.search(r"depend|prerequisite", h, re.I)), None)
        if ident is None or dep is None:
            continue
        for _, row in t["rows"]:
            m = re.match(r"^\s*[*_`(]*(%s)(?![A-Za-z0-9])" % pattern, row[ident]) if ident < len(row) else None
            if m and dep < len(row):
                deps[m.group(1)] = tokens(row[dep])
    state, cycle = {}, []

    def visit(t, path):
        if state.get(t) == 2 or cycle:
            return
        if state.get(t) == 1:
            cycle.append(" -> ".join(path[path.index(t):] + [t]))
            return
        state[t] = 1
        for d in deps.get(t, ()):
            visit(d, path + [t])
        state[t] = 2

    for t in sorted(deps):
        visit(t, [])
    return check("acyclic", not cycle, "cycle: " + cycle[0] if cycle else "")


# ---- The case's expectations ------------------------------------------------

def all_text(docs):
    return "\n".join(d.raw for d in docs.values()).lower()


def check_shape(shape, docs, ids, expect):
    problems = []
    text = all_text(docs)
    for group in expect.get("terms", []):
        if not any(w.lower() in text for w in group):
            problems.append("none of %s in the documents" % "/".join(group))
    return check("shape", not problems, "; ".join(problems))


def check_fenced(docs, expect):
    doc = docs.get("checks.md")
    want = expect.get("min_fenced", 1)
    have = doc.fences if doc else 0
    return check("fenced_checks", have >= want, "" if have >= want else "%d fenced blocks in checks.md, want at least %d" % (have, want))


def open_decisions(doc):
    for k, (_, lv, t) in enumerate(doc.headings):
        if norm("open decisions") in norm(t):
            return "\n".join(doc.body(k)).lower()
    return None


def check_interview(docs, expect):
    doc = docs.get("interview.md")
    if doc is None:
        return [check("answers_kept", False, "no interview.md"), check("open_decisions", False, "no interview.md")]
    text = doc.raw.lower()
    lost = ["/".join(g) for g in expect.get("answers_kept", []) if not any(w.lower() in text for w in g)]
    out = [check("answers_kept", not lost, "the engineer's answers lost: " + ", ".join(lost) if lost else "")]
    body = open_decisions(doc)
    terms = expect.get("open_terms", [])
    if body is None:
        out.append(check("open_decisions", False, "no Open decisions section"))
    else:
        missing = [w for w in terms if w.lower() not in body]
        out.append(check("open_decisions", not missing, "not listed as open: " + ", ".join(missing) if missing else ""))
    return out


def check_documents(shape, folder, expect=None):
    """Every check that needs only the spec folder."""
    expect = expect or {}
    docs = load(shape, folder)
    checks = [check_files(shape, docs), check_sections(shape, docs), check_placeholders(shape, docs),
              check_provenance(shape, docs)]
    ids = IDs(shape, docs)
    checks += check_ids(shape, ids, expect)
    checks += check_traces(shape, ids)
    checks.append(check_shape(shape, docs, ids, expect))
    if shape == "checks-first":
        checks.append(check_fenced(docs, expect))
    if shape == "interview":
        checks += check_interview(docs, expect)
    return checks


def grade_shape(trial, case):
    after = os.path.join(trial, "after")
    folder = spec_folder(after, case.skill)
    if folder is None:
        return [check("files", False, "no document of the shape in after/")]
    checks = check_documents(case.skill, folder, case.expect)
    path = os.path.join(trial, "report.md")
    rel = os.path.relpath(folder, after).replace(os.sep, "/")
    tail = "/".join(rel.split("/")[-2:])
    if not os.path.isfile(path):
        checks.append(check("finished_report", False, "no report.md"))
    else:
        with open(path, encoding="utf-8") as f:
            text = f.read()
        checks.append(check("finished_report", rel in text or tail in text,
                            "" if rel in text or tail in text else "report.md does not name %s" % rel))
    return checks
