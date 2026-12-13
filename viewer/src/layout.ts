// Layered layout with ELK. Nodes with a layer are kept in that layer, the
// highest at the top, as the domain diagram draws levels.
import ELK, { type ElkNode } from "elkjs/lib/elk.bundled.js";
import type { Graph } from "./graph";

const elk = new ELK();

export const NODE_WIDTH = 190;
export const NODE_HEIGHT = 56;

export interface Positioned {
  id: string;
  x: number;
  y: number;
}

export async function layout(g: Graph): Promise<Map<string, Positioned>> {
  const layers = g.nodes.map((n) => n.layer ?? 0);
  const top = Math.max(0, ...layers);
  const partitioned = g.nodes.some((n) => n.layer !== undefined);
  const root: ElkNode = {
    id: "root",
    layoutOptions: {
      "elk.algorithm": "layered",
      "elk.direction": "DOWN",
      "elk.layered.spacing.nodeNodeBetweenLayers": "70",
      "elk.spacing.nodeNode": "40",
      "elk.partitioning.activate": partitioned ? "true" : "false",
    },
    children: g.nodes.map((n): ElkNode => ({
      id: n.id,
      width: NODE_WIDTH,
      height: NODE_HEIGHT,
      layoutOptions: partitioned ? { "elk.partitioning.partition": String(top - (n.layer ?? 0)) } : undefined,
    })),
    edges: g.edges.map((e) => ({ id: e.id, sources: [e.source], targets: [e.target] })),
  };
  const out = await elk.layout(root);
  const pos = new Map<string, Positioned>();
  for (const c of out.children ?? []) pos.set(c.id, { id: c.id, x: c.x ?? 0, y: c.y ?? 0 });
  return pos;
}
