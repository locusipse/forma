import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { ApiError, addNote, listNotes, loadGraph, query, queryURL, refusalOf, type Fetcher } from "./api";
import { answerFor } from "./useAnswer";
import {
  FIT_VIEW,
  READABLE_ZOOM,
  THREAD_FIT,
  boundsOf,
  canvasMessage,
  classifyGraphAnswer,
  drillGraph,
  edgesAmong,
  evalClass,
  indexOf,
  insideLines,
  insideMark,
  keepSelection,
  labelRect,
  nodeCount,
  paragraphs,
  placeLabels,
  productSummary,
  reveal,
  shownIds,
  topLabel,
  whereOf,
  fitZoom,
  staleFailMark,
  evalTag,
  INSIDE_LEGEND,
  laneLayout,
  laneOf,
  levelView,
  lit,
  impactLit,
  networkGraph,
  queueArgs,
  rimOf,
  settle,
  relationsOf,
  systemColours,
  threadGraph,
  toFlow,
  type ArchDoc,
  type ArchNode,
  type NodeAnswer,
  type VGraph,
  type DependentsAnswer,
  type EvalRollup,
  type Neighbours,
  type QueueAnswer,
  type ThreadAnswer,
} from "./arch";
import { layoutDrill, layoutNetwork } from "./archLayout";

// Both files are kept current by Go tests in the forma program: the graph
// document is what GET /api/graph answers, and the queries file holds the
// answers of the queries the page asks, by request path.
const text = readFileSync(new URL("../testdata/lending-desk.graph-view.json", import.meta.url), "utf8");
const queries = JSON.parse(readFileSync(new URL("../testdata/lending-desk.queries.json", import.meta.url), "utf8")) as Record<string, unknown>;
const answer = classifyGraphAnswer(200, text);
if (answer.state !== "view") throw new Error("the fixture is not a graph-view document");
const doc: ArchDoc = answer.doc;
const ix = indexOf(doc);
const id = (name: string) => {
  const n = ix.byName.get(name);
  if (!n) throw new Error(`no node ${name}`);
  return n.id;
};
const names = (g: { nodes: { id: string }[] }) => g.nodes.map((n) => ix.byId.get(n.id)?.name).sort();
const q = <T>(path: string) => queries[path] as T;
const lendingNb = q<Neighbours>("/api/query/neighbours?ref=lending");

describe("classifyGraphAnswer", () => {
  it("reads the server's document", () => {
    expect(doc.forma).toBe("graph-view");
    expect(doc.nodes).toHaveLength(14);
  });
  it("shows the problem list of a 409 instead of a graph", () => {
    const body = JSON.stringify({
      error: "the graph has 1 error",
      errors: 1,
      warnings: 0,
      problems: [{ file: "graph/SYS-01a27f54-e1b5-77ba-bed0-2f25b849ceaf/node.json", line: 3, col: 5, severity: "error", code: "unknown-kind", message: "no such kind" }],
    });
    const a = classifyGraphAnswer(409, body);
    expect(a.state).toBe("refused");
    if (a.state === "refused") {
      expect(a.message).toBe("the graph has 1 error");
      expect(a.problems.map((p) => `${p.file}:${p.line}:${p.col} ${p.code}`)).toEqual(["graph/SYS-01a27f54-e1b5-77ba-bed0-2f25b849ceaf/node.json:3:5 unknown-kind"]);
    }
  });
  it("is none for what is not the server's: a page, a missing route, another document", () => {
    expect(classifyGraphAnswer(200, "<!doctype html><html></html>").state).toBe("none");
    expect(classifyGraphAnswer(404, '{"error":"not found"}').state).toBe("none");
    expect(classifyGraphAnswer(200, '{"forma":"graph","version":1,"systems":[],"problems":[]}').state).toBe("none");
  });
  it("shows the server's message for a failure it reports, instead of saying there is no program", () => {
    expect(classifyGraphAnswer(500, '{"error":"cannot read the project"}')).toEqual({ state: "error", message: "cannot read the project" });
    expect(classifyGraphAnswer(500, "{}")).toEqual({ state: "error", message: "the server answered 500" });
    expect(classifyGraphAnswer(403, '{"error":"no"}').state).toBe("error");
    // a page of another server that fails is still not the program
    expect(classifyGraphAnswer(500, "<html>oops</html>").state).toBe("none");
  });
  it("refuses a version it does not read", () => {
    expect(classifyGraphAnswer(200, '{"forma":"graph-view","version":2,"nodes":[],"edges":[]}').state).toBe("refused");
  });
});

describe("the page's way to the server", () => {
  const fake = (status: number, body: string, seen: { url?: string; init?: RequestInit } = {}): Fetcher => async (url, init) => {
    seen.url = url;
    seen.init = init;
    return new Response(body, { status });
  };
  it("asks relative addresses, one ref per argument", () => {
    expect(queryURL("thread", ["lending.borrow-a-book"])).toBe("api/query/thread?ref=lending.borrow-a-book");
    expect(queryURL("queue")).toBe("api/query/queue");
  });
  it("finds a server by api/graph, and none when the request fails", async () => {
    const seen: { url?: string } = {};
    expect((await loadGraph(fake(200, text, seen))).state).toBe("view");
    expect(seen.url).toBe("api/graph");
    expect((await loadGraph(fake(409, '{"error":"e","problems":[]}'))).state).toBe("refused");
    expect(
      (
        await loadGraph(async () => {
          throw new TypeError("network");
        })
      ).state,
    ).toBe("none");
  });
  it("shows an error screen when the server fails on api/graph", async () => {
    expect(await loadGraph(fake(500, '{"error":"boom"}'))).toEqual({ state: "error", message: "boom" });
  });
  it("carries the problem list of a 409 from a query or a note call", async () => {
    const body = JSON.stringify({ error: "the graph has 1 error", problems: [{ file: "graph/SYS-01a27f54-e1b5-77ba-bed0-2f25b849ceaf/node.json", line: 1, col: 2, severity: "error", code: "c", message: "m" }] });
    for (const call of [() => query("node", ["lending"], fake(409, body)), () => listNotes("lending", fake(409, body)), () => addNote("lending", "t", fake(409, body))]) {
      const e = await call().then(
        () => undefined,
        (x: unknown) => x,
      );
      expect(e).toBeInstanceOf(ApiError);
      const a = refusalOf(e);
      expect(a?.state).toBe("refused");
      if (a?.state === "refused") {
        expect(a.message).toBe("the graph has 1 error");
        expect(a.problems.map((p) => p.file)).toEqual(["graph/SYS-01a27f54-e1b5-77ba-bed0-2f25b849ceaf/node.json"]);
      }
    }
  });
  it("does not take a 500 or a 400 for a refusal", async () => {
    const e500 = await query("node", ["x"], fake(500, '{"error":"boom"}')).catch((x: unknown) => x);
    expect(e500).toBeInstanceOf(ApiError);
    expect((e500 as ApiError).message).toBe("boom");
    expect(refusalOf(e500)).toBeUndefined();
    expect(refusalOf(new Error("network"))).toBeUndefined();
  });
  it("writes a note as JSON", async () => {
    const seen: { url?: string; init?: RequestInit } = {};
    const note = { id: 1, node: "lending", text: "hi", at: "2026-12-16T00:00:00Z", orphaned: false };
    expect(await addNote("lending", "hi", fake(201, JSON.stringify(note), seen))).toEqual(note);
    expect(seen.url).toBe("api/notes");
    expect(seen.init?.method).toBe("POST");
    expect(new Headers(seen.init?.headers).get("content-type")).toBe("application/json");
    expect(JSON.parse(String(seen.init?.body))).toEqual({ node: "lending", text: "hi" });
  });
  it("raises the server's error text", async () => {
    await expect(addNote("x", "y", fake(400, '{"error":"no node is named x"}'))).rejects.toThrow("no node is named x");
  });
});

