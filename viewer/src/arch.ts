// The document `forma serve` answers to GET /api/graph, the answers of its
// queries, and the pure transforms from them to what the page draws. The
// program decides everything about the graph (levels, depths, roll-ups,
// threads, queues); this file only reads those answers, filters them to a
// view and shapes them as nodes and edges.
import type { Edge, MarkerType, Node } from "@xyflow/react";

export const ARCH_FORMAT = "graph-view";
export const ARCH_VERSION = 1;

export type EvalStatus = "pass" | "fail" | "unknown";
export interface EvalCounts {
  pass: number;
  fail: number;
  skip: number;
  stale: number;
  /** How many of the stale results said fail; they are counted in `stale` too. */
  stale_fail: number;
  unknown: number;
}
export interface EvalRollup {
  status: EvalStatus;
  total: number;
  counts: EvalCounts;
}
/** What is inside a node: the roll-up of its descendants, as the program computes it. */
export interface Inside {
  status: "pass" | "fail" | "stale" | "unknown";
  counts: EvalCounts;
  /** Dotted names of the descendants whose own roll-up is fail, in graph order. */
  failing: string[];
  /** Same for stale. */
  stale: string[];
  /** Dotted names of the descendants with a stale result that said fail, in graph order. */
  stale_failing: string[];
}
export interface ArchNode {
  id: string;
  short: string;
  name: string;
  kind: string;
  parent: string;
  system: string;
  level: number | null;
  depth: number | null;
  audience?: string;
  class?: string;
  state?: string;
  status?: string;
  flagged: boolean;
  evals: EvalRollup;
  /** Present only on a node that has nodes nested in it. */
  inside?: Inside;
}
export interface Use {
  name: string;
  access?: string;
}
export interface ArchEdge {
  from: string;
  to: string;
  kind: string;
  uses?: Use[];
  superseded?: boolean;
}
/** The root of the graph, named beside the nodes, which do not include it. */
export interface ArchProduct {
  id: string;
  short: string;
  name: string;
}
export interface ArchDoc {
  forma: typeof ARCH_FORMAT;
  version: number;
  hash: string;
  /** Absent from a server that does not name it. */
  product?: ArchProduct;
  nodes: ArchNode[];
  edges: ArchEdge[];
}
export interface ArchProblem {
  file: string;
  line: number;
  col: number;
  severity: string;
  code: string;
  message: string;
}

/** What asking the server for the graph came to. */
export type Answer =
  | { state: "view"; doc: ArchDoc }
  | { state: "refused"; message: string; problems: ArchProblem[] }
  | { state: "error"; message: string }
  | { state: "none" };

/**
 * Reads the answer to GET api/graph. What is not the server's (no route, a
 * page of another server, another document) is "none", and the page then
 * behaves as it does without a server. A failure the server reports (a 500,
 * say) is "error", with its message, and a graph with lint errors (409) is
 * "refused".
 */
export function classifyGraphAnswer(status: number, text: string): Answer {
  let body: unknown;
  try {
    body = JSON.parse(text);
  } catch {
    return { state: "none" };
  }
  if (typeof body !== "object" || body === null) return { state: "none" };
  const b = body as Record<string, unknown>;
  if (status === 409 && Array.isArray(b.problems)) {
    return {
      state: "refused",
      message: typeof b.error === "string" ? b.error : "the graph has errors",
      problems: b.problems as ArchProblem[],
    };
  }
  if (status === 404) return { state: "none" };
  if (status !== 200) {
    return { state: "error", message: typeof b.error === "string" ? b.error : `the server answered ${status}` };
  }
  if (b.forma !== ARCH_FORMAT) return { state: "none" };
  if (b.version !== ARCH_VERSION) {
    return { state: "refused", message: `graph-view version ${String(b.version)}: this page reads version ${ARCH_VERSION}`, problems: [] };
  }
  if (!Array.isArray(b.nodes) || !Array.isArray(b.edges)) {
    return { state: "refused", message: "the graph-view document has no nodes or edges", problems: [] };
  }
  return { state: "view", doc: body as ArchDoc };
}

// ---- answers of the queries --------------------------------------------

export interface Ref {
  id: string;
  short: string;
  kind: string;
  name: string;
}
export interface EdgeRef extends Ref {
  uses: Use[];
}
export interface Neighbours {
  node: Ref;
  requires: EdgeRef[];
  required_by: EdgeRef[];
}
export interface Step extends Ref {
  system?: string;
  depth: number;
}
export interface ThreadAnswer {
  feature: Ref;
  components: Step[];
}
export interface DependentsAnswer {
  component: Ref;
  features: Step[];
}
export interface NodeAnswer extends Ref {
  parent: Ref | null;
  system?: string;
  file: string;
  line: number;
  col: number;
  intent?: string;
  text?: string;
  audience?: string;
  class?: string;
  state?: string;
  flagged: boolean;
  pattern?: string;
  pattern_version?: string;
  status?: string;
  undo?: string;
  minted_at: string;
  children: Ref[];
  requires: number;
  required_by: number;
  evals: Record<string, number>;
}
export interface EvalItem {
  id: string;
  kind: string;
  text: string;
  subject?: string;
  under?: string;
  file: string;
  line: number;
  status: string;
  stale: boolean;
  result?: { detail?: string; measured?: string };
}
export interface EvalsAnswer {
  node: Ref;
  evals: EvalItem[];
}
export interface QueueItem extends Ref {
  status: string;
  system?: string;
  about: string[];
  intent?: string;
  undo?: string;
  minted_at: string;
  file: string;
  line: number;
}
export interface QueueAnswer {
  system?: string;
  queue: QueueItem[];
}
export interface Note {
  id: number;
  node: string;
  text: string;
  at: string;
  orphaned: boolean;
}

