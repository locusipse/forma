import { useEffect, useMemo, useState } from "react";
import { Background, Controls, ReactFlow } from "@xyflow/react";
import { query } from "./api";
import {
  EVAL_LEGEND,
  QUICK_VIEWS,
  breadcrumb,
  drillGraph,
  indexOf,
  isComponent,
  isFeature,
  laneLayout,
  lit,
  networkGraph,
  threadGraph,
  toFlow,
  type ArchDoc,
  type DependentsAnswer,
  type Neighbours,
  type Quick,
  type ThreadAnswer,
  type VGraph,
} from "./arch";
import { layoutDrill, layoutNetwork } from "./archLayout";
import { ArchNodeView } from "./ArchNodeView";
import { NodePanel, QueuePanel } from "./ArchPanel";
import { useAnswer } from "./useAnswer";
import type { Edge, Node } from "@xyflow/react";

type Screen = "drill-in" | "network" | "thread";
const SCREENS: Screen[] = ["drill-in", "network", "thread"];
const nodeTypes = { arch: ArchNodeView };

/** The architecture graph, as `forma serve` answers it. */
export function ArchApp({ doc, onReload }: { doc: ArchDoc; onReload: () => void }) {
  const ix = useMemo(() => indexOf(doc), [doc]);
  const [screen, setScreen] = useState<Screen>("drill-in");
  const [quick, setQuick] = useState<Quick>("all");
  const [focus, setFocus] = useState("");
  const [selected, setSelected] = useState("");
  const [threadOf, setThreadOf] = useState("");
  const [queueOpen, setQueueOpen] = useState(false);
  const [drawn, setDrawn] = useState<{ key: string; nodes: Node[]; edges: Edge[] }>({ key: "", nodes: [], edges: [] });

  const features = doc.nodes.filter(isFeature);
  const featureId = threadOf && ix.byId.has(threadOf) ? threadOf : (features[0]?.id ?? "");
  const focusNode = ix.byId.get(focus);

  // what the program says about the drilled node's neighbours, a feature's thread, a component's dependents
  const nbAsked = useAnswer(screen === "drill-in" && focusNode ? `nb:${focus}` : null, () => query<Neighbours>("neighbours", [focusNode!.name]));
  const threadAsked = useAnswer(screen === "thread" && featureId ? `thread:${featureId}` : null, () => query<ThreadAnswer>("thread", [ix.byId.get(featureId)!.name]));
  // an answer of the question before the last one is not shown
  const neighbours = { ...nbAsked, data: nbAsked.data?.node.id === focus ? nbAsked.data : undefined };
  const thread = { ...threadAsked, data: threadAsked.data?.feature.id === featureId ? threadAsked.data : undefined };
  const sel = ix.byId.get(selected);
  const impact = useAnswer<ThreadAnswer | DependentsAnswer>(sel && isFeature(sel) ? `impact:${selected}` : sel && isComponent(sel) ? `impact:${selected}` : null, () =>
    isFeature(sel!) ? query<ThreadAnswer>("thread", [sel!.name]) : query<DependentsAnswer>("dependents", [sel!.name]),
  );
  const litIds = useMemo(() => {
    const d = impact.data;
    if (!d || !sel) return undefined;
    if (("components" in d ? d.feature.id : d.component.id) !== sel.id) return undefined;
    const ids = "components" in d ? d.components.map((c) => c.id) : d.features.map((f) => f.id);
    return lit(ix, [sel.id, ...ids]);
  }, [impact.data, sel, ix]);

  const graph: VGraph | undefined = useMemo(() => {
    if (screen === "thread") return thread.data ? threadGraph(ix, thread.data) : undefined;
    if (screen === "network") return networkGraph(ix, focus, quick);
    return drillGraph(ix, focus, quick, neighbours.data);
  }, [screen, ix, focus, quick, thread.data, neighbours.data]);

  const viewKey = `${screen}:${focus}:${quick}:${featureId}:${neighbours.data?.node.id ?? ""}`;
  useEffect(() => {
    if (!graph) return;
    let live = true;
    const placed = screen === "thread" ? Promise.resolve(laneLayout(graph as ReturnType<typeof threadGraph>)) : screen === "network" ? layoutNetwork(graph) : layoutDrill(graph);
    placed.then((pos) => live && setDrawn({ key: viewKey, ...toFlow(graph, pos, { network: screen === "network" }) }));
    return () => {
      live = false;
    };
  }, [graph, screen, viewKey]);

  // selection and lighting restyle the drawn nodes without a new layout
  const flow = useMemo(
    () => {
      if (!graph || drawn.key !== viewKey) return { nodes: drawn.nodes, edges: drawn.edges };
      const pos = new Map(drawn.nodes.map((n) => [n.id, n.position]));
      return toFlow(graph, pos, { selected, lit: litIds, network: screen === "network" });
    },
    [graph, drawn, viewKey, selected, litIds, screen],
  );

  const pick = (id: string) => {
    setSelected(id);
    const n = ix.byId.get(id);
    if (!n) return;
    // a record or a node on another level is shown in the panel, where it is
    if (screen !== "thread" && (quick === "all" || quick === "architecture") && n.id !== focus && graph?.nodes.find((v) => v.id === id)?.drillable) setFocus(id);
  };

  const crumbs = breadcrumb(ix, focus);

  return (
    <div className="fv-app">
      <header className="fv-bar">
        <strong>Forma</strong>
        <nav aria-label="screen">
          {SCREENS.map((s) => (
            <button key={s} aria-pressed={screen === s} onClick={() => setScreen(s)}>
              {s}
            </button>
          ))}
        </nav>
        {screen !== "thread" && (
          <nav aria-label="quick view">
            {QUICK_VIEWS.map((q) => (
              <button key={q} aria-pressed={quick === q} onClick={() => (setQuick(q), q === "product" || q === "decisions" ? setFocus("") : undefined)}>
                {q}
              </button>
            ))}
          </nav>
        )}
        {screen === "thread" && (
          <label>
            feature{" "}
            <select value={featureId} onChange={(e) => (setThreadOf(e.target.value), setSelected(e.target.value))}>
              {features.map((f) => (
                <option key={f.id} value={f.id}>
                  {f.name}
                </option>
              ))}
            </select>
          </label>
        )}
        <button aria-pressed={queueOpen} onClick={() => setQueueOpen(!queueOpen)}>
          queue
        </button>
        <button onClick={onReload}>reload</button>
        <span className="fv-problems">{doc.nodes.length} nodes</span>
      </header>
      {screen !== "thread" && (
        <nav className="fv-crumbs" aria-label="breadcrumb">
          <button className="fv-link" onClick={() => (setFocus(""), setSelected(""))}>
            atlas
          </button>
          {crumbs.map((c) => (
            <span key={c.id}>
              {" / "}
              <button className="fv-link" onClick={() => (setFocus(c.id), setSelected(c.id))}>
                {c.name.slice(c.name.lastIndexOf(".") + 1)}
              </button>
            </span>
          ))}
        </nav>
      )}
      <main className="fv-main">
        <div className="fv-canvas">
          {screen === "thread" && !thread.data && <p className="fv-none fv-pad">{thread.error ?? (features.length === 0 ? "the graph has no features" : "loading the thread")}</p>}
          <ReactFlow
            key={drawn.key}
            nodes={flow.nodes}
            edges={flow.edges}
            nodeTypes={nodeTypes}
            fitView
            fitViewOptions={{ maxZoom: 1, padding: 0.15 }}
            onNodesChange={() => {}}
            onNodeClick={(_, n) => pick(n.id)}
            onPaneClick={() => setSelected("")}
            nodesConnectable={false}
          >
            <Background />
            <Controls showInteractive={false} />
          </ReactFlow>
          <ul className="fv-legend" aria-label="colours">
            {EVAL_LEGEND.map((l) => (
              <li key={l.class}>
                <span className={`fv-swatch fv-eval-${l.class}`} /> {l.text}
              </li>
            ))}
          </ul>
        </div>
        {queueOpen ? (
          <QueuePanel ix={ix} onSelect={(id) => (setSelected(id), setQueueOpen(false))} />
        ) : selected ? (
          <NodePanel ix={ix} id={selected} onSelect={setSelected} onThread={(id) => (setThreadOf(id), setScreen("thread"))} />
        ) : (
          <div className="fv-details">
            <p className="fv-none">Select a node to see what the program says about it.</p>
          </div>
        )}
      </main>
    </div>
  );
}