describe("the atlas", () => {
  it("has the systems and the outside nodes", () => {
    const g = drillGraph(indexOf(doc), "", "architecture");
    expect(names(g)).toEqual(["catalog", "lending", "mailer"]);
    expect(g.nodes.filter((n) => n.drillable).map((n) => ix.byId.get(n.id)?.name).sort()).toEqual(["catalog", "lending"]);
  });
  it("draws the references between them with the names they use", () => {
    const g = drillGraph(ix, "", "architecture");
    const e = g.edges.find((x) => x.source === id("lending") && x.target === id("catalog"));
    expect(e?.label).toBe("find-book");
    expect(g.edges.find((x) => x.target === id("mailer"))?.label).toBe("send-mail");
  });
  it("shows the records too when nothing is filtered", () => {
    expect(names(drillGraph(ix, "", "all"))).toEqual(["add-reservations", "catalog", "lending", "mailer", "plain-files", "reminder-timing", "use-sqlite"]);
  });
});

describe("drilling in", () => {
  const g = drillGraph(ix, id("lending"), "architecture", lendingNb);
  it("gives the components of the system", () => {
    expect(g.nodes.filter((n) => !n.rim).map((n) => ix.byId.get(n.id)?.name).sort()).toEqual(["lending.desk", "lending.loans"]);
  });
  it("puts the neighbours on the rim as stubs, which are not drilled", () => {
    const stubs = g.nodes.filter((n) => n.rim);
    expect(stubs.map((n) => ix.byId.get(n.id)?.name).sort()).toEqual(["catalog", "mailer"]);
    expect(stubs.every((n) => n.rim === "below" && !n.drillable)).toBe(true);
    expect(stubs.find((n) => n.label === "catalog")?.sub).toContain("find-book");
  });
  it("draws an edge to the stub that holds the far end", () => {
    // lending.loans requires catalog.search, which is inside the catalog stub
    const e = g.edges.find((x) => x.source === id("lending.loans"));
    expect(e).toMatchObject({ target: id("catalog"), label: "find-book" });
  });
  it("puts what requires the drilled node above it", () => {
    const search = drillGraph(ix, id("catalog.search"), "all", q<Neighbours>("/api/query/neighbours?ref=catalog.search"));
    expect(search.nodes.find((n) => n.id === id("lending.loans"))?.rim).toBe("above");
    expect(search.nodes.find((n) => n.id === id("catalog.model"))?.rim).toBe("below");
    expect(search.nodes.filter((n) => !n.rim).map((n) => ix.byId.get(n.id)?.name)).toEqual(["catalog.search.ranking"]);
  });
  it("has no rim before the neighbours are known or at the atlas", () => {
    expect(drillGraph(ix, id("lending"), "all").nodes.some((n) => n.rim)).toBe(false);
    expect(drillGraph(ix, "", "all", lendingNb).nodes.some((n) => n.rim)).toBe(false);
  });
  it("merges the lines of one pair into one edge", () => {
    const e = edgesAmong(doc, new Set([id("lending.desk"), id("lending.loans")]));
    expect(e).toHaveLength(1);
    expect(e[0].label).toBe("lend, return-copy");
  });
});