// ---- the document, indexed ----------------------------------------------

export const RECORD_KINDS = new Set(["decision", "proposal", "question"]);
export const isRecord = (n: ArchNode) => RECORD_KINDS.has(n.kind);
export const isFeature = (n: ArchNode) => n.kind === "feature";
/** A node a dependents query answers for: neither a feature nor a record. */
export const isComponent = (n: ArchNode) => !isRecord(n) && !isFeature(n);

export interface Index {
  doc: ArchDoc;
  byId: Map<string, ArchNode>;
  byName: Map<string, ArchNode>;
  children: Map<string, ArchNode[]>;
}

export function indexOf(doc: ArchDoc): Index {
  const byId = new Map<string, ArchNode>();
  const byName = new Map<string, ArchNode>();
  const children = new Map<string, ArchNode[]>();
  for (const n of doc.nodes) {
    byId.set(n.id, n);
    byName.set(n.name, n);
    const list = children.get(n.parent) ?? [];
    list.push(n);
    children.set(n.parent, list);
  }
  return { doc, byId, byName, children };
}

/** The last segment of a dotted name, which is what a box says. */
export const shortName = (n: { name: string }) => n.name.slice(n.name.lastIndexOf(".") + 1);

/** What the first crumb says: the product's name, or "atlas" from a server that names none. */
export const topLabel = (doc: ArchDoc): string => doc.product?.name ?? "atlas";

/** The nodes of the graph, the product included. */
export const nodeCount = (doc: ArchDoc): number => doc.nodes.length + (doc.product ? 1 : 0);

export interface ProductSummary {
  name: string;
  intent?: string;
  background?: string;
}

/** What the panel says with nothing selected: the product's name, and what the node query answers of its intent and background. */
export function productSummary(a: Pick<NodeAnswer, "intent" | "text"> | undefined, product: ArchProduct): ProductSummary {
  return { name: product.name, intent: a?.intent || undefined, background: a?.text || undefined };
}

/** The paragraphs of a prose file: blank lines divide them, and a line break inside one is a space. */
export function paragraphs(text: string): string[] {
  return text
    .split(/\n[ \t]*\n/)
    .map((p) => p.replace(/\s*\n\s*/g, " ").trim())
    .filter((p) => p !== "");
}

/** Where a node lives: its folder in the graph, not the manifest and a line of it. */
export function whereOf(a: { file: string }): string {
  const slash = a.file.lastIndexOf("/");
  return slash < 0 ? a.file : a.file.slice(0, slash);
}

/** The node and its parents, nearest last: where a breadcrumb leads. "" is the top, the product. */
export function breadcrumb(ix: Index, focus: string): ArchNode[] {
  const path: ArchNode[] = [];
  for (let n = ix.byId.get(focus); n; n = ix.byId.get(n.parent)) path.unshift(n);
  return path;
}

/** Whether a node is inside another, at any depth (a node is not inside itself). */
export function inside(ix: Index, id: string, ancestor: string): boolean {
  for (let n = ix.byId.get(id)?.parent; n; n = ix.byId.get(n)?.parent) {
    if (n === ancestor) return true;
  }
  return false;
}

// ---- colours -------------------------------------------------------------

export type EvalClass = "pass" | "fail" | "stale" | "unknown" | "none";

/**
 * The colour class of a roll-up: fail wins, then stale, then the program's
 * own status; a node with no evals has none.
 */
export function evalClass(e: EvalRollup): EvalClass {
  if (e.total === 0) return "none";
  if (e.counts.fail > 0 || e.status === "fail") return "fail";
  if (e.counts.stale > 0) return "stale";
  return e.status === "pass" ? "pass" : "unknown";
}

export const EVAL_LEGEND: { class: EvalClass; text: string }[] = [
  { class: "pass", text: "every eval passes" },
  { class: "fail", text: "an eval fails" },
  { class: "stale", text: "a result is of an older graph" },
  { class: "unknown", text: "not run yet, or skipped" },
  { class: "none", text: "no evals" },
];

/**
 * The mark a node wears for a stale result that said fail, on its own evals:
 * its fill stays amber, the mark is red. Undefined when there is none.
 */
export interface StaleFailMark {
  text: string;
  title: string;
}

export function staleFailMark(n: { evals: EvalRollup }): StaleFailMark | undefined {
  const k = n.evals.counts.stale_fail;
  if (!(k > 0)) return undefined;
  return { text: "failed before", title: `${k} ${k === 1 ? "result" : "results"} failed on an older graph` };
}

/** The status tag of an eval in the side panel: a stale result that said fail keeps a red `was fail` beside `stale`. */
export interface EvalTag {
  class: EvalClass;
  text: string;
  wasFail: boolean;
}

export function evalTag(e: { status: string; stale: boolean }): EvalTag {
  if (e.stale) return { class: "stale", text: "stale", wasFail: e.status === "fail" };
  return { class: e.status === "unknown" || e.status === "skip" ? "unknown" : (e.status as EvalClass), text: e.status, wasFail: false };
}

