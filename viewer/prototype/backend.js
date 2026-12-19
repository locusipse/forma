import ELK from "elkjs/lib/elk.bundled.js";
const elk = new ELK();
export function backend(base) {
  async function get(path) {
    const response = await fetch(base + "api/" + path, {
      cache: "no-store",
      signal: AbortSignal.timeout(10000),
    });
    if (!response.ok) throw Error("Forma " + response.status);
    return response.json();
  }
  return async function load(version) {
    const g = await get("graph");
    if (g.hash === version) return;
    if (!g.nodes.length) return { revision: g.hash, data: [] };
    const query = (id) => get("query/node?ref=" + encodeURIComponent(id));
    const product = await query(g.product.id);
    const edges = g.edges;
    const layout = await elk.layout({
      id: "root",
      layoutOptions: {
        "elk.algorithm": "layered",
        "elk.direction": "DOWN",
        "elk.layered.spacing.nodeNodeBetweenLayers": "64",
      },
      children: g.nodes.map(({ id }) => ({ id, width: 174, height: 78 })),
      edges: edges.map(({ from, to }, i) => ({
        id: "e" + i,
        sources: [from],
        targets: [to],
      })),
    });
    const positions = new Map(layout.children.map((n) => [n.id, n]));
    const nodes = [];
    for (let i = 0; i < g.nodes.length; i += 6) {
      nodes.push(
        ...(await Promise.all(
          g.nodes.slice(i, i + 6).map(async (n) => {
            const source = await query(n.id);
            const { x, y } = positions.get(n.id);
            return {
              ...n,
              x,
              y,
              label: n.name.split(".").pop(),
              text: source.text,
              source,
            };
          }),
        )),
      );
    }
    if ((await get("graph")).hash !== g.hash)
      throw Error("Graph changed during refresh");
    return {
      revision: g.hash,
      data: [
        {
          nodes,
          edges,
          revision: g.hash,
          product: "Forma",
          title: g.product.name,
          source: g.hash,
          ref: g.product.id,
          initial: (nodes.find((n) => n.kind === "system") || nodes[0]).id,
          readme: product.text || product.intent || "No product guide.",
        },
      ],
    };
  };
}