describe("the rim of a system with nested components", () => {
  const node = (name: string, kind: string, parent: string, system: string, level: number | null): ArchNode => ({
    id: name.toUpperCase(),
    short: name,
    name,
    kind,
    parent,
    system,
    level,
    depth: null,
    flagged: false,
    evals: { status: "unknown", total: 0, counts: { pass: 0, fail: 0, skip: 0, stale: 0, stale_fail: 0, unknown: 0 } },
  });
  const nested: ArchDoc = {
    forma: "graph-view",
    version: 1,
    hash: "h",
    nodes: [
      node("a", "system", "", "", 2),
      node("a.top", "library", "A", "a", 3),
      node("a.top.inner", "library", "A.TOP", "a", 3),
      node("a.other", "library", "A", "a", 3),
      node("b", "system", "", "", 2),
      node("b.api", "library", "B", "b", 3),
      node("b.api.deep", "library", "B.API", "b", 3),
    ],
    edges: [
      { from: "A.TOP.INNER", to: "B.API.DEEP", kind: "requires", uses: [{ name: "call" }] },
      { from: "B.API", to: "A.OTHER", kind: "requires", uses: [{ name: "hook" }] },
      { from: "A.TOP.INNER", to: "A.OTHER", kind: "requires" },
    ],
  };
  const nx = indexOf(nested);
  const nb: Neighbours = {
    node: { id: "A", short: "a", kind: "system", name: "a" },
    requires: [{ id: "B.API.DEEP", short: "deep", kind: "library", name: "b.api.deep", uses: [{ name: "call" }] }],
    required_by: [{ id: "B.API", short: "api", kind: "library", name: "b.api", uses: [{ name: "hook" }] }],
  };
  it("lifts the end inside the drilled node to the child that holds it", () => {
    const g = drillGraph(nx, "A", "all", nb);
    expect(g.nodes.filter((n) => !n.rim).map((n) => n.id).sort()).toEqual(["A.OTHER", "A.TOP"]);
    const out = g.edges.find((e) => e.target === "B.API.DEEP");
    // a.top.inner is not shown; a.top, which holds it, is
    expect(out).toMatchObject({ source: "A.TOP", target: "B.API.DEEP", label: "call" });
    expect(g.edges.find((e) => e.source === "B.API")).toMatchObject({ target: "A.OTHER", label: "hook" });
  });
  it("draws no edge from a node that is not shown, and none among what is inside", () => {
    const { edges } = rimOf(nx, "A", new Set(["A.TOP", "A.OTHER"]), nb);
    expect(edges.every((e) => ["A.TOP", "A.OTHER", "B.API", "B.API.DEEP"].includes(e.source))).toBe(true);
    expect(edges.some((e) => e.source === "A.TOP.INNER" || e.target === "A.TOP.INNER")).toBe(false);
    expect(edges.some((e) => e.source === "A.TOP" && e.target === "A.OTHER")).toBe(false);
  });
});

describe("quick views", () => {
  it("product: the product features and the systems they touch", () => {
    const { nodes } = levelView(ix, "", "product");
    expect(nodes.map((n) => n.name).sort()).toEqual(["lending", "lending.borrow-a-book"]);
    const g = drillGraph(ix, "", "product");
    expect(g.edges.map((e) => e.kind)).toEqual(["touches"]);
    expect(g.nodes.every((n) => !n.drillable)).toBe(true);
  });
  it("architecture: components and their edges, no features and no records", () => {
    const g = drillGraph(ix, id("lending"), "architecture");
    expect(names(g)).toEqual(["lending.desk", "lending.loans"]);
    expect(g.edges.every((e) => e.kind === "requires")).toBe(true);
    const all = drillGraph(ix, id("lending"), "all");
    expect(names(all)).toEqual(["lending.borrow-a-book", "lending.desk", "lending.loan-audit-trail", "lending.loans"]);
  });
  it("decisions: the records, what they are about as context, and how they refer to each other", () => {
    const g = drillGraph(ix, "", "decisions");
    expect(names(g)).toEqual(["add-reservations", "catalog", "lending", "plain-files", "reminder-timing", "use-sqlite"]);
    expect(g.nodes.filter((n) => n.context).map((n) => ix.byId.get(n.id)?.name).sort()).toEqual(["catalog", "lending"]);
    const kinds = g.edges.map((e) => e.kind);
    expect(kinds.filter((k) => k === "supersedes")).toHaveLength(1);
    // the inverse line is the same fact, drawn once
    expect(kinds).not.toContain("superseded-by");
    expect(kinds).toContain("cites");
    expect(kinds).toContain("about");
  });
});

describe("colours", () => {
  const roll = (status: EvalRollup["status"], counts: Partial<EvalRollup["counts"]>): EvalRollup => {
    const c = { pass: 0, fail: 0, skip: 0, stale: 0, stale_fail: 0, unknown: 0, ...counts };
    return { status, total: Object.values(c).reduce((a, b) => a + b, 0), counts: c };
  };
  it("colours a node by its roll-up", () => {
    expect(evalClass(ix.byName.get("lending.loans")!.evals)).toBe("fail");
    expect(evalClass(ix.byName.get("catalog.model")!.evals)).toBe("pass");
    expect(evalClass(ix.byName.get("use-sqlite")!.evals)).toBe("none");
  });
  it("lets fail win over stale, and stale over a pass", () => {
    expect(evalClass(roll("fail", { fail: 1, stale: 1 }))).toBe("fail");
    expect(evalClass(roll("unknown", { pass: 1, stale: 1 }))).toBe("stale");
    expect(evalClass(roll("unknown", { unknown: 2 }))).toBe("unknown");
    expect(evalClass(roll("unknown", { skip: 1 }))).toBe("unknown");
  });
  it("carries the colour class into what is drawn", () => {
    const g = drillGraph(ix, id("lending"), "architecture");
    const flow = toFlow(g, new Map(), {});
    const loans = flow.nodes.find((n) => n.id === id("lending.loans"));
    expect(loans?.className).toContain("fv-eval-fail");
    expect(flow.nodes.find((n) => n.id === id("lending.desk"))?.className).toContain("fv-eval-pass");
  });
  it("gives each system a colour for the network", () => {
    const colours = systemColours(doc);
    expect([...colours.keys()]).toEqual(["catalog", "lending"]);
    expect(colours.get("catalog")).not.toBe(colours.get("lending"));
  });
});

describe("a stale result that failed", () => {
  const roll = (counts: Partial<EvalRollup["counts"]>): EvalRollup => {
    const c = { pass: 0, fail: 0, skip: 0, stale: 0, stale_fail: 0, unknown: 0, ...counts };
    return { status: "unknown", total: c.stale + c.pass, counts: c };
  };
  it("keeps the node amber and gives it a red mark", () => {
    const e = roll({ stale: 2, stale_fail: 1 });
    expect(evalClass(e)).toBe("stale");
    expect(staleFailMark({ evals: e })).toEqual({ text: "failed before", title: "1 result failed on an older graph" });
    expect(staleFailMark({ evals: roll({ stale: 3, stale_fail: 2 }) })?.title).toBe("2 results failed on an older graph");
  });
  it("marks nothing for a stale result that did not fail", () => {
    expect(staleFailMark({ evals: roll({ stale: 2 }) })).toBeUndefined();
  });
  it("draws the mark on the node", () => {
    const n = { ...ix.byName.get("lending.desk")!, evals: roll({ stale: 1, stale_fail: 1 }) };
    const v = drillGraph(ix, id("lending"), "architecture").nodes.find((x) => x.id === n.id)!;
    const flow = toFlow({ ...drillGraph(ix, id("lending"), "architecture"), nodes: [{ ...v, evals: "stale", staleFail: staleFailMark(n) }] }, new Map(), {});
    expect(flow.nodes[0].className).toContain("fv-eval-stale");
    expect(flow.nodes[0].className).toContain("fv-stale-fail");
  });
  it("tags a stale eval that was fail, and only that", () => {
    expect(evalTag({ status: "fail", stale: true })).toEqual({ class: "stale", text: "stale", wasFail: true });
    expect(evalTag({ status: "pass", stale: true })).toEqual({ class: "stale", text: "stale", wasFail: false });
    expect(evalTag({ status: "fail", stale: false })).toEqual({ class: "fail", text: "fail", wasFail: false });
    expect(evalTag({ status: "skip", stale: false }).class).toBe("unknown");
  });
});

