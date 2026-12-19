import { useEffect, useMemo, useRef, useState } from "react";
import { Background, Controls, ReactFlow } from "@xyflow/react";
import { query, refusalOf } from "./api";
import {
  DEFAULT_CANVAS_WIDTH,
  FIT_VIEW,
  QUICK_VIEWS,
  THREAD_FIT,
  breadcrumb,
  canvasMessage,
  drillGraph,
  indexOf,
  isComponent,
  isFeature,
  keepSelection,
  laneLayout,
  impactLit,
  networkGraph,
  nodeCount,
  reveal,
  settle,
  threadGraph,
  toFlow,
  topLabel,
  type ArchDoc,
  type DependentsAnswer,
  type Neighbours,
  type Answer,
  type Quick,
  type Screen,
  type ThreadAnswer,
  type VGraph,
} from "./arch";
import { layoutDrill, layoutNetwork } from "./archLayout";
import { ArchNodeView } from "./ArchNodeView";
import { ArchEdgeView } from "./ArchEdgeView";
import { NodePanel, ProductPanel, QueuePanel } from "./ArchPanel";
import { Legend } from "./Legend";
import { useAnswer } from "./useAnswer";
import type { Edge, Node } from "@xyflow/react";

const SCREENS: Screen[] = ["drill-in", "network", "thread"];
const nodeTypes = { arch: ArchNodeView };
const edgeTypes = { arch: ArchEdgeView };

/** The width of an element, in hundreds of pixels so that a small change redraws nothing, until it is measured. */
function useWidth() {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(DEFAULT_CANVAS_WIDTH);
  useEffect(() => {
    const el = ref.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const measure = () => el.clientWidth > 0 && setWidth(Math.max(400, Math.round(el.clientWidth / 100) * 100));
    measure();
    const watch = new ResizeObserver(measure);
    watch.observe(el);
    return () => watch.disconnect();
  }, []);
  return [ref, width] as const;
}

