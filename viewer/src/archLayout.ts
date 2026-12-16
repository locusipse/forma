// Layout of the architecture screens with ELK: layered for the drill-in,
// stress for the network. The thread's lanes need no engine (see laneLayout).
import ELK, { type ElkNode } from "elkjs/lib/elk.bundled.js";
import type { VGraph } from "./arch";

const elk = new ELK();

export type Positions = Map<string, { x: number; y: number }>;

async function run(g: VGraph, options: Record<string, string>): Promise<Positions> {
  const root: ElkNode = {
    id: "root",
    layoutOptions: options,
    children: g.nodes.map((n): ElkNode => ({ id: n.id, width: n.w, height: n.h })),
    edges: g.edges.map((e) => ({ id: e.id, sources: [e.source], targets: [e.target] })),
  };
  const out = await elk.layout(root);
  const pos: Positions = new Map();
  for (const c of out.children ?? []) pos.set(c.id, { x: c.x ?? 0, y: c.y ?? 0 });
  return pos;
}

const RIM_GAP = 90;
const RIM_SPACING = 40;

/**
 * Drill-in: what is drawn of the drilled node is laid out in layers; the
 * nodes that require it go in a row above, ordered by where what they touch
 * sits, and those it requires in a row below.
 */
export async function layoutDrill(g: VGraph): Promise<Positions> {
  const inner: VGraph = {
    nodes: g.nodes.filter((n) => !n.rim),
    edges: g.edges.filter((e) => !g.nodes.find((n) => n.id === e.source)?.rim && !g.nodes.find((n) => n.id === e.target)?.rim),
  };
  const pos = await run(inner, {
    "elk.algorithm": "layered",
    "elk.direction": "DOWN",
    "elk.layered.spacing.nodeNodeBetweenLayers": "70",
    "elk.spacing.nodeNode": "40",
  });
  const sizes = new Map(g.nodes.map((n) => [n.id, n]));
  let left = Infinity;
  let right = -Infinity;
  let top = Infinity;
  let bottom = -Infinity;
  for (const [id, p] of pos) {
    const n = sizes.get(id)!;
    left = Math.min(left, p.x);
    right = Math.max(right, p.x + n.w);
    top = Math.min(top, p.y);
    bottom = Math.max(bottom, p.y + n.h);
  }
  if (pos.size === 0) {
    left = right = top = bottom = 0;
  }
  const row = (side: "above" | "below", y: number) => {
    const stubs = g.nodes.filter((n) => n.rim === side);
    const where = (id: string) => {
      const xs = g.edges.flatMap((e) => (e.source === id ? [e.target] : e.target === id ? [e.source] : [])).flatMap((o) => (pos.has(o) ? [pos.get(o)!.x] : []));
      return xs.length ? xs.reduce((a, b) => a + b, 0) / xs.length : Infinity;
    };
    stubs.sort((a, b) => where(a.id) - where(b.id));
    const width = stubs.reduce((w, n) => w + n.w, 0) + RIM_SPACING * Math.max(0, stubs.length - 1);
    let x = (left + right) / 2 - width / 2;
    for (const n of stubs) {
      pos.set(n.id, { x, y: side === "above" ? y - n.h : y });
      x += n.w + RIM_SPACING;
    }
  };
  row("above", top - RIM_GAP);
  row("below", bottom + RIM_GAP);
  return pos;
}

/** Network: stress, which puts what is joined near and what is not apart. */
export function layoutNetwork(g: VGraph): Promise<Positions> {
  return run(g, { "elk.algorithm": "stress", "elk.stress.desiredEdgeLength": "140", "elk.spacing.nodeNode": "30" });
}