describe("what is inside a node", () => {
  const inside = (status: "pass" | "fail" | "stale" | "unknown", failing: string[], stale: string[], staleFailing: string[] = [], fail = failing.length) => ({
    inside: {
      status,
      counts: { pass: 0, fail, skip: 0, stale: stale.length, stale_fail: staleFailing.length, unknown: 0 },
      failing,
      stale,
      stale_failing: staleFailing,
    },
  });
  it("is in the document for a node with nodes nested in it, and not for a leaf", () => {
    expect(ix.byName.get("lending")!.inside?.status).toBe("fail");
    expect(ix.byName.get("lending")!.inside?.failing).toEqual(["lending.loans"]);
    expect(ix.byName.get("lending.loans")!.inside).toBeUndefined();
  });
  it("marks a failing inside with a count and the names, red", () => {
    expect(insideMark(ix.byName.get("lending")!)).toEqual({ class: "fail", text: "1 failing inside", title: "failing inside: lending.loans" });
    expect(insideMark(inside("fail", ["a.b", "a.c"], []))).toEqual({ class: "fail", text: "2 failing inside", title: "failing inside: a.b, a.c" });
  });
  it("marks a stale inside amber, and lets a failing one win", () => {
    expect(insideMark(inside("stale", [], ["a.b"]))).toEqual({ class: "stale", text: "stale inside", title: "stale inside: a.b" });
    expect(insideMark(inside("fail", ["a.c"], ["a.b"]))?.class).toBe("fail");
  });
  it("marks a stale fail inside red on amber, over a plain stale and under a failing one", () => {
    expect(insideMark(inside("stale", [], ["a.b", "a.c"], ["a.c"]))).toEqual({
      class: "stale-fail",
      text: "stale fail inside",
      title: "stale fail inside: a.c",
    });
    expect(insideMark(inside("stale", [], ["a.b"], []))?.class).toBe("stale");
    expect(insideMark(inside("fail", ["a.d"], ["a.c"], ["a.c"]))?.text).toBe("1 failing inside");
  });
  it("marks nothing for a pass, an unknown, a leaf or a node with nothing inside", () => {
    expect(insideMark(ix.byName.get("catalog")!)).toBeUndefined();
    expect(insideMark(ix.byName.get("lending.loans")!)).toBeUndefined();
    expect(insideMark(inside("unknown", [], []))).toBeUndefined();
    expect(insideMark({})).toBeUndefined();
  });
  it("lists the names for the side panel, failing before stale", () => {
    expect(insideLines(ix.byName.get("lending")!)).toEqual([{ class: "fail", label: "1 failing", names: ["lending.loans"] }]);
    expect(insideLines(inside("fail", ["a.c"], ["a.b", "a.d"]))).toEqual([
      { class: "fail", label: "1 failing", names: ["a.c"] },
      { class: "stale", label: "2 stale", names: ["a.b", "a.d"] },
    ]);
    expect(insideLines(inside("stale", [], ["a.b", "a.c"], ["a.c"]))).toEqual([
      { class: "stale", label: "2 stale", names: ["a.b", "a.c"] },
      { class: "stale-fail", label: "1 failed before", names: ["a.c"] },
    ]);
    expect(insideLines({})).toEqual([]);
  });
  it("is drawn on the nodes of every screen, beside their own colour", () => {
    for (const g of [drillGraph(ix, "", "all"), networkGraph(ix, "", "all")]) {
      const lending = g.nodes.find((n) => n.id === id("lending"))!;
      expect(lending.inside?.text).toBe("1 failing inside");
      const flow = toFlow(g, new Map(), {});
      const cls = flow.nodes.find((n) => n.id === lending.id)!.className ?? "";
      expect(cls).toContain("fv-inside-fail");
      expect(cls).toContain(`fv-eval-${lending.evals}`);
      expect(flow.nodes.find((n) => n.id === id("catalog"))!.className).not.toContain("fv-inside");
    }
  });
  it("is in the legend", () => {
    expect(INSIDE_LEGEND.map((l) => l.class)).toEqual(["fail", "stale", "stale-fail"]);
    expect(INSIDE_LEGEND.find((l) => l.class === "stale-fail")?.text).toBe("red mark on amber: failed on an older graph");
  });
});

describe("the network", () => {
  const g = networkGraph(ix, "", "architecture");
  it("draws circles coloured by system, larger where more lines meet", () => {
    expect(g.nodes.every((n) => n.shape === "circle")).toBe(true);
    const colours = systemColours(doc);
    expect(g.nodes.find((n) => n.id === id("catalog"))?.colour).toBe(colours.get("catalog"));
    expect(g.nodes.find((n) => n.id === id("lending"))?.w).toBeGreaterThan(g.nodes.find((n) => n.id === id("mailer"))!.w);
    expect(g.edges.every((e) => e.label === undefined)).toBe(true);
  });
  it("is one level at a time", () => {
    expect(names(networkGraph(ix, id("catalog"), "architecture"))).toEqual(["catalog.model", "catalog.search"]);
  });
});