/** The mark a node wears for what fails or is stale inside it; its own colour is not touched. */
export interface InsideMark {
  class: "fail" | "stale" | "stale-fail";
  /** The badge text. */
  text: string;
  /** The tooltip: the names. */
  title: string;
}

/**
 * The badge of a node whose inside fails or is stale, or undefined: the
 * program's `inside.status` decides, the page only words it. A stale inside
 * where a result failed on an older graph reads "stale fail inside", red on
 * amber; "N failing inside" still wins over it.
 */
export function insideMark(n: { inside?: Inside }): InsideMark | undefined {
  const in_ = n.inside;
  if (!in_) return undefined;
  if (in_.status === "fail") {
    const k = in_.failing.length || in_.counts.fail;
    return { class: "fail", text: `${k} failing inside`, title: in_.failing.length ? `failing inside: ${in_.failing.join(", ")}` : "failing inside" };
  }
  if (in_.status === "stale") {
    if (in_.stale_failing.length > 0 || in_.counts.stale_fail > 0) {
      return {
        class: "stale-fail",
        text: "stale fail inside",
        title: in_.stale_failing.length ? `stale fail inside: ${in_.stale_failing.join(", ")}` : "stale fail inside",
      };
    }
    return { class: "stale", text: "stale inside", title: in_.stale.length ? `stale inside: ${in_.stale.join(", ")}` : "stale inside" };
  }
  return undefined;
}

export interface InsideLine {
  class: "fail" | "stale" | "stale-fail";
  /** For example "2 failing". */
  label: string;
  names: string[];
}

/** The lines of the side panel's "Inside" entry: the failing names, the stale ones, then those with a stale fail. */
export function insideLines(n: { inside?: Inside }): InsideLine[] {
  const in_ = n.inside;
  if (!in_) return [];
  const out: InsideLine[] = [];
  if (in_.failing.length > 0) out.push({ class: "fail", label: `${in_.failing.length} failing`, names: in_.failing });
  if (in_.stale.length > 0) out.push({ class: "stale", label: `${in_.stale.length} stale`, names: in_.stale });
  if (in_.stale_failing.length > 0) out.push({ class: "stale-fail", label: `${in_.stale_failing.length} failed before`, names: in_.stale_failing });
  return out;
}

export const INSIDE_LEGEND: { class: "fail" | "stale" | "stale-fail"; text: string }[] = [
  { class: "fail", text: "red ring: something inside fails" },
  { class: "stale", text: "amber badge: a result inside is stale" },
  { class: "stale-fail", text: "red mark on amber: failed on an older graph" },
];

export function evalSummary(e: EvalRollup): string {
  if (e.total === 0) return "no evals";
  const parts = (["pass", "fail", "stale", "skip", "unknown"] as const).filter((k) => e.counts[k] > 0).map((k) => `${e.counts[k]} ${k}`);
  return parts.join(", ");
}

const PALETTE = ["#4e79a7", "#f28e2b", "#59a14f", "#b07aa1", "#edc948", "#76b7b2", "#e15759", "#9c755f"];
export const NO_SYSTEM_COLOUR = "#b8b8b8";

/** One colour per system, by the order of the systems' names. */
export function systemColours(doc: ArchDoc): Map<string, string> {
  const names = doc.nodes.filter((n) => n.kind === "system").map((n) => n.name).sort();
  return new Map(names.map((name, i) => [name, PALETTE[i % PALETTE.length]]));
}

// ---- what a view draws ---------------------------------------------------

export type Quick = "all" | "product" | "architecture" | "decisions";
export const QUICK_VIEWS: Quick[] = ["all", "product", "architecture", "decisions"];

export interface VNode {
  id: string;
  label: string;
  sub: string;
  kind: string;
  system: string;
  evals: EvalClass;
  /** The mark for what fails or is stale inside the node. */
  inside?: InsideMark;
  /** The red mark for a stale result that said fail on the node's own evals. */
  staleFail?: StaleFailMark;
  shape: "box" | "circle" | "lane";
  w: number;
  h: number;
  drillable: boolean;
  /** A neighbour of the drilled node, drawn on the rim: above when it requires, below when it is required. */
  rim?: "above" | "below";
  /** Shown for what it is about, not part of the view's own set. */
  context?: boolean;
  colour?: string;
  lane?: number;
}
export interface VEdge {
  id: string;
  source: string;
  target: string;
  label?: string;
  kind: string;
  dashed?: boolean;
}
export interface VGraph {
  nodes: VNode[];
  edges: VEdge[];
}

export const BOX_WIDTH = 190;
export const BOX_HEIGHT = 56;

export function usesLabel(uses: Use[] | undefined): string | undefined {
  if (!uses || uses.length === 0) return undefined;
  return uses.map((u) => (u.access ? `${u.name} (${u.access})` : u.name)).join(", ");
}

/**
 * The edges of the document between nodes of a set, one per pair and kind
 * with the names of every line merged. `kinds` limits which are kept; a
 * superseded-by edge is dropped when its inverse is there to draw.
 */
