export function createModel() {
  const sets = [];
  function ingest(data) {
    sets.splice(0, sets.length, ...data);
    for (const [i, g] of sets.entries()) {
      g.idx = i;
      g.ref ??= g.source;
      g.name = g.title.split(" · ")[0];
      g.byId = new Map();
      g.nodes.forEach((n, idx) => {
        if (!/^[a-zA-Z0-9_-]+$/.test(n.kind)) n.kind = "other";
        if (n.status && !/^[a-zA-Z _-]+$/.test(n.status)) n.status = "Unknown";
        n.idx = idx;
        g.byId.set(n.id, n);
      });

      for (const n of g.nodes) n.parentIdx = g.byId.get(n.parent)?.idx ?? -1;
      g.features = g.nodes.filter((n) => n.kind === "feature");
    }
  }
  const base = (i) => {
    const g = sets[i],
      n = g.byId.get(g.initial);
    return {
      i,
      sel: n.idx,
      focus: n.idx,
      view: "Neighbors",
      tab: "Details",
      feature: g.features?.[0]?.idx ?? 0,
    };
  };
  function project(g, s) {
    const all = g.nodes.map((n) => ({ ...n, x: n.x * 1.45, y: n.y * 1.18 }));

    if (s.view === "Network") return { nodes: all, edges: g.edges };
    const center = all[s.view === "Thread" ? s.feature : s.focus];
    const rows = [[center]],
      used = new Set([center.id]);
    let edges = [];
    if (s.view === "Neighbors") {
      const before = [],
        after = [];
      for (const e of g.edges) {
        if (e.to !== center.id && e.from !== center.id) continue;
        const id = e.from === center.id ? e.to : e.from;
        if (used.has(id)) continue;
        edges.push(e);
        used.add(id);
        (e.to === center.id ? before : after).push(all[g.byId.get(id).idx]);
      }
      rows.unshift(before);
      rows.push(after);
    } else {
      for (let j = 0; j < rows.length; j++) {
        const next = [];
        for (const node of rows[j])
          for (const e of g.edges.filter(
            (x) => x.from === node.id && x.kind === "requires",
          )) {
            edges.push(e);
            if (!used.has(e.to)) {
              next.push(all[g.byId.get(e.to).idx]);
              used.add(e.to);
            }
          }
        if (next.length) rows.push(next);
      }
    }
    const positions = rows.flatMap((row, i) =>
      row.map((n, j) => ({
        ...n,
        x: (j - (row.length - 1) / 2) * 258,
        y: i * 156,
      })),
    );
    return { nodes: positions, edges };
  }

  return { sets, ingest, project, base };
}