describe("the thread", () => {
  const thread = q<ThreadAnswer>("/api/query/thread?ref=lending.borrow-a-book");
  const g = threadGraph(ix, thread);
  const lane = (name: string) => g.nodes.find((n) => n.id === id(name))?.lane;
  it("puts each level in its own lane, and only what the thread touches", () => {
    expect(g.lanes).toEqual(["feature", "systems", "components"]);
    expect(lane("lending.borrow-a-book")).toBe(0);
    expect(lane("lending")).toBe(1);
    expect(lane("catalog")).toBe(1);
    expect(lane("lending.loans")).toBe(2);
    expect(lane("catalog.search")).toBe(2);
    expect(lane("catalog.model")).toBe(2);
    const drawn = g.nodes.filter((n) => n.shape !== "lane").map((n) => ix.byId.get(n.id)?.name);
    expect(drawn).not.toContain("lending.desk");
    expect(drawn).not.toContain("lending.loan-audit-trail");
    expect(drawn).not.toContain("mailer");
  });
  it("draws the references among them", () => {
    expect(g.edges.map((e) => `${ix.byId.get(e.source)?.name}>${ix.byId.get(e.target)?.name}`).sort()).toEqual([
      "catalog.search>catalog.model",
      "lending.borrow-a-book>lending.loans",
      "lending.loans>catalog.search",
      "lending>catalog",
    ]);
  });
  it("takes the lane from the level the program gives, not from the kind", () => {
    const n = (kind: string, level: number | null) => ({ ...ix.byName.get("lending")!, kind, level });
    expect(laneOf(n("feature", null))).toBe(0);
    expect(laneOf(n("outside", 1))).toBe(1);
    expect(laneOf(n("system", 2))).toBe(2);
    expect(laneOf(n("library", 3))).toBe(3);
    // a kind says nothing about the lane
    expect(laneOf(n("system", 3))).toBe(3);
    expect(laneOf(n("outside", 2))).toBe(2);
  });
  it("places each node in the row of its lane", () => {
    const pos = laneLayout(g);
    const y = (name: string) => pos.get(id(name))!.y;
    expect(y("lending.borrow-a-book")).toBeLessThan(y("lending"));
    expect(y("lending")).toBe(y("catalog"));
    expect(y("catalog")).toBeLessThan(y("lending.loans"));
    expect(y("lending.loans")).toBe(y("catalog.model"));
    expect(pos.get(id("lending"))!.x).not.toBe(pos.get(id("catalog"))!.x);
    // a lane's band is drawn behind its row
    expect(pos.get("lane:2")!.y).toBeLessThan(y("lending.loans"));
  });
});

describe("impact", () => {
  it("lights every component a feature's thread runs through, and what they are in", () => {
    const thread = q<ThreadAnswer>("/api/query/thread?ref=lending.borrow-a-book");
    const on = lit(ix, [id("lending.borrow-a-book"), ...thread.components.map((c) => c.id)]);
    for (const name of ["lending.loans", "catalog.search", "catalog.model", "catalog", "lending"]) expect(on.has(id(name))).toBe(true);
    expect(on.has(id("lending.desk"))).toBe(false);
    expect(on.has(id("mailer"))).toBe(false);
  });
  it("lights the features that depend on a component", () => {
    const d = q<DependentsAnswer>("/api/query/dependents?ref=lending.loans");
    const on = lit(ix, [id("lending.loans"), ...d.features.map((f) => f.id)]);
    expect(on.has(id("lending.borrow-a-book"))).toBe(true);
    expect(on.has(id("lending.loan-audit-trail"))).toBe(true);
    expect(on.has(id("catalog"))).toBe(false);
  });
  it("lists the records about a node and the references of a record", () => {
    expect(relationsOf(ix, id("lending")).records.map((n) => n.name).sort()).toEqual(["add-reservations", "reminder-timing"]);
    const r = relationsOf(ix, id("use-sqlite"));
    expect(r.about.map((n) => n.name)).toEqual(["catalog"]);
    expect(r.supersedes.map((n) => n.name)).toEqual(["plain-files"]);
    expect(relationsOf(ix, id("plain-files")).supersededBy.map((n) => n.name)).toEqual(["use-sqlite"]);
  });
  it("marks what is lit and dims the rest", () => {
    const g = drillGraph(ix, id("lending"), "all");
    const on = lit(ix, [id("lending.borrow-a-book"), id("lending.loans")]);
    const flow = toFlow(g, new Map(), { selected: id("lending.borrow-a-book"), lit: on });
    const cls = (name: string) => flow.nodes.find((n) => n.id === id(name))?.className ?? "";
    expect(cls("lending.loans")).toContain("fv-lit");
    expect(cls("lending.desk")).toContain("fv-dim");
    expect(cls("lending.borrow-a-book")).toContain("fv-selected");
  });
  it("fades nothing when the selection names nothing else", () => {
    expect(impactLit(ix, id("lending"), [])).toBeUndefined();
    const g = drillGraph(ix, id("lending"), "all");
    const flow = toFlow(g, new Map(), { selected: id("lending"), lit: impactLit(ix, id("lending"), []) });
    expect(flow.nodes.some((n) => (n.className ?? "").includes("fv-dim"))).toBe(false);
  });
  it("keeps what is inside the selected node lit", () => {
    const on = impactLit(ix, id("lending"), [id("lending.borrow-a-book")])!;
    expect(on.has(id("lending.loans"))).toBe(true);
    expect(on.has(id("lending.borrow-a-book"))).toBe(true);
  });
});

describe("the queue", () => {
  // the panel asks with queueArgs and shows what comes back in the program's order
  const answerOf = (system: string) => q<QueueAnswer>(`/${queryURL("queue", queueArgs(system))}`);
  it("asks for every system with no argument and for one with its name", () => {
    expect(queueArgs("")).toEqual([]);
    expect(queueArgs("lending")).toEqual(["lending"]);
    expect(queryURL("queue", queueArgs("lending"))).toBe("api/query/queue?ref=lending");
  });
  it("is the program's answer for the filter the panel asks", () => {
    const all = answerOf("");
    expect(all.queue.map((i) => i.name)).toEqual(["add-reservations", "reminder-timing"]);
    expect([...all.queue].sort((a, b) => a.minted_at.localeCompare(b.minted_at))).toEqual(all.queue);
    expect(answerOf("lending").system).toBe("lending");
  });
});