export function edgesAmong(doc: ArchDoc, ids: Set<string>, kinds?: string[]): VEdge[] {
  const seen = new Set(doc.edges.map((e) => `${e.from}>${e.to}:${e.kind}`));
  const out = new Map<string, VEdge & { uses: Use[] }>();
  for (const e of doc.edges) {
    if (!ids.has(e.from) || !ids.has(e.to) || e.from === e.to) continue;
    if (kinds && !kinds.includes(e.kind)) continue;
    if (e.kind === "superseded-by" && seen.has(`${e.to}>${e.from}:supersedes`)) continue;
    const id = `${e.from}>${e.to}:${e.kind}`;
    const cur = out.get(id) ?? { id, source: e.from, target: e.to, kind: e.kind, dashed: e.kind !== "requires", uses: [] };
    for (const u of e.uses ?? []) if (!cur.uses.some((x) => x.name === u.name && x.access === u.access)) cur.uses.push(u);
    out.set(id, cur);
  }
  return [...out.values()].map(({ uses, ...e }) => ({ ...e, label: usesLabel(uses) }));
}

const visible = (n: ArchNode, quick: Quick) => quick !== "architecture" || isComponent(n);

/** Whether drilling into a node shows anything: it has children the view would draw. */
export function drillable(ix: Index, n: ArchNode, quick: Quick): boolean {
  if (quick === "product" || quick === "decisions") return false;
  return (ix.children.get(n.id) ?? []).some((c) => visible(c, quick));
}

/**
 * The nodes of a view. A level (the atlas when `focus` is "") shows the
 * children of the drilled node. The product view is the product features and
 * the systems they touch, and the decisions view the records and what they
 * are about, wherever they sit.
 */
export function levelView(ix: Index, focus: string, quick: Quick): { nodes: ArchNode[]; context: ArchNode[] } {
  const kids = ix.children.get(focus) ?? [];
  switch (quick) {
    case "all":
      return { nodes: kids, context: [] };
    case "architecture":
      return { nodes: kids.filter(isComponent), context: [] };
    case "product": {
      const features = ix.doc.nodes.filter((n) => isFeature(n) && n.audience === "product");
      const systems = new Set<string>();
      for (const f of features) {
        if (f.system) systems.add(f.system);
        for (const e of ix.doc.edges) {
          const to = e.from === f.id && e.kind === "requires" ? ix.byId.get(e.to) : undefined;
          if (to?.system) systems.add(to.system);
        }
      }
      const sys = ix.doc.nodes.filter((n) => n.kind === "system" && systems.has(n.name));
      return { nodes: [...sys, ...features], context: [] };
    }
    case "decisions": {
      const records = ix.doc.nodes.filter(isRecord);
      const ids = new Set(records.map((r) => r.id));
      const context: ArchNode[] = [];
      for (const e of ix.doc.edges) {
        if (!ids.has(e.from) || e.kind !== "about") continue;
        const to = ix.byId.get(e.to);
        if (to && !ids.has(to.id) && !context.includes(to)) context.push(to);
      }
      return { nodes: records, context };
    }
  }
}

function vnode(ix: Index, n: ArchNode, quick: Quick, extra: Partial<VNode> = {}): VNode {
  return {
    id: n.id,
    label: shortName(n),
    sub: `${n.kind} · ${evalSummary(n.evals)}`,
    kind: n.kind,
    system: n.system,
    evals: evalClass(n.evals),
    inside: insideMark(n),
    staleFail: staleFailMark(n),
    shape: "box",
    w: BOX_WIDTH,
    h: BOX_HEIGHT,
    drillable: drillable(ix, n, quick),
    ...extra,
  };
}

/** Edges of a view: derived ones where the view is not the level. */
function viewEdges(ix: Index, ids: Set<string>, quick: Quick): VEdge[] {
  switch (quick) {
    case "all":
      return edgesAmong(ix.doc, ids);
    case "architecture":
      return edgesAmong(ix.doc, ids, ["requires"]);
    case "decisions":
      return edgesAmong(ix.doc, ids, ["about", "supersedes", "superseded-by", "cites"]);
    case "product": {
      // a feature touches the system it is in and the systems of what it requires
      const out: VEdge[] = [];
      for (const f of ix.doc.nodes.filter((n) => ids.has(n.id) && isFeature(n))) {
        const touched = new Set<string>(f.system ? [f.system] : []);
        for (const e of ix.doc.edges) {
          const to = e.from === f.id && e.kind === "requires" ? ix.byId.get(e.to) : undefined;
          if (to?.system) touched.add(to.system);
        }
        for (const name of [...touched].sort()) {
          const sys = ix.byName.get(name);
          if (sys && ids.has(sys.id)) out.push({ id: `${f.id}>${sys.id}:touches`, source: f.id, target: sys.id, kind: "touches" });
        }
      }
      return out;
    }
  }
}

/**
 * The rim of a drilled node: its neighbours, from the neighbours query, as
 * stubs, and the edges from what is drawn to the stub that is the far end or
 * contains it.
 */
