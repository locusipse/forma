import { useCallback, useEffect, useMemo, useState } from "react";
import { Background, Controls, MarkerType, ReactFlow, type Edge, type Node } from "@xyflow/react";
import { graphFor, parseGraph, type GraphDoc, type Subject, type View } from "./graph";
import { layout } from "./layout";
import { Details } from "./Details";

type Load = { state: "empty" } | { state: "error"; message: string } | { state: "ready"; doc: GraphDoc; source: string };

export function IntentApp() {
  const [load, setLoad] = useState<Load>({ state: "empty" });
  const [systemIx, setSystemIx] = useState(0);
  const [view, setView] = useState<View>("domains");
  const [target, setTarget] = useState<string>("");
  const [selected, setSelected] = useState<Subject | null>(null);
  // the laid-out graph, with the key of the view it was laid out for, so
  // the canvas is fitted again on each new view
  const [drawn, setDrawn] = useState<{ key: string; nodes: Node[]; edges: Edge[] }>({ key: "", nodes: [], edges: [] });

  const open = useCallback((text: string, source: string) => {
    try {
      const doc = parseGraph(text);
      setLoad({ state: "ready", doc, source });
      setSystemIx(0);
      setSelected(null);
      setTarget(doc.systems[0]?.targets[0]?.name ?? "");
    } catch (e) {
      setLoad({ state: "error", message: `${source}: ${(e as Error).message}` });
    }
  }, []);

  // graph.json beside the page, as `forma graph --out` writes it
  useEffect(() => {
    const src = new URLSearchParams(location.search).get("src") ?? "graph.json";
    fetch(src)
      .then((r) => (r.ok ? r.text() : Promise.reject(new Error(`${r.status}`))))
      .then((t) => open(t, src))
      .catch(() => {});
  }, [open]);

  const system = load.state === "ready" ? load.doc.systems[systemIx] : undefined;
  const graph = useMemo(() => (system ? graphFor(system, view, target) : undefined), [system, view, target]);

  const viewKey = `${systemIx}:${view}:${target}`;
  useEffect(() => {
    if (!graph) return;
    let live = true;
    layout(graph).then((pos) => {
      if (!live) return;
      setDrawn({
        key: viewKey,
        nodes: graph.nodes.map((n) => ({
          id: n.id,
          position: pos.get(n.id) ?? { x: 0, y: 0 },
          data: { label: <NodeLabel label={n.label} sub={n.sub} tags={n.tags} /> },
          className: ["fv-node", ...n.tags.map((t) => `fv-${t}`)].join(" "),
          draggable: true,
        })),
        edges: graph.edges.map((e) => ({
          id: e.id,
          source: e.source,
          target: e.target,
          markerEnd: { type: MarkerType.ArrowClosed },
          style: e.dashed ? { strokeDasharray: "5 5" } : undefined,
        })),
      });
    });
    return () => {
      live = false;
    };
  }, [graph, viewKey]);

  const onFile = (f: File | undefined) => f && f.text().then((t) => open(t, f.name));

  if (load.state !== "ready" || !system) {
    return (
      <div
        className="fv-empty"
        onDragOver={(e) => e.preventDefault()}
        onDrop={(e) => {
          e.preventDefault();
          onFile(e.dataTransfer.files[0]);
        }}
      >
        <h1>Forma viewer</h1>
        <p>
          Write a graph with <code>forma graph &lt;dir&gt; --out graph.json</code>, then open it here or drop it on the page.
        </p>
        <input type="file" accept=".json,application/json" onChange={(e) => onFile(e.target.files?.[0])} />
        {load.state === "error" && <p className="fv-error">{load.message}</p>}
      </div>
    );
  }

  const doc = load.doc;
  const byId = new Map(graph?.nodes.map((n) => [n.id, n.subject]));
  return (
    <div className="fv-app">
      <header className="fv-bar">
        <strong>{load.source}</strong>
        {doc.systems.length > 1 && (
          <select value={systemIx} onChange={(e) => (setSystemIx(Number(e.target.value)), setSelected(null))}>
            {doc.systems.map((s, i) => (
              <option key={s.name} value={i}>
                {s.name}
              </option>
            ))}
          </select>
        )}
        {system.draft && <span className="fv-tag fv-draft">draft</span>}
        <nav>
          {(["domains", "features", "units"] as View[]).map((v) => (
            <button key={v} aria-pressed={view === v} onClick={() => (setView(v), setSelected(null))}>
              {v}
            </button>
          ))}
        </nav>
        {system.targets.length > 0 && (
          <label>
            target{" "}
            <select value={target} onChange={(e) => (setTarget(e.target.value), setSelected(null))}>
              {system.targets.map((t) => (
                <option key={t.name}>{t.name}</option>
              ))}
            </select>
          </label>
        )}
        <span className="fv-problems">
          {doc.problems.length === 0 ? "no problems" : `${doc.problems.length} problems`}
        </span>
        <input type="file" accept=".json,application/json" onChange={(e) => onFile(e.target.files?.[0])} />
      </header>
      <main className="fv-main">
        <div className="fv-canvas">
          <ReactFlow
            key={drawn.key}
            nodes={drawn.nodes}
            edges={drawn.edges}
            fitView
            fitViewOptions={{ maxZoom: 1, padding: 0.15 }}
            onNodesChange={() => {}}
            onNodeClick={(_, n) => setSelected(byId.get(n.id) ?? null)}
            onPaneClick={() => setSelected(null)}
            nodesConnectable={false}
          >
            <Background />
            <Controls showInteractive={false} />
          </ReactFlow>
        </div>
        <Details doc={doc} system={system} subject={selected} />
      </main>
    </div>
  );
}

function NodeLabel({ label, sub, tags }: { label: string; sub?: string; tags: string[] }) {
  return (
    <div>
      <div className="fv-label">{label}</div>
      {sub && <div className="fv-sub">{sub}</div>}
      {tags.length > 0 && (
        <div>
          {tags.map((t) => (
            <span key={t} className={`fv-tag fv-${t}`}>
              {t}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}