describe("what the page does after a reload and before an answer", () => {
  it("stays where it is while the nodes are still there", () => {
    expect(settle(ix, id("lending"), id("lending.loans"))).toEqual({ focus: id("lending"), selected: id("lending.loans") });
    expect(settle(ix, "", "")).toEqual({ focus: "", selected: "" });
  });
  it("goes back to the atlas with nothing selected when a node is gone", () => {
    expect(settle(ix, "GONE", id("lending"))).toEqual({ focus: "", selected: "" });
    expect(settle(ix, id("lending"), "GONE")).toEqual({ focus: "", selected: "" });
  });
  it("says why nothing is drawn, instead of the last screen's nodes", () => {
    expect(canvasMessage({ graph: false, laidOut: false, thread: true, features: 2 })).toBe("loading the thread");
    expect(canvasMessage({ graph: false, laidOut: false, thread: true, features: 2, error: "boom" })).toBe("boom");
    expect(canvasMessage({ graph: false, laidOut: false, thread: true, features: 0 })).toBe("the graph has no features");
    expect(canvasMessage({ graph: true, laidOut: false, thread: false, features: 2 })).not.toBe("");
    expect(canvasMessage({ graph: true, laidOut: true, thread: false, features: 2 })).toBe("");
  });
  it("gives no earlier question's answer for the question now asked", () => {
    const state = { key: "node:a", data: { name: "a" }, loading: false };
    expect(answerFor(state, "node:a")).toEqual({ data: { name: "a" }, loading: false });
    expect(answerFor(state, "node:b")).toEqual({ loading: true });
    expect(answerFor(state, null)).toEqual({ loading: false });
    expect(answerFor({ key: "x", error: "e", loading: false }, "y").error).toBeUndefined();
  });
  it("draws nodes that cannot be dragged", () => {
    const flow = toFlow(drillGraph(ix, id("lending"), "all"), new Map(), {});
    expect(flow.nodes.every((n) => n.draggable === false)).toBe(true);
  });
});

describe("layout", () => {
  it("lays the drill-in out in layers, the rim above and below", async () => {
    const g = drillGraph(ix, id("catalog.search"), "all", q<Neighbours>("/api/query/neighbours?ref=catalog.search"));
    const pos = await layoutDrill(g);
    expect(pos.size).toBe(g.nodes.length);
    const y = (name: string) => pos.get(id(name))!.y;
    expect(y("lending.loans")).toBeLessThan(y("catalog.search.ranking"));
    expect(y("catalog.search.ranking")).toBeLessThan(y("catalog.model"));
  });
  it("puts the stubs of a system's rim in a row below its components", async () => {
    const g = drillGraph(ix, id("lending"), "architecture", lendingNb);
    const pos = await layoutDrill(g);
    const y = (name: string) => pos.get(id(name))!.y;
    expect(y("catalog")).toBeGreaterThan(y("lending.loans"));
    expect(y("catalog")).toBe(y("mailer"));
    expect(pos.get(id("catalog"))!.x).not.toBe(pos.get(id("mailer"))!.x);
  });
  it("lays the network out with a position for each circle", async () => {
    const g = networkGraph(ix, "", "all");
    const pos = await layoutNetwork(g);
    expect(pos.size).toBe(g.nodes.length);
    expect(new Set([...pos.values()].map((p) => `${p.x},${p.y}`)).size).toBe(g.nodes.length);
  });
});

// ---- the product, the selection, the thread and the labels -------------------

const graphDoc = (file: string): ArchDoc => {
  const a = classifyGraphAnswer(200, readFileSync(new URL(`../testdata/${file}`, import.meta.url), "utf8"));
  if (a.state !== "view") throw new Error(`${file} is not a graph-view document`);
  return a.doc;
};
const engineDoc = graphDoc("game-engine.graph-view.json");
const engineQueries = JSON.parse(readFileSync(new URL("../testdata/game-engine.queries.json", import.meta.url), "utf8")) as Record<string, unknown>;
const engineIx = indexOf(engineDoc);
const FEATURES = ["move-entity", "render-frame", "pause", "frame-trace"].map((f) => `engine.${f}`);
const CANVAS = { width: 1200, height: 800 };
const lendingProduct = q<NodeAnswer>("/api/query/node?ref=PROD-01a27f54-e1b4-7c16-8ac0-73e3b151f328");
const engineProduct = engineQueries["/api/query/node?ref=PROD-01a27fdb-b6d8-7d7f-8ffd-952adceb4b41"] as NodeAnswer;

describe("the product", () => {
  it("is named by the document, outside the nodes", () => {
    expect(doc.product?.name).toBe("lending-desk");
    expect(engineDoc.product?.name).toBe("game-engine");
    expect(doc.nodes.some((n) => n.kind === "product")).toBe(false);
  });
  it("starts the breadcrumb, where the atlas was", () => {
    expect(topLabel(doc)).toBe("lending-desk");
    expect(topLabel(engineDoc)).toBe("game-engine");
    expect(topLabel({ ...doc, product: undefined })).toBe("atlas");
  });
  it("is counted with the nodes", () => {
    expect(nodeCount(doc)).toBe(15);
    expect(nodeCount(engineDoc)).toBe(engineDoc.nodes.length + 1);
    expect(nodeCount({ ...doc, product: undefined })).toBe(14);
  });
  it("shows its name, intent and background in the panel when nothing is selected", () => {
    const s = productSummary(lendingProduct, doc.product!);
    expect(s.name).toBe("lending-desk");
    expect(s.background).toContain("small lending library");
    expect(s.intent).toBeUndefined();
    expect(productSummary({ ...lendingProduct, intent: "Lend books." }, doc.product!).intent).toBe("Lend books.");
    expect(productSummary(engineProduct, engineDoc.product!).background).toContain("small game engine");
  });
  it("breaks the background into paragraphs, and a line break inside one into a space", () => {
    expect(paragraphs("Level one of a small game engine:\none system.\n\nThe rest is beside it.\n")).toEqual(["Level one of a small game engine: one system.", "The rest is beside it."]);
    expect(paragraphs("")).toEqual([]);
    expect(paragraphs(lendingProduct.text!)).toHaveLength(1);
  });
  it("shows the name alone until the program has answered", () => {
    expect(productSummary(undefined, doc.product!)).toEqual({ name: "lending-desk", intent: undefined, background: undefined });
  });
});