export function rimOf(ix: Index, focus: string, shown: Set<string>, nb: Neighbours | undefined): { nodes: VNode[]; edges: VEdge[] } {
  if (!nb || focus === "") return { nodes: [], edges: [] };
  const stubs = new Map<string, { ref: EdgeRef; rim: "above" | "below" }>();
  for (const r of nb.required_by) if (!shown.has(r.id) && r.id !== focus) stubs.set(r.id, { ref: r, rim: "above" });
  for (const r of nb.requires) if (!shown.has(r.id) && r.id !== focus && !stubs.has(r.id)) stubs.set(r.id, { ref: r, rim: "below" });
  const nodes: VNode[] = [...stubs.values()].map(({ ref, rim }) => {
    const n = ix.byId.get(ref.id);
    const uses = usesLabel(ref.uses);
    return {
      id: ref.id,
      label: n ? shortName(n) : ref.name,
      sub: [ref.kind, uses].filter(Boolean).join(" · "),
      kind: ref.kind,
      system: n?.system ?? "",
      evals: n ? evalClass(n.evals) : "none",
      inside: n ? insideMark(n) : undefined,
      staleFail: n ? staleFailMark(n) : undefined,
      shape: "box" as const,
      w: BOX_WIDTH,
      h: BOX_HEIGHT,
      drillable: false,
      rim,
    };
  });
  const stubOf = (id: string): string | undefined => {
    for (let n = ix.byId.get(id); n; n = ix.byId.get(n.parent)) if (stubs.has(n.id)) return n.id;
    return undefined;
  };
  // the directly shown node that is, or contains, a node: the end an edge is drawn at
  const shownOf = (id: string): string | undefined => {
    for (let n = ix.byId.get(id); n; n = ix.byId.get(n.parent)) if (shown.has(n.id)) return n.id;
    return undefined;
  };
  const edges = new Map<string, VEdge & { uses: Use[] }>();
  for (const e of ix.doc.edges) {
    if (e.kind !== "requires") continue;
    const from = shownOf(e.from);
    const to = shownOf(e.to);
    if ((from === undefined) === (to === undefined)) continue;
    const outgoing = from !== undefined;
    const far = stubOf(outgoing ? e.to : e.from);
    if (!far) continue;
    const source = outgoing ? from : far;
    const target = outgoing ? far : to!;
    const id = `${source}>${target}:requires`;
    const cur = edges.get(id) ?? { id, source, target, kind: "requires", uses: [] };
    for (const u of e.uses ?? []) if (!cur.uses.some((x) => x.name === u.name && x.access === u.access)) cur.uses.push(u);
    edges.set(id, cur);
  }
  return { nodes, edges: [...edges.values()].map(({ uses, ...e }) => ({ ...e, label: usesLabel(uses) })) };
}

/** The drill-in screen: one level as boxes, with the rim of the drilled node. */
export function drillGraph(ix: Index, focus: string, quick: Quick, nb?: Neighbours): VGraph {
  const { nodes, context } = levelView(ix, focus, quick);
  const ids = new Set([...nodes, ...context].map((n) => n.id));
  const rim = quick === "all" || quick === "architecture" ? rimOf(ix, focus, ids, nb) : { nodes: [], edges: [] };
  return {
    nodes: [
      ...nodes.map((n) => vnode(ix, n, quick)),
      ...context.map((n) => vnode(ix, n, quick, { context: true, drillable: false })),
      ...rim.nodes,
    ],
    edges: [...viewEdges(ix, ids, quick), ...rim.edges],
  };
}

/**
 * The network screen: the same level as circles, sized by how many lines
 * meet at them and coloured by system.
 */
export function networkGraph(ix: Index, focus: string, quick: Quick): VGraph {
  const g = drillGraph(ix, focus, quick);
  const colours = systemColours(ix.doc);
  const degree = new Map<string, number>();
  for (const e of g.edges) {
    degree.set(e.source, (degree.get(e.source) ?? 0) + 1);
    degree.set(e.target, (degree.get(e.target) ?? 0) + 1);
  }
  return {
    edges: g.edges.map((e) => ({ ...e, label: undefined })),
    nodes: g.nodes.map((n) => {
      const d = 28 + 8 * Math.min(degree.get(n.id) ?? 0, 6);
      return { ...n, shape: "circle", w: d, h: d, colour: colours.get(n.system) ?? NO_SYSTEM_COLOUR };
    }),
  };
}

// ---- the thread screen ---------------------------------------------------

export const LANE_NAMES = ["feature", "context", "systems", "components"];
export const LANE_HEIGHT = 130;
export const LANE_GAP = 30;
export const LANE_LABEL = 120;
/** The space between two rows of boxes of one lane. */
export const ROW_GAP = 30;
const LANE_PAD = (LANE_HEIGHT - LANE_GAP - BOX_HEIGHT) / 2;
const SLOT = BOX_WIDTH + 40;

/**
 * The smallest zoom at which a box's name is still readable (13px text at
 * 0.8 is 10px). The thread wraps a lane into rows, so it can open at no less.
 */
export const READABLE_ZOOM = 0.8;
/** How the thread is fitted to its canvas: a lane never gets wider than the canvas shows at a readable zoom. */
export const THREAD_FIT = { padding: 0.05, minZoom: 0.1, maxZoom: 1.5 };
/** How the other screens are fitted: a small level fills the canvas up to this zoom. */
export const FIT_VIEW = { padding: 0.1, minZoom: 0.1, maxZoom: 1.5 };
/** The canvas width assumed before the page has measured its canvas. */
export const DEFAULT_CANVAS_WIDTH = 1200;

/** How many boxes a row of a lane holds for a canvas of this width, so that the row fits at a readable zoom. */
export function perRowFor(width: number): number {
  const room = width / (1 + 2 * THREAD_FIT.padding) / READABLE_ZOOM - LANE_LABEL - 20;
  return Math.max(1, Math.floor(room / SLOT));
}

const laneInner = (rows: number) => 2 * LANE_PAD + rows * BOX_HEIGHT + (rows - 1) * ROW_GAP;

/** The lane of a node is the level the program gives it; a feature has none and has its own lane. */
export const laneOf = (n: ArchNode): number => Math.min(Math.max(n.level ?? 0, 0), LANE_NAMES.length - 1);

