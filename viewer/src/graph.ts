// The JSON document `forma graph` writes, and the pure transforms from it
// to the three views. This file holds no logic about maps beyond reading
// what the document says: every judgement (stale, parked, frozen) is the
// program's.

export const FORMAT_VERSION = 1;

export interface Loc {
  file: string;
  line: number;
  column: number;
}
export interface Rule {
  id: string;
  kind: string;
  text: string;
  loc: Loc;
}
export interface Interface {
  name: string;
  ops: string[];
  frozen: boolean;
}
export interface Policy {
  name: string;
  applies: string[];
  rules: Rule[];
  loc: Loc;
}
export interface Domain {
  name: string;
  parent?: string;
  level: string;
  entry?: string;
  uses: string[];
  interfaces: Interface[];
  rules: Rule[];
  loc: Loc;
}
export interface Feature {
  name: string;
  in: string;
  touches: string[];
  needs: string[];
  calls: string[];
  target?: string;
  parked: boolean;
  rules: Rule[];
  loc: Loc;
}
export type UnitStatus = "current" | "stale" | "new";
export interface Unit {
  name: string;
  feature?: string;
  domain: string;
  needs: string[];
  covers: string[];
  status: UnitStatus;
}
export interface Target {
  name: string;
  language: string;
  paths: Record<string, string>;
  units: Unit[];
}
export interface System {
  name: string;
  version?: string;
  levels: string[];
  draft: boolean;
  domains: Domain[];
  policies: Policy[];
  features: Feature[];
  targets: Target[];
  loc: Loc;
}
export interface Problem {
  loc: Loc;
  severity: string;
  code: string;
  message: string;
}
export interface GraphDoc {
  forma: "graph";
  version: number;
  systems: System[];
  problems: Problem[];
}

/** Parses and checks a document; throws with a reason a person can act on. */
export function parseGraph(text: string): GraphDoc {
  let doc: unknown;
  try {
    doc = JSON.parse(text);
  } catch (e) {
    throw new Error(`not JSON: ${(e as Error).message}`);
  }
  const d = doc as Partial<GraphDoc>;
  if (d === null || typeof d !== "object" || d.forma !== "graph") {
    throw new Error("not a forma graph document: write one with `forma graph <dir> --out graph.json`");
  }
  if (d.version !== FORMAT_VERSION) {
    throw new Error(`graph version ${d.version}; this viewer reads version ${FORMAT_VERSION}`);
  }
  if (!Array.isArray(d.systems) || !Array.isArray(d.problems)) {
    throw new Error("the document has no systems or problems list");
  }
  return d as GraphDoc;
}

export type View = "domains" | "features" | "units";

/** What a node in any view stands for, for the details panel. */
export type Subject =
  | { kind: "domain"; domain: Domain }
  | { kind: "feature"; feature: Feature }
  | { kind: "unit"; unit: Unit; target: Target };

export interface GNode {
  id: string;
  label: string;
  sub?: string;
  /** For the layered layout: higher draws nearer the top. */
  layer?: number;
  group?: string;
  tags: string[]; // parked, stale, new, frozen, draft, target-only
  subject: Subject;
}
export interface GEdge {
  id: string;
  source: string;
  target: string;
  label?: string;
  dashed?: boolean;
}
export interface Graph {
  nodes: GNode[];
  edges: GEdge[];
}

const levelOf = (s: System, level: string) => {
  const i = s.levels.indexOf(level);
  return i < 0 ? 0 : i;
};

/** The domain graph: domains by level, with their uses lines. */
export function domainGraph(s: System): Graph {
  const nodes: GNode[] = s.domains.map((d) => ({
    id: `d:${d.name}`,
    label: d.name,
    sub: [d.level && `level ${d.level}`, d.parent && `in ${d.parent}`].filter(Boolean).join(", "),
    layer: levelOf(s, d.level),
    group: d.parent,
    tags: d.interfaces.some((i) => i.frozen) ? ["frozen"] : [],
    subject: { kind: "domain", domain: d },
  }));
  const names = new Set(s.domains.map((d) => d.name));
  const edges: GEdge[] = s.domains.flatMap((d) =>
    d.uses.filter((u) => names.has(u)).map((u) => ({ id: `u:${d.name}>${u}`, source: `d:${d.name}`, target: `d:${u}`, label: "uses" })),
  );
  return { nodes, edges };
}

/**
 * The feature graph: a feature points at each feature it needs. A target's
 * features are shown only for that target; parked features are kept,
 * tagged, and their edges dashed.
 */
export function featureGraph(s: System, target?: string): Graph {
  const features = s.features.filter((f) => !f.target || f.target === target);
  const names = new Set(features.map((f) => f.name));
  const nodes: GNode[] = features.map((f) => ({
    id: `f:${f.name}`,
    label: f.name,
    sub: `in ${f.in}`,
    tags: [...(f.parked ? ["parked"] : []), ...(f.target ? ["target-only"] : [])],
    subject: { kind: "feature", feature: f },
  }));
  const parked = new Set(features.filter((f) => f.parked).map((f) => f.name));
  const edges: GEdge[] = features.flatMap((f) =>
    f.needs
      .filter((n) => names.has(n))
      .map((n) => ({ id: `n:${f.name}>${n}`, source: `f:${f.name}`, target: `f:${n}`, label: "needs", dashed: parked.has(f.name) || parked.has(n) })),
  );
  return { nodes, edges };
}

/** The partition units of one target, in build order, with their needs. */
export function unitGraph(s: System, target: string): Graph {
  const t = s.targets.find((x) => x.name === target);
  if (!t) return { nodes: [], edges: [] };
  const names = new Set(t.units.map((u) => u.name));
  const nodes: GNode[] = t.units.map((u, i) => ({
    id: `p:${u.name}`,
    label: `${i + 1}. ${u.name}`,
    sub: u.domain,
    tags: u.status === "current" ? [] : [u.status],
    subject: { kind: "unit", unit: u, target: t },
  }));
  const edges: GEdge[] = t.units.flatMap((u) =>
    u.needs.filter((n) => names.has(n)).map((n) => ({ id: `p:${u.name}>${n}`, source: `p:${u.name}`, target: `p:${n}`, label: "needs" })),
  );
  return { nodes, edges };
}

export function graphFor(s: System, view: View, target?: string): Graph {
  switch (view) {
    case "domains":
      return domainGraph(s);
    case "features":
      return featureGraph(s, target);
    case "units":
      return target ? unitGraph(s, target) : { nodes: [], edges: [] };
  }
}

/** Every rule a unit covers, with its text, looked up in the system. */
export function rulesOf(s: System, ids: string[]): Rule[] {
  const all = new Map<string, Rule>();
  for (const d of s.domains) for (const r of d.rules) all.set(r.id, r);
  for (const p of s.policies) for (const r of p.rules) all.set(r.id, r);
  for (const f of s.features) for (const r of f.rules) all.set(r.id, r);
  return ids.map((id) => all.get(id) ?? { id, kind: "unknown", text: "", loc: { file: "", line: 0, column: 0 } });
}

/** The problems located in a file a subject comes from. */
export function problemsAt(doc: GraphDoc, loc: Loc): Problem[] {
  return doc.problems.filter((p) => p.loc.file === loc.file);
}