describe("where", () => {
  it("names the node's folder, with no line", () => {
    const n = q<NodeAnswer>("/api/query/node?ref=lending");
    expect(n.file).toMatch(/\/node\.json$/);
    expect(whereOf(n)).toBe(n.file.slice(0, n.file.lastIndexOf("/")));
    expect(whereOf(n)).toMatch(/^SYS-[0-9a-f-]+$/);
    expect(whereOf(n)).not.toContain(":");
  });
  it("is the file when it has no folder", () => {
    expect(whereOf({ file: "node.json" })).toBe("node.json");
  });
});

describe("a selection the screen no longer shows", () => {
  const level = (focus: string, quick: "all" | "product" | "architecture" | "decisions" = "all", nb?: Neighbours) => ({ focus, g: drillGraph(ix, focus, quick, nb) });
  it("is kept while the screen shows it", () => {
    const { focus, g } = level(id("lending"), "all", lendingNb);
    expect(keepSelection(ix, g, focus, id("lending.loans"))).toBe(id("lending.loans"));
    // a stub on the rim is on the screen
    expect(keepSelection(ix, g, focus, id("catalog"))).toBe(id("catalog"));
    // the drilled node is in the breadcrumb, and so is what it is in
    expect(keepSelection(ix, g, focus, id("lending"))).toBe(id("lending"));
    expect(keepSelection(ix, g, id("catalog.search"), id("catalog"))).toBe(id("catalog"));
  });
  it("is cleared when a level change leaves it out", () => {
    const { focus, g } = level("");
    expect(keepSelection(ix, g, focus, id("lending.loans"))).toBe("");
    expect(keepSelection(ix, g, focus, id("lending"))).toBe(id("lending"));
  });
  it("is cleared when a quick view leaves it out", () => {
    const product = level("", "product");
    expect(keepSelection(ix, product.g, "", id("use-sqlite"))).toBe("");
    expect(keepSelection(ix, product.g, "", id("lending.borrow-a-book"))).toBe(id("lending.borrow-a-book"));
    const decisions = level("", "decisions");
    expect(keepSelection(ix, decisions.g, "", id("lending"))).toBe(id("lending"));
    expect(keepSelection(ix, decisions.g, "", id("lending.loans"))).toBe("");
    const architecture = level(id("lending"), "architecture");
    expect(keepSelection(ix, architecture.g, id("lending"), id("use-sqlite"))).toBe("");
  });
  it("is cleared when the thread does not touch it", () => {
    const g = threadGraph(ix, q<ThreadAnswer>("/api/query/thread?ref=lending.borrow-a-book"));
    expect(keepSelection(ix, g, "", id("lending.desk"))).toBe("");
    expect(keepSelection(ix, g, "", id("lending.loans"))).toBe(id("lending.loans"));
    expect(keepSelection(ix, g, "", id("lending.borrow-a-book"))).toBe(id("lending.borrow-a-book"));
  });
  it("is left alone while there is nothing to compare with, and when nothing is selected", () => {
    expect(keepSelection(ix, undefined, "", id("lending.loans"))).toBe(id("lending.loans"));
    expect(keepSelection(ix, drillGraph(ix, "", "all"), "", "")).toBe("");
  });
  it("lists what the screen shows", () => {
    const shown = shownIds(ix, id("catalog.search"), drillGraph(ix, id("catalog.search"), "all", q<Neighbours>("/api/query/neighbours?ref=catalog.search")))!;
    expect([...shown].map((i) => ix.byId.get(i)?.name).sort()).toEqual(["catalog", "catalog.model", "catalog.search", "catalog.search.ranking", "lending.loans"]);
    expect(shownIds(ix, "", undefined)).toBeUndefined();
  });
  it("is brought into view when the panel opens it from elsewhere", () => {
    const at = { screen: "drill-in" as const, quick: "all" as const, focus: "" };
    const atlas = drillGraph(ix, "", "all");
    // on the screen: nothing moves
    expect(reveal(ix, id("lending"), at, atlas)).toEqual(at);
    // on another level: the level that draws it
    expect(reveal(ix, id("lending.loans"), at, atlas)).toEqual({ ...at, focus: id("lending") });
    expect(reveal(ix, id("catalog.search.ranking"), at, atlas)).toEqual({ ...at, focus: id("catalog.search") });
    // in a quick view that leaves it out: all of them
    const product = drillGraph(ix, "", "product");
    expect(reveal(ix, id("use-sqlite"), { ...at, quick: "product" }, product)).toEqual(at);
    // in the thread, when the thread does not touch it: the drill-in
    const thread = threadGraph(ix, q<ThreadAnswer>("/api/query/thread?ref=lending.borrow-a-book"));
    expect(reveal(ix, id("lending.desk"), { ...at, screen: "thread" }, thread)).toEqual({ ...at, focus: id("lending") });
    expect(reveal(ix, id("lending.loans"), { ...at, screen: "thread" }, thread)).toEqual({ ...at, screen: "thread" });
  });
});