export interface ThreadGraph extends VGraph {
  lanes: string[];
  /** How many boxes a row holds before the lane goes on in a row below. */
  perRow: number;
  /** For each lane, the top of its band and its height. */
  bands: { top: number; height: number }[];
}

/**
 * The thread of one feature as lanes: the feature, the nodes outside the
 * system, the systems and the components. Only what the thread touches is
 * drawn: the components the query lists, the feature, and the systems those
 * are in. A lane wider than the canvas goes on in rows below, so that the
 * thread opens at a zoom where every name can be read.
 */
export function threadGraph(ix: Index, thread: ThreadAnswer, width: number = DEFAULT_CANVAS_WIDTH): ThreadGraph {
  const members = new Map<string, ArchNode>();
  const add = (n: ArchNode | undefined) => n && members.set(n.id, n);
  const feature = ix.byId.get(thread.feature.id);
  add(feature);
  for (const s of thread.components) {
    const n = ix.byId.get(s.id);
    add(n);
    if (n?.system && n.kind !== "system") add(ix.byName.get(n.system));
  }
  if (feature?.system) add(ix.byName.get(feature.system));
  const ids = new Set(members.keys());
  const lanesUsed = [...new Set([0, ...[...members.values()].map(laneOf)])].sort();
  const rows = lanesUsed.map((lane) => ({
    lane,
    nodes: [...members.values()].filter((n) => laneOf(n) === lane).sort((a, b) => a.system.localeCompare(b.system) || a.name.localeCompare(b.name)),
  }));
  const perRow = perRowFor(width);
  const widest = Math.min(perRow, Math.max(...rows.map((r) => r.nodes.length)));
  const bandW = LANE_LABEL + widest * SLOT + 20;
  const nodes: VNode[] = [];
  const bands: { top: number; height: number }[] = [];
  let top = 0;
  rows.forEach((row, ri) => {
    const height = laneInner(Math.ceil(row.nodes.length / perRow));
    bands.push({ top, height });
    top += height + LANE_GAP;
    nodes.push({
      id: `lane:${row.lane}`,
      label: LANE_NAMES[row.lane],
      sub: "",
      kind: "lane",
      system: "",
      evals: "none",
      shape: "lane",
      w: bandW,
      h: height,
      drillable: false,
      lane: ri,
    });
    for (const n of row.nodes) {
      nodes.push(vnode(ix, n, "all", { drillable: false, lane: ri, sub: `${n.kind}${n.system && n.kind !== "system" ? ` · ${n.system}` : ""} · ${evalSummary(n.evals)}` }));
    }
  });
  return { nodes, edges: edgesAmong(ix.doc, ids, ["requires"]), lanes: rows.map((r) => LANE_NAMES[r.lane]), perRow, bands };
}

/** Places a thread's nodes: each in its lane's rows, a row centred, in order. */
export function laneLayout(g: ThreadGraph): Positions {
  const pos: Positions = new Map();
  const widest = Math.min(g.perRow, Math.max(0, ...g.lanes.map((_, i) => g.nodes.filter((n) => n.lane === i && n.shape !== "lane").length)));
  const count = new Map<number, number>();
  for (const n of g.nodes) if (n.shape !== "lane" && n.lane !== undefined) count.set(n.lane, (count.get(n.lane) ?? 0) + 1);
  const seen = new Map<number, number>();
  for (const n of g.nodes) {
    const lane = n.lane ?? 0;
    const band = g.bands[lane];
    if (n.shape === "lane") {
      pos.set(n.id, { x: 0, y: band.top });
      continue;
    }
    const i = seen.get(lane) ?? 0;
    seen.set(lane, i + 1);
    const row = Math.floor(i / g.perRow);
    const inRow = Math.min(g.perRow, (count.get(lane) ?? 0) - row * g.perRow);
    const offset = ((widest - inRow) * SLOT) / 2;
    pos.set(n.id, { x: LANE_LABEL + offset + (i % g.perRow) * SLOT + 10, y: band.top + LANE_PAD + row * (BOX_HEIGHT + ROW_GAP) });
  }
  return pos;
}

// ---- fitting and labels ----------------------------------------------------

export type Positions = Map<string, { x: number; y: number }>;
export interface Rect {
  x: number;
  y: number;
  width: number;
  height: number;
}

/** The box that holds every node of a graph at its position. */
export function boundsOf(g: VGraph, pos: Positions): Rect {
  let left = Infinity;
  let top = Infinity;
  let right = -Infinity;
  let bottom = -Infinity;
  for (const n of g.nodes) {
    const p = pos.get(n.id);
    if (!p) continue;
    left = Math.min(left, p.x);
    top = Math.min(top, p.y);
    right = Math.max(right, p.x + n.w);
    bottom = Math.max(bottom, p.y + n.h);
  }
  return left > right ? { x: 0, y: 0, width: 0, height: 0 } : { x: left, y: top, width: right - left, height: bottom - top };
}

/** The zoom at which React Flow's fit puts bounds in a canvas: the same arithmetic, clamped to the zooms the fit allows. */
export function fitZoom(b: Rect, canvas: { width: number; height: number }, fit: { padding: number; minZoom: number; maxZoom: number }): number {
  if (b.width <= 0 || b.height <= 0) return fit.maxZoom;
  const zoom = Math.min(canvas.width / (b.width * (1 + 2 * fit.padding)), canvas.height / (b.height * (1 + 2 * fit.padding)));
  return Math.min(fit.maxZoom, Math.max(fit.minZoom, zoom));
}