/** The architecture graph, as `forma serve` answers it. */
export function ArchApp({ doc, onReload, onRefused }: { doc: ArchDoc; onReload: () => void; onRefused: (a: Answer) => void }) {
  const ix = useMemo(() => indexOf(doc), [doc]);
  // a 409 from any call means the graph has errors now: the page shows them instead
  const refuse = (e: unknown) => {
    const a = refusalOf(e);
    if (a) onRefused(a);
  };
  const [screen, setScreen] = useState<Screen>("drill-in");
  const [quick, setQuick] = useState<Quick>("all");
  const [focus, setFocus] = useState("");
  const [selected, setSelected] = useState("");
  const [threadOf, setThreadOf] = useState("");
  const [queueOpen, setQueueOpen] = useState(false);
  const [flowRef, canvasWidth] = useWidth();
  const [drawn, setDrawn] = useState<{ key: string; nodes: Node[]; edges: Edge[] }>({ key: "", nodes: [], edges: [] });

  // after a reload, what the page was showing may be gone
  useEffect(() => {
    const at = settle(ix, focus, selected);
    if (at.focus !== focus) setFocus(at.focus);
    if (at.selected !== selected) setSelected(at.selected);
  }, [ix, focus, selected]);

  const features = doc.nodes.filter(isFeature);
  const featureId = threadOf && ix.byId.has(threadOf) ? threadOf : (features[0]?.id ?? "");
  const focusNode = ix.byId.get(focus);

  // what the program says about the drilled node's neighbours, a feature's thread, a component's dependents
  const nbAsked = useAnswer(screen === "drill-in" && focusNode ? `nb:${focus}` : null, () => query<Neighbours>("neighbours", [focusNode!.name]), refuse);
  const threadAsked = useAnswer(screen === "thread" && featureId ? `thread:${featureId}` : null, () => query<ThreadAnswer>("thread", [ix.byId.get(featureId)!.name]), refuse);
  // an answer of the question before the last one is not shown
  const neighbours = { ...nbAsked, data: nbAsked.data?.node.id === focus ? nbAsked.data : undefined };
  const thread = { ...threadAsked, data: threadAsked.data?.feature.id === featureId ? threadAsked.data : undefined };
  const sel = ix.byId.get(selected);
  const impact = useAnswer<ThreadAnswer | DependentsAnswer>(sel && isFeature(sel) ? `impact:${selected}` : sel && isComponent(sel) ? `impact:${selected}` : null, () =>
    isFeature(sel!) ? query<ThreadAnswer>("thread", [sel!.name]) : query<DependentsAnswer>("dependents", [sel!.name]),
    refuse,
  );
  const litIds = useMemo(() => {
    const d = impact.data;
    if (!d || !sel) return undefined;
    if (("components" in d ? d.feature.id : d.component.id) !== sel.id) return undefined;
    const ids = "components" in d ? d.components.map((c) => c.id) : d.features.map((f) => f.id);
    return impactLit(ix, sel.id, ids);
  }, [impact.data, sel, ix]);

  const graph: VGraph | undefined = useMemo(() => {
    if (screen === "thread") return thread.data ? threadGraph(ix, thread.data, canvasWidth) : undefined;
    if (screen === "network") return networkGraph(ix, focus, quick);
    return drillGraph(ix, focus, quick, neighbours.data);
  }, [screen, ix, focus, quick, thread.data, neighbours.data, canvasWidth]);

  // the thread wraps its lanes to the canvas, so it is laid out again when the canvas is another width
  const viewKey = `${screen}:${focus}:${quick}:${featureId}:${neighbours.data?.node.id ?? ""}${screen === "thread" ? `:${canvasWidth}` : ""}`;

  // the panel shows only what the screen shows: a view or a level that leaves the selection out clears it
  useEffect(() => {
    const keep = keepSelection(ix, graph, screen === "thread" ? "" : focus, selected);
    if (keep !== selected) setSelected(keep);
  }, [ix, graph, screen, focus, selected]);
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

  // opening a node from the panel or the queue goes to where the screen shows it
  const open = (id: string) => {
    const at = reveal(ix, id, { screen, quick, focus }, graph);
    if (at.screen !== screen) setScreen(at.screen);
    if (at.quick !== quick) setQuick(at.quick);
    if (at.focus !== focus) setFocus(at.focus);
    setSelected(id);
  };

  const crumbs = breadcrumb(ix, focus);
  const fit = screen === "thread" ? THREAD_FIT : FIT_VIEW;
  // what is drawn is this screen's graph, laid out; until then, nothing of the last one
  const message = canvasMessage({ graph: graph !== undefined, laidOut: drawn.key === viewKey, thread: screen === "thread", features: features.length, error: screen === "thread" ? thread.error : undefined });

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
        <span className="fv-problems">{nodeCount(doc)} nodes</span>
      </header>
      {screen !== "thread" && (
        <nav className="fv-crumbs" aria-label="breadcrumb">
          <button className="fv-link" onClick={() => (setFocus(""), setSelected(""))}>
            {topLabel(doc)}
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
          <div className="fv-flow" ref={flowRef}>
            {message ? (
              <p className="fv-none fv-pad">{message}</p>
            ) : (
              <ReactFlow
                key={drawn.key}
                nodes={flow.nodes}
                edges={flow.edges}
                nodeTypes={nodeTypes}
                edgeTypes={edgeTypes}
                fitView
                fitViewOptions={fit}
                minZoom={fit.minZoom}
                onNodeClick={(_, n) => pick(n.id)}
                onPaneClick={() => setSelected("")}
                nodesConnectable={false}
                nodesDraggable={false}
              >
                <Background />
                <Controls showInteractive={false} />
              </ReactFlow>
            )}
          </div>
          <Legend />
        </div>
        {queueOpen ? (
          <QueuePanel ix={ix} onRefused={onRefused} onSelect={(id) => (open(id), setQueueOpen(false))} />
        ) : selected ? (
          <NodePanel key={selected} ix={ix} id={selected} onRefused={onRefused} onSelect={open} onThread={(id) => (setThreadOf(id), setScreen("thread"))} />
        ) : doc.product ? (
          <ProductPanel key={doc.product.id} product={doc.product} onRefused={onRefused} />
        ) : (
          <div className="fv-details">
            <p className="fv-none">Select a node to see what the program says about it.</p>
          </div>
        )}
      </main>
    </div>
  );
}