describe("the thread opens readable", () => {
  const threads = FEATURES.map((f) => ({ f, answer: engineQueries[`/api/query/thread?ref=${f}`] as ThreadAnswer }));
  const lending = threadGraph(ix, q<ThreadAnswer>("/api/query/thread?ref=lending.borrow-a-book"), CANVAS.width);
  const fits = (g: ReturnType<typeof threadGraph>) => {
    const pos = laneLayout(g);
    return { pos, zoom: fitZoom(boundsOf(g, pos), CANVAS, THREAD_FIT) };
  };
  it("is readable on the lending desk", () => {
    expect(fits(lending).zoom).toBeGreaterThanOrEqual(READABLE_ZOOM);
  });
  for (const { f, answer } of threads) {
    it(`puts every node of ${f} on screen at a size where names can be read`, () => {
      const g = threadGraph(engineIx, answer, CANVAS.width);
      const { pos, zoom } = fits(g);
      expect(zoom).toBeGreaterThanOrEqual(READABLE_ZOOM);
      // every node of the thread is placed, and inside its lane's band
      const boxes = g.nodes.filter((n) => n.shape !== "lane");
      expect(boxes.length).toBeGreaterThan(1);
      const b = boundsOf(g, pos);
      for (const n of boxes) {
        const p = pos.get(n.id)!;
        expect(p.x).toBeGreaterThanOrEqual(b.x);
        expect(p.x + n.w).toBeLessThanOrEqual(b.x + b.width);
        expect(p.y + n.h).toBeLessThanOrEqual(b.y + b.height);
        const band = pos.get(`lane:${laneOf(engineIx.byId.get(n.id)!)}`);
        expect(band).toBeDefined();
      }
      // no two nodes cover each other
      for (const a of boxes) {
        for (const c of boxes) {
          if (a.id >= c.id) continue;
          const pa = pos.get(a.id)!;
          const pc = pos.get(c.id)!;
          const apart = pa.x + a.w <= pc.x || pc.x + c.w <= pa.x || pa.y + a.h <= pc.y || pc.y + c.h <= pa.y;
          expect(apart).toBe(true);
        }
      }
      // the size fits the canvas in height too
      expect(b.height * zoom).toBeLessThanOrEqual(CANVAS.height);
    });
  }
  it("wraps a lane that is wider than the canvas into rows, in order", () => {
    const g = threadGraph(engineIx, threads[0].answer, CANVAS.width);
    const pos = laneLayout(g);
    const comps = g.nodes.filter((n) => n.lane === g.lanes.length - 1 && n.shape !== "lane");
    const ys = new Set(comps.map((n) => pos.get(n.id)!.y));
    expect(ys.size).toBeGreaterThan(1);
    // a wide canvas keeps one row
    const wide = threadGraph(engineIx, threads[0].answer, 5000);
    expect(new Set(wide.nodes.filter((n) => n.lane === wide.lanes.length - 1 && n.shape !== "lane").map((n) => laneLayout(wide).get(n.id)!.y)).size).toBe(1);
  });
});

describe("the drawing opens fitted to the canvas", () => {
  it("fills the canvas with a small level instead of sitting small in it", async () => {
    for (const [index, focus] of [[ix, ""], [engineIx, ""]] as const) {
      const g = drillGraph(index, focus, "all");
      const pos = await layoutDrill(g);
      const zoom = fitZoom(boundsOf(g, pos), CANVAS, FIT_VIEW);
      expect(FIT_VIEW.maxZoom).toBeGreaterThan(1);
      expect(zoom).toBeGreaterThan(1);
    }
  });
  it("shrinks a large one to fit, and never below what the page can zoom to", () => {
    expect(fitZoom({ x: 0, y: 0, width: 4000, height: 300 }, CANVAS, FIT_VIEW)).toBeLessThan(0.4);
    expect(fitZoom({ x: 0, y: 0, width: 4000000, height: 300 }, CANVAS, FIT_VIEW)).toBe(FIT_VIEW.minZoom);
    expect(fitZoom({ x: 0, y: 0, width: 10, height: 10 }, CANVAS, FIT_VIEW)).toBe(FIT_VIEW.maxZoom);
  });
});

describe("the labels of edges", () => {
  const overlap = (a: { x: number; y: number; width: number; height: number }, b: typeof a) =>
    a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;
  const checkLabels = (g: VGraph, pos: Map<string, { x: number; y: number }>) => {
    const at = placeLabels(g, pos);
    const rects = g.edges.flatMap((e) => (at.has(e.id) ? [{ e, r: labelRect(e.label!, at.get(e.id)!) }] : []));
    expect(rects.length).toBe(g.edges.filter((e) => e.label).length);
    for (const a of rects) {
      for (const b of rects) if (a.e.id < b.e.id) expect(overlap(a.r, b.r), `${a.e.label} and ${b.e.label}`).toBe(false);
      for (const n of g.nodes) {
        const p = pos.get(n.id);
        if (n.shape !== "lane" && p) expect(overlap(a.r, { x: p.x, y: p.y, width: n.w, height: n.h }), `${a.e.label} over ${n.label}`).toBe(false);
      }
    }
  };
  it("are not drawn over each other in the thread, on both examples", () => {
    for (const f of FEATURES) {
      const g = threadGraph(engineIx, engineQueries[`/api/query/thread?ref=${f}`] as ThreadAnswer, CANVAS.width);
      checkLabels(g, laneLayout(g));
    }
    const g = threadGraph(ix, q<ThreadAnswer>("/api/query/thread?ref=lending.borrow-a-book"), CANVAS.width);
    checkLabels(g, laneLayout(g));
  });
  it("are not drawn over each other or a node in the drill-in", async () => {
    for (const [index, focus, nbPath] of [
      [engineIx, "", undefined],
      [engineIx, engineIx.byName.get("engine")!.id, undefined],
      [engineIx, engineIx.byName.get("engine.ecs")!.id, undefined],
      [ix, "", undefined],
      [ix, id("lending"), "/api/query/neighbours?ref=lending"],
    ] as const) {
      const g = drillGraph(index, focus, "all", nbPath ? q<Neighbours>(nbPath) : undefined);
      checkLabels(g, await layoutDrill(g));
    }
  });
  it("keep every term of a pair in the one label of its edge", () => {
    const e = edgesAmong(engineDoc, new Set([engineIx.byName.get("engine.ecs")!.id, engineIx.byName.get("engine.ecs.storage")!.id]));
    expect(e).toHaveLength(1);
    expect(e[0].label).toBe("read-component, write-component");
    const g = threadGraph(engineIx, engineQueries["/api/query/thread?ref=engine.move-entity"] as ThreadAnswer, CANVAS.width);
    const pairs = g.edges.map((x) => `${x.source}>${x.target}`);
    expect(new Set(pairs).size).toBe(pairs.length);
  });
  it("go to the drawn edge as the place its label is written", () => {
    const g = threadGraph(engineIx, engineQueries["/api/query/thread?ref=engine.move-entity"] as ThreadAnswer, CANVAS.width);
    const flow = toFlow(g, laneLayout(g), {});
    const labelled = flow.edges.filter((e) => e.label);
    expect(labelled.length).toBeGreaterThan(0);
    for (const e of labelled) expect((e.data as { labelAt?: { x: number; y: number } }).labelAt).toBeDefined();
    const net = networkGraph(ix, "", "all");
    expect(toFlow(net, new Map(), { network: true }).edges.every((e) => e.label === undefined && (e.data as { labelAt?: unknown }).labelAt === undefined)).toBe(true);
  });
});