export const LABEL_HEIGHT = 18;

/** The room a label takes, centred on a point: its text at 11px and a little padding. */
export function labelRect(text: string, at: { x: number; y: number }): Rect {
  const width = Math.ceil(text.length * 6.4) + 14;
  return { x: at.x - width / 2, y: at.y - LABEL_HEIGHT / 2, width, height: LABEL_HEIGHT };
}

const overlaps = (a: Rect, b: Rect) => a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;
const GROW = 2;
const grown = (r: Rect): Rect => ({ x: r.x - GROW, y: r.y - GROW, width: r.width + 2 * GROW, height: r.height + 2 * GROW });

/** The fractions of an edge a label may sit at: the middle first, then outward. */
const LABEL_STOPS = [0.5, ...Array.from({ length: 8 }, (_, k) => [0.5 - (k + 1) * 0.05, 0.5 + (k + 1) * 0.05]).flat()];

/** How far from the edge a label may be moved, nearest first, when no place on it is free. */
const LABEL_SHIFTS = [0, ...Array.from({ length: 5 }, (_, k) => [(k + 1) * LABEL_HEIGHT, -(k + 1) * LABEL_HEIGHT]).flat()];

/**
 * Where each edge's label goes: on the edge, at the middle if that is free,
 * else at the nearest place along it, or beside it, where it covers neither
 * another label nor a box. The curve is the one React Flow draws from the bottom of the
 * source box to the top of the target box.
 */
export function placeLabels(g: VGraph, pos: Positions): Map<string, { x: number; y: number }> {
  const boxes = g.nodes.filter((n) => n.shape !== "lane" && pos.has(n.id)).map((n): Rect => ({ x: pos.get(n.id)!.x, y: pos.get(n.id)!.y, width: n.w, height: n.h }));
  const byId = new Map(g.nodes.map((n) => [n.id, n]));
  const taken: Rect[] = [];
  const out = new Map<string, { x: number; y: number }>();
  for (const e of g.edges) {
    const a = byId.get(e.source);
    const b = byId.get(e.target);
    const pa = pos.get(e.source);
    const pb = pos.get(e.target);
    if (!e.label || !a || !b || !pa || !pb) continue;
    const sx = pa.x + a.w / 2;
    const sy = pa.y + a.h;
    const tx = pb.x + b.w / 2;
    const ty = pb.y;
    const d = ty - sy;
    const off = d >= 0 ? 0.5 * d : 0.25 * 25 * Math.sqrt(-d);
    const at = (t: number) => {
      const u = 1 - t;
      const y1 = sy + off;
      const y2 = ty - off;
      return { x: u * u * u * sx + 3 * u * u * t * sx + 3 * u * t * t * tx + t * t * t * tx, y: u * u * u * sy + 3 * u * u * t * y1 + 3 * u * t * t * y2 + t * t * t * ty };
    };
    let best: { x: number; y: number } | undefined;
    let fewest = Infinity;
    let rect: Rect | undefined;
    // on the edge first; where no place on it is free, beside it, as near as there is room
    search: for (const dy of LABEL_SHIFTS) {
      for (const t of LABEL_STOPS) {
        const c = at(t);
        const p = { x: c.x, y: c.y + dy };
        const r = labelRect(e.label, p);
        const hits = [...taken, ...boxes].filter((o) => overlaps(grown(r), o)).length;
        if (hits < fewest) {
          fewest = hits;
          best = p;
          rect = r;
        }
        if (hits === 0) break search;
      }
    }
    out.set(e.id, best!);
    taken.push(rect!);
  }
  return out;
}

// ---- impact, relations -----------------------------------------------------

/** The nodes to light for a set of IDs: those and everything they are inside. */
export function lit(ix: Index, ids: Iterable<string>): Set<string> {
  const out = new Set<string>();
  for (const id of ids) {
    for (let n = ix.byId.get(id); n && !out.has(n.id); n = ix.byId.get(n.parent)) out.add(n.id);
  }
  return out;
}

/**
 * What to light when a node is selected: the node, the nodes its impact
 * names (a feature's thread, a component's dependents), everything they are
 * inside and everything inside the selected node. With nothing related,
 * nothing is lit and the screen is not faded.
 */
export function impactLit(ix: Index, selected: string, related: string[]): Set<string> | undefined {
  if (related.length === 0) return undefined;
  const out = lit(ix, [selected, ...related]);
  const stack = [...(ix.children.get(selected) ?? [])];
  while (stack.length > 0) {
    const n = stack.pop()!;
    if (out.has(n.id)) continue;
    out.add(n.id);
    stack.push(...(ix.children.get(n.id) ?? []));
  }
  return out;
}

export interface Relations {
  /** Records whose `about` edge names this node. */
  records: ArchNode[];
  /** For a record, the nodes it is about. */
  about: ArchNode[];
  supersedes: ArchNode[];
  supersededBy: ArchNode[];
  cites: ArchNode[];
}

/** The records on a node and the references of a record, from the document's edges. */
export function relationsOf(ix: Index, id: string): Relations {
  const pick = (f: (e: ArchEdge) => string | undefined): ArchNode[] => {
    const out: ArchNode[] = [];
    for (const e of ix.doc.edges) {
      const other = ix.byId.get(f(e) ?? "");
      if (other && !out.includes(other)) out.push(other);
    }
    return out;
  };
  return {
    records: pick((e) => (e.kind === "about" && e.to === id ? e.from : undefined)),
    about: pick((e) => (e.kind === "about" && e.from === id ? e.to : undefined)),
    supersedes: pick((e) => (e.kind === "supersedes" && e.from === id ? e.to : undefined)),
    supersededBy: pick((e) => (e.kind === "supersedes" && e.to === id ? e.from : e.kind === "superseded-by" && e.from === id ? e.to : undefined)),
    cites: pick((e) => (e.kind === "cites" && e.from === id ? e.to : undefined)),
  };
}

/** The arguments of the queue query for a system filter: none asks for every system. */
export const queueArgs = (system: string): string[] => (system ? [system] : []);

/**
 * Where the page stands after a reload: a focus or a selection that names a
 * node the graph no longer has resets the page to the atlas, with nothing
 * selected.
 */
export function settle(ix: Index, focus: string, selected: string): { focus: string; selected: string } {
  const gone = (id: string) => id !== "" && !ix.byId.has(id);
  return gone(focus) || gone(selected) ? { focus: "", selected: "" } : { focus, selected };
}

/** What the canvas says when it has nothing to draw for the current screen, or "" when it can draw. */
export function canvasMessage(s: { graph: boolean; laidOut: boolean; thread: boolean; features: number; error?: string }): string {
  if (!s.graph) {
    if (s.thread && s.features === 0) return "the graph has no features";
    return s.error ?? (s.thread ? "loading the thread" : "nothing to draw");
  }
  return s.laidOut ? "" : "laying out";
}

/** The systems of the document, for the queue's filter. */
export const systemsOf = (doc: ArchDoc): ArchNode[] => doc.nodes.filter((n) => n.kind === "system");

// ---- what the screen shows, and the selection -----------------------------------

export type Screen = "drill-in" | "network" | "thread";
/** Where the page stands: the screen, the quick view and the drilled node. */
export interface At {
  screen: Screen;
  quick: Quick;
  focus: string;
}

/**
 * The nodes the screen shows: those it draws, with the drilled node and what
 * it is in, which the breadcrumb shows. Undefined while there is nothing
 * drawn to compare with.
 */
export function shownIds(ix: Index, focus: string, g: VGraph | undefined): Set<string> | undefined {
  if (!g) return undefined;
  const out = new Set(g.nodes.filter((n) => n.shape !== "lane").map((n) => n.id));
  for (const c of breadcrumb(ix, focus)) out.add(c.id);
  return out;
}

/** A selection the screen still shows, or "" for one that a view or a level change has left out. */
export function keepSelection(ix: Index, g: VGraph | undefined, focus: string, selected: string): string {
  if (!selected) return selected;
  const shown = shownIds(ix, focus, g);
  return !shown || shown.has(selected) ? selected : "";
}

/**
 * Where to stand to open a node from the panel or the queue: where it is when
 * the screen shows it, else the level that draws it, in the view that draws
 * everything of a level.
 */
export function reveal(ix: Index, id: string, at: At, g: VGraph | undefined): At {
  const n = ix.byId.get(id);
  const shown = shownIds(ix, at.screen === "thread" ? "" : at.focus, g);
  if (!n || !shown || shown.has(id)) return at;
  return { screen: at.screen === "thread" ? "drill-in" : at.screen, quick: "all", focus: n.parent };
}

// ---- React Flow -------------------------------------------------------------

export interface FlowData extends Record<string, unknown> {
  v: VNode;
}

/** The nodes and edges React Flow draws, given where each is and what is selected or lit. */
export function toFlow(
  g: VGraph,
  pos: Positions,
  state: { selected?: string; lit?: Set<string>; network?: boolean },
): { nodes: Node<FlowData>[]; edges: Edge[] } {
  const dim = state.lit !== undefined && state.lit.size > 0;
  // a label is written where it covers no other, not at the middle of its edge
  const labels = state.network ? new Map<string, { x: number; y: number }>() : placeLabels(g, pos);
  return {
    nodes: g.nodes.map((v) => {
      const classes = ["fv-node", `fv-shape-${v.shape}`, `fv-eval-${v.evals}`, `fv-kind-${v.kind}`];
      if (v.inside) classes.push(`fv-inside-${v.inside.class}`);
      if (v.staleFail) classes.push("fv-stale-fail");
      if (v.rim) classes.push("fv-rim");
      if (v.context) classes.push("fv-context");
      if (v.drillable) classes.push("fv-drill");
      if (v.id === state.selected) classes.push("fv-selected");
      if (dim && v.shape !== "lane") classes.push(state.lit!.has(v.id) ? "fv-lit" : "fv-dim");
      const lane = v.shape === "lane";
      return {
        id: v.id,
        type: "arch",
        position: pos.get(v.id) ?? { x: 0, y: 0 },
        data: { v },
        className: classes.join(" "),
        style: { width: v.w, height: v.h, ...(v.colour ? { background: v.colour } : {}) },
        draggable: false, // positions come from the layout
        selectable: !lane,
        focusable: !lane,
        zIndex: lane ? -1 : undefined,
      };
    }),
    edges: g.edges.map((e) => ({
      id: e.id,
      source: e.source,
      target: e.target,
      type: state.network ? "straight" : "arch",
      label: e.label,
      data: { labelAt: labels.get(e.id) },
      markerEnd: state.network ? undefined : { type: "arrowclosed" as MarkerType },
      style: e.dashed ? { strokeDasharray: "5 5" } : undefined,
      className: `fv-edge-${e.kind}`,
    })),
  };
}
