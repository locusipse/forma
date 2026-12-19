import { backend } from "./backend.js";
import { createModel } from "./model.js";
import {
  createWorkspace,
  mount,
  icon,
  esc,
  btn,
  tool,
  sec,
  stamp,
  when,
  cap,
  stateIcon,
  pill,
  kind,
  w,
  h,
  space,
  label,
  mono,
  divider,
  field,
  active,
  row,
} from "@locusipse/ui-framework";
const kindIcon = (n) =>
  ({
    system: "Boxes",
    library: "Box",
    outside: "ExternalLink",
    feature: "Zap",
    question: "CircleHelp",
    proposal: "Lightbulb",
    decision: "ScrollText",
    "data-model": "Database",
    service: "Layers",
    "command-line": "SquareTerminal",
  })[n.kind] || "Box";
export function mountApp(
  host,
  { baseURL = "/", standalone = false, links = [], route = "" } = {},
) {
  host.tabIndex = 0;
  const api = new URL(baseURL, location.href).href.replace(/\/?$/, "/");
  const load = backend(api);
  const { sets, base, project, ingest } = createModel();
  const workspace = createWorkspace(host, {
    standalone,
    route,
    accent: ":host{--accent:#5b49bf;--tint:#ece8ff;--pale:#f9f8ff}",
  });
  const { root, $, signal, docs, reader, history } = workspace;
  let timer;
  const modal = $("modal"),
    app = $("app");
  const openGroups = new Set(["engine", "catalog", "lending"]);
  const title = () => "Forma";
  let s,
    g,
    n,
    graph,
    canvas,
    dispose,
    move,
    patch,
    observer,
    viewPos,
    clock,
    playing = -1,
    filter = "All",
    compact = host.clientWidth < 920,
    navHide = host.clientWidth < 920,
    insHide = host.clientWidth < 720;
  let trail = [],
    cursor = -1,
    replayCam;
  const keys = ["sel", "focus", "feature"];
  const hash = (state) => {
    const d = sets[state.i];
    const params = new URLSearchParams({
      ref: d.ref,
      view: state.view,
      tab: state.tab,
    });
    for (const k of keys) params.set(k, d.nodes[state[k]].id);
    return "#" + params;
  };
  function decode() {
    const p = new URLSearchParams(workspace.getHash().slice(1));
    const i = Math.max(
      0,
      sets.findIndex((v) => v.ref === p.get("ref")),
    );
    const a = base(i),
      d = sets[i];
    if (d.ref !== p.get("ref")) return a;
    for (const k of keys)
      if (d.byId.has(p.get(k))) a[k] = d.byId.get(p.get(k)).idx;
    if (["Neighbors", "Network", "Thread", "Guide"].includes(p.get("view")))
      a.view = p.get("view");
    if (
      ["Details", "Input", "Events", "Contract", "JSON", "Notes"].includes(
        p.get("tab"),
      )
    )
      a.tab = p.get("tab");
    return a;
  }
  function storeCamera() {
    if (!s) return;
    const x = { state: s, cam: viewPos, scroll: $("content").scrollTop };
    trail[cursor] = x;
    history.replaceState({ cursor, ...x }, "", hash(s));
  }
  function go(next, reset = false, restore = null, resume = null) {
    halt();
    if (!restore) storeCamera();
    const old = s,
      changed = !old || old.i !== next.i;
    const redraw =
      reset ||
      changed ||
      old.view !== next.view ||
      old.focus !== next.focus ||
      old.feature !== next.feature ||
      !!restore;
    s = next;
    g = sets[s.i];
    n = g.nodes[s.sel];
    if (changed) {
      filter = "All";
      navHide = host.clientWidth < 920;
      insHide = host.clientWidth < 720;
    }
    if (!tabs().includes(s.tab)) s.tab = "Details";
    if (!restore) {
      trail.splice(++cursor);
      trail.push({ state: s });
      const h = { cursor, state: s };
      if (!old) history.replaceState(h, "", hash(s));
      else history.pushState(h, "", hash(s));
    }
    for (let a = n; a.parentIdx >= 0;) {
      a = g.nodes[a.parentIdx];
      openGroups.add(a.name);
    }
    app.className = "forma";
    if (standalone) document.title = g.name + " · " + title(g);
    panels();
    sidebar();
    header();
    top();
    inspector();
    if (redraw) {
      draw(restore?.cam || resume?.cam);
      $("content").scrollTop = restore?.scroll || resume?.scroll || 0;
    } else highlight();
    if (!redraw && canvas && old.sel !== s.sel) reveal();
  }
  workspace.listen((e) => {
    const state = e.state;
    if (!s) return;
    if (state?.state) {
      cursor = state.cursor;
      trail[cursor] = state;
      go(decode(), true, state);
    } else {
      const a = decode();
      cursor++;
      trail[cursor] = { state: a };
      go(a, true, trail[cursor]);
      storeCamera();
    }
  });
  function panels() {
    app.classList.toggle("hide-nav", navHide);
    app.classList.toggle("hide-ins", insHide);
    $("inspect").hidden = insHide;
    $("nav").hidden = navHide;
  }
  function highlight() {
    $("selected").textContent =
      '.card[data-id="' +
      s.sel +
      '"]{border-color:var(--accent);box-shadow:0 0 0 1px var(--accent),0 0 0 5px var(--tint),0 4px 12px #20355214;background:var(--pale)}';
  }
  function header() {
    const brand = "Forma";
    $("brand").innerHTML =
      `<button class="brand" data-act="switch" aria-label="Switch product"><span class=logo>${icon("Layers", 23)}</span><div>${brand}<small>${"Architecture"}</small></div>${space}${icon("ChevronsUpDown")}</button>`;
    $("bar").innerHTML =
      tool("left", "PanelLeft", "Toggle navigation") +
      tool("back", "ChevronLeft", "Back") +
      tool("next", "ChevronRight", "Forward") +
      divider() +
      `<div class="crumb">${btn("switch", title(g))}${icon("ChevronRight", 13)}${btn("datasets", g.name)}${icon("ChevronRight", 13)}<b>${esc(s.view === "Neighbors" ? g.nodes[s.focus].label : s.view === "Thread" ? g.nodes[s.feature].label : s.view)}</b></div>` +
      space +
      `<a class="compare" target="_blank" rel="noopener" href="${esc(api)}">Current UI ${icon("ExternalLink", 14)}</a><button class="search" data-act="search" aria-label="Search workspace">${icon("Search")}<span>Search</span><kbd>⌘ K</kbd></button>` +
      tool("right", "PanelRight", "Toggle inspector", insHide ? "" : "active");
    for (const [a, v] of [
      ["back", cursor <= 0],
      ["next", cursor >= trail.length - 1],
    ])
      $("bar").querySelector('[data-act="' + a + '"]').disabled = v;
    $("foot").innerHTML =
      btn("about", connection, "Activity", "connection") +
      space +
      tool("shortcuts", "Command", "Keyboard shortcuts");
  }
  function sidebar() {
    const old = $("navcontent").scrollTop;
    function tree(parent, depth) {
      return g.nodes
        .filter(
          (v) =>
            v.parentIdx === parent &&
            !["feature", "decision", "question", "proposal"].includes(v.kind),
        )
        .map((v) => {
          const children = g.nodes.some(
              (c) =>
                c.parentIdx === v.idx &&
                !["feature", "decision", "question", "proposal"].includes(
                  c.kind,
                ),
            ),
            open = openGroups.has(v.name);
          return (
            `<div class="branch${active(n === v)}" style="--depth:${depth}">${children ? tool("toggle:" + v.idx, open ? "ChevronDown" : "ChevronRight", (open ? "Collapse " : "Expand ") + v.name) : "<span class=stub></span>"}${btn("focus:" + v.idx, v.label, kindIcon(v), "treeitem", v.name)}</div>` +
            (children && open ? tree(v.idx, depth + 1) : "")
          );
        })
        .join("");
    }
    $("navcontent").innerHTML =
      `<button class=project data-act=datasets>${icon("Boxes", 18)}<b>${esc(g.name)}</b>${space}${icon("ChevronDown", 14)}</button>` +
      label("Architecture") +
      tree(-1, 0) +
      label("Features") +
      g.features
        .map((v) =>
          row(
            "thread:" + v.idx,
            "Zap",
            v.label,
            "",
            "leaf feature" + active(n === v),
          ),
        )
        .join("") +
      label("Decisions & questions") +
      g.nodes
        .filter((v) => v.text)
        .map((v) =>
          row(
            "focus:" + v.idx,
            kindIcon(v),
            v.label,
            "",
            "leaf " + v.kind + active(n === v),
          ),
        )
        .join("");
    $("navcontent").scrollTop = old;
    const item = $("navcontent").querySelector(".active:not(.tool):not(.run)");
    if (
      item &&
      item.getBoundingClientRect().bottom >
        $("navcontent").getBoundingClientRect().bottom
    )
      item.scrollIntoView({ block: "nearest" });
  }
  function top() {
    const items = [
      ["Neighbors", "Waypoints"],
      ["Network", "Network"],
      ["Thread", "Route"],
      ["Guide", "BookOpen"],
    ];
    const heading =
      s.view === "Neighbors"
        ? g.nodes[s.focus].name
        : s.view === "Thread"
          ? g.nodes[s.feature].label
          : g.name;
    const sub =
      s.view === "Thread"
        ? "Feature dependencies"
        : s.view === "Neighbors"
          ? "Direct relationships"
          : s.view === "Guide"
            ? "Product documentation"
            : g.nodes.length + " nodes · " + g.edges.length + " relationships";
    $("head").innerHTML =
      `<div class="heading"><h1 title="${esc(heading)}">${esc(heading)}</h1>${""}${space}</div><div class=subtitle>${esc(sub)}</div><nav class=views>${items.map(([v, i]) => btn("view:" + v, v, i, active(v === s.view))).join("")}</nav>`;
  }
  function pick(idx, focus = false) {
    const a = { ...s, sel: idx, tab: "Details" };
    if (focus || !graph?.nodes.some((v) => v.idx === idx)) {
      a.view = "Neighbors";
      a.focus = idx;
    }
    if (compact) navHide = true;
    insHide = false;
    go(a);
  }
  function draw(cam) {
    observer?.disconnect();
    dispose?.();
    dispose = canvas = graph = viewPos = null;
    $("content").className = "";
    $("content").replaceChildren();
    highlight();
    if (s.view === "Guide")
      return reader($("content"), g.name + " / Guide", g.readme, "Markdown");
    graph = project(g, s);
    $("content").innerHTML =
      `<div id="surface" class="surface"></div><div class="graphhud">${tool("minus", "Minus", "Zoom out")}<button id="pct" data-act="one" title="Actual size"></button>${tool("plus", "Plus", "Zoom in")}${divider()}${tool("fit", "Scan", "Fit graph")}${tool("center", "Focus", "Center selection")}</div><div class=legend>${graph.nodes.length} ${"nodes"}</div>`;
    canvas = $("surface");
    graph.cull = true;
    graph.initial = cam || fit();
    dispose = mount(
      canvas,
      graph,
      (p) => {
        pos(p, false);
        storeCamera();
      },
      (idx) => pick(idx),
      (fn, update) => {
        move = fn;
        patch = update;
      },
      kindIcon,
    );
    pos(graph.initial);
    let cw = canvas.clientWidth,
      ch = canvas.clientHeight;
    observer = new ResizeObserver(() => {
      if (!canvas) return;
      const a = canvas.clientWidth,
        b = canvas.clientHeight;
      if (!a || !b) return;
      if (cw !== a || ch !== b) {
        pos({
          ...viewPos,
          x: viewPos.x + (a - cw) / 2,
          y: viewPos.y + (b - ch) / 2,
        });
        cw = a;
        ch = b;
      }
    });
    observer.observe(canvas);
  }
  function fit() {
    const ns = graph.nodes,
      l = Math.min(...ns.map((v) => v.x)),
      t = Math.min(...ns.map((v) => v.y)),
      r = Math.max(...ns.map((v) => v.x)) + w,
      b = Math.max(...ns.map((v) => v.y)) + h;
    const zoom = Math.max(
      0.05,
      Math.min(
        1.08,
        (canvas.clientWidth - 54) / (r - l),
        (canvas.clientHeight - 110) / (b - t),
      ),
    );
    return {
      zoom,
      x: (canvas.clientWidth - (l + r) * zoom) / 2,
      y: (canvas.clientHeight - (t + b) * zoom) / 2 - 14,
    };
  }
  function pos(p, apply = true) {
    viewPos = p;
    if (apply) move(p);
    $("pct").textContent = Math.round(p.zoom * 100) + "%";
  }
  function zoom(k) {
    const z = Math.min(3, Math.max(0.04, k)),
      x = canvas.clientWidth / 2,
      y = canvas.clientHeight / 2;
    pos({
      zoom: z,
      x: x + ((viewPos.x - x) * z) / viewPos.zoom,
      y: y + ((viewPos.y - y) * z) / viewPos.zoom,
    });
  }
  function reveal(force = false) {
    const v = graph?.nodes.find((v) => v.idx === n.idx);
    if (!v) return;
    const { zoom: z, x, y } = viewPos;
    if (
      force ||
      z < 0.5 ||
      v.x * z + x < 0 ||
      (v.x + w) * z + x > canvas.clientWidth ||
      v.y * z + y < 0 ||
      (v.y + h) * z + y > canvas.clientHeight - 52
    ) {
      const k = force || z < 0.5 ? 1 : z;
      pos({
        zoom: k,
        x: canvas.clientWidth / 2 - (v.x + w / 2) * k,
        y: canvas.clientHeight / 2 - (v.y + h / 2) * k - 12,
      });
    }
  }
  function tabs() {
    return ["Details", n.text ? "Notes" : "Contract", "JSON"];
  }
  function docFor() {
    return s.tab === "JSON"
      ? [n.label + " / query.json", JSON.stringify(n.source, null, 2), "JSON"]
      : [n.label + "/text.md", n.text, "Markdown"];
  }
  function inspector() {
    const b = workspace.inspect(n, tabs, s, kindIcon);
    if (["JSON", "Notes", "Input"].includes(s.tab))
      return reader(b, ...docFor());
    if (s.tab === "Contract") {
      const source = {
        intent: n.source.intent,
        requires: g.edges
          .filter((e) => e.from === n.id && e.kind === "requires")
          .map((e) => ({ ...e, node: e.to })),
      };
      b.innerHTML =
        label("Intent") +
        "<p>" +
        esc(source.intent || "No intent recorded.") +
        "</p>" +
        ["exposes", "requires", "accept"]
          .filter((k) => source[k]?.length)
          .map(
            (k) =>
              label(k === "accept" ? "Acceptance criteria" : k) +
              source[k]
                .map((obj) => {
                  const target = g.byId.get(obj.node);
                  return (
                    "<div class=contract>" +
                    (target
                      ? btn(
                          "focus:" + target.idx,
                          target.name,
                          "Box",
                          "textlink",
                        )
                      : "<b>" +
                        esc(obj.name || obj.names?.join(", ")) +
                        "</b>") +
                    (obj.promise ? "<p>" + esc(obj.promise) + "</p>" : "") +
                    (obj.uses || []).map((v) => mono(v.name)).join(" ") +
                    (obj.budget
                      ? "<p>" +
                        esc(obj.budget.measure) +
                        " · " +
                        esc(obj.budget.under) +
                        "</p>"
                      : "") +
                    ["given", "when", "then", "takes", "gives"]
                      .filter((j) => obj[j])
                      .map(
                        (j) =>
                          "<p><b>" +
                          cap(j) +
                          "</b> " +
                          esc(
                            [obj[j]]
                              .flat()
                              .map((a) =>
                                typeof a === "string" ? a : JSON.stringify(a),
                              )
                              .join(", "),
                          ) +
                          "</p>",
                      )
                      .join("") +
                    "</div>"
                  );
                })
                .join(""),
          )
          .join("") +
        btn("tab:JSON", "View query JSON", "Braces", "border wide");
      return;
    }
    const links = (k, other, heading) => {
      const rel = g.edges.filter((e) => e[k] === n.id);
      return rel.length
        ? label(heading + " · " + rel.length) +
            rel
              .map((e) => {
                const v = g.byId.get(e[other]);
                return row(
                  "focus:" + v.idx,
                  kindIcon(v),
                  v.label,
                  e.kind +
                    (e.uses?.length
                      ? " · " + e.uses.map((t) => t.name).join(", ")
                      : ""),
                  "rel " + v.kind,
                  icon("ChevronRight", 14),
                );
              })
              .join("")
        : "";
    };
    const kids = g.nodes.filter((v) => v.parentIdx === s.sel);
    b.innerHTML =
      (n.source.intent
        ? "<p class=intent>" + esc(n.source.intent) + "</p>"
        : "") +
      (n.text
        ? btn("tab:Notes", "Read notes", "FileText", "border wide")
        : "") +
      (s.view !== "Neighbors" || s.focus !== s.sel
        ? btn("focus:" + n.idx, "Explore neighbors", "Focus", "primary wide")
        : "") +
      (n.kind === "feature" && s.view !== "Thread"
        ? btn("thread:" + n.idx, "Trace feature", "Route", "border wide")
        : "") +
      field(
        "Reference",
        mono(n.short) + tool("copyid", "Copy", "Copy full node ID"),
      ) +
      (n.parentIdx >= 0
        ? field(
            "Parent",
            btn(
              "focus:" + n.parentIdx,
              g.nodes[n.parentIdx].label,
              "",
              "textlink",
            ),
          )
        : "") +
      field("Evaluations", n.evals.total + " · " + esc(n.evals.status)) +
      (n.source.status ? field("Status", esc(n.source.status)) : "") +
      links("from", "to", "Outgoing") +
      links("to", "from", "Incoming") +
      (kids.length
        ? label("Contains · " + kids.length) +
          kids
            .map((k) =>
              row(
                "focus:" + k.idx,
                kindIcon(k),
                k.label,
                "",
                "rel " + k.kind,
                icon("ChevronRight", 14),
              ),
            )
            .join("")
        : "");
  }
  function dialog(t, html, cls = "") {
    unexpand();
    modal.className = cls;
    modal.innerHTML =
      "<div class=modhead><b>" +
      esc(t) +
      "</b>" +
      space +
      tool("close", "X", "Close dialog") +
      "</div>" +
      html;
    if (!modal.open) modal.showModal();
  }
  function bigread(name, value, type, initial) {
    dialog(name, "<div id=bigread></div>", "big");
    reader($("bigread"), name, value, type, initial);
  }
  function search() {
    workspace.search(dialog, g, sets, kindIcon, (d) => ({
      image: "Boxes",
      meta: "Forma",
    }));
  }
  function toast(t) {
    $("toast").textContent = t;
    $("toast").className = "up";
    clearTimeout(toast.timer);
    toast.timer = setTimeout(() => ($("toast").className = ""), 2000);
  }
  async function copy(text) {
    try {
      await navigator.clipboard.writeText(text);
      toast("Copied");
    } catch {
      dialog("Select and copy", "<textarea readonly id=fallback></textarea>");
      $("fallback").value = text;
      $("fallback").select();
    }
  }
  function halt() {}
  function dismiss() {
    unexpand();
    if (modal.open) modal.close();
    modal.replaceChildren();
  }
  root.addEventListener("click", (e) => {
    const b = e.target.closest("[data-act]");
    if (!b) {
      if (e.target === modal) dismiss();
      return;
    }
    const [a, v] = b.dataset.act.split(":");
    const idx = Number(v);
    const docEl = b.closest(".reader"),
      doc = docs.get(docEl);
    if (a === "format") return reader(docEl, doc.name, doc.value, doc.type, v);
    if (a === "bigdoc")
      return bigread(doc.name, doc.value, doc.type, doc.initial);
    if (a === "copydoc") return copy(doc.display);
    if (a === "copyid") return copy(n.id);
    if (a === "copyrun") return copy(g.source);
    if (a === "close") return dismiss();
    if (a === "expand") {
      dialog(n.name, "<div id=expanded></div>", "expanded");
      $("expanded").append($("inspect"));
      $("inspect").querySelector("[data-act=expand]").hidden = true;
      return;
    }
    if (a === "right" && modal.contains($("inspect"))) {
      dismiss();
      return;
    }
    if (modal.contains(b) && !modal.contains($("inspect"))) dismiss();
    if (a === "switch")
      return dialog(
        "Workspace",
        links.length
          ? links
              .filter(({ href }) =>
                /^https?:$/.test(new URL(href, location.href).protocol),
              )
              .map(
                ({ href, name }) =>
                  '<a class=row href="' +
                  esc(new URL(href, location.href).href) +
                  '">' +
                  esc(name) +
                  "</a>",
              )
              .join("")
          : row("datasets", "Boxes", title(g)),
      );
    if (a === "datasets")
      return dialog(
        "Choose product",
        sets
          .map((d) =>
            row(
              "data:" + d.idx,
              "Boxes",
              d.name,
              d.nodes.length + " nodes",
              "",
              d === g ? icon("Check") : "",
            ),
          )
          .join(""),
      );
    if (a === "about")
      return dialog(
        "Backend connection",
        "<div class=about><p>" +
          esc(connection) +
          " · " +
          esc(location.host) +
          "</p><p>Refresh every two seconds, paused during dialogs and replay. " +
          "Forma graph hash" +
          "</p>" +
          mono(g.source) +
          btn("copyrun", "Copy identifier", "Copy", "border wide") +
          "</div>",
      );
    if (a === "shortcuts")
      return dialog(
        "Keyboard shortcuts",
        "<div class=about>" +
          field("Search", "⌘ / Ctrl K") +
          field("Previous or next item", "↑ / ↓") +
          field("Fit graph", "F") +
          field("Toggle inspector", "I") +
          field("Close", "Esc") +
          "</div>",
      );
    if (a === "search") return search();
    if (a === "left") {
      navHide = !navHide;
      if (host.clientWidth < 720 && !navHide) insHide = true;
      panels();
      return header();
    }
    if (a === "right") {
      insHide = !insHide;
      if (compact && !insHide) navHide = true;
      panels();
      return header();
    }
    if (a === "back" || a === "next") {
      storeCamera();
      return history.go(a === "back" ? -1 : 1);
    }
    if (a === "toggle") {
      const key = g.nodes[idx].name;
      if (openGroups.has(key)) openGroups.delete(key);
      else openGroups.add(key);
      return sidebar();
    }
    if (a === "data") {
      go(base(idx), true);
      if (compact) {
        navHide = true;
        panels();
      }
      return;
    }
    if (a === "jump") {
      const [i, k] = v.split(",").map(Number);
      const t = base(i);
      t.sel = k;
      t.focus = k;
      insHide = false;
      go(t, true);
      if (compact) navHide = true;
      insHide = false;
      panels();
      return;
    }
    if (a === "tab") {
      go({ ...s, tab: v });
      return;
    }
    if (a === "view") {
      dismiss();
      const q = { ...s, view: v };
      if (v === "Neighbors") q.focus = s.sel;
      if (v === "Thread") {
        q.sel = n.kind === "feature" ? n.idx : s.feature;
        q.feature = q.sel;
        q.tab = "Details";
      }
      return go(q, true);
    }
    if (a === "thread") {
      dismiss();
      if (compact) navHide = true;
      insHide = false;
      return go(
        { ...s, view: "Thread", sel: idx, feature: idx, tab: "Details" },
        true,
      );
    }
    if (a === "focus" || a === "pick") {
      dismiss();
      return pick(idx, a === "focus");
    }
    if (a === "plus" || a === "minus")
      zoom(viewPos.zoom * (a === "plus" ? 1.3 : 1 / 1.3));
    if (a === "fit") pos(fit());
    if (a === "one") zoom(1);
    if (a === "center") reveal(true);
    if (["center", "plus", "minus", "fit", "one"].includes(a)) storeCamera();
  });
  function unexpand() {
    if (modal.contains($("inspect"))) {
      app.append($("inspect"));
      $("inspect").querySelector("[data-act=expand]").hidden = false;
    }
  }
  modal.addEventListener("close", () => {
    if (!modal.open) {
      unexpand();
      modal.replaceChildren();
    }
  });
  modal.addEventListener("cancel", unexpand);
  const keyTarget = standalone ? window : root;
  keyTarget.addEventListener(
    "keydown",
    (e) => {
      if (!s) return;
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        unexpand();
        return search();
      }
      if (
        modal.open ||
        e.composedPath()[0].matches?.("input,textarea,select") ||
        e.ctrlKey ||
        e.metaKey ||
        e.altKey
      )
        return;
      if (e.key === "Escape") {
        halt();
        if (compact) navHide = true;
        if (host.clientWidth < 720) insHide = true;
        panels();
      }
      if (e.key === "f" && canvas) pos(fit());
      if (e.key === "i") {
        insHide = !insHide;
        panels();
      }
      if (["ArrowDown", "ArrowUp"].includes(e.key) && canvas) {
        e.preventDefault();
        const ns = graph.nodes;
        pick(
          ns[
            (ns.findIndex((v) => v.idx === s.sel) +
              (e.key === "ArrowDown" ? 1 : -1) +
              ns.length) %
              ns.length
          ].idx,
        );
      }
    },
    { signal },
  );
  const resize = new ResizeObserver(() => {
    if (compact !== host.clientWidth < 920) {
      compact = host.clientWidth < 920;
      navHide = compact;
      insHide = host.clientWidth < 720;
      panels();
    }
  });
  resize.observe(host);
  let revision,
    connection = "Connecting";
  function status(message) {
    connection = message;
    const b = root.querySelector(".connection");
    if (b) {
      b.innerHTML = icon("Activity") + esc(message);
      b.classList.toggle("stale", message !== "Live");
    } else $("foot").textContent = message;
  }
  async function refresh() {
    try {
      if (clock || modal.open) {
        if (s) status("Paused");
        return;
      }
      const result = await load(revision);
      if (signal.aborted) return;
      if (clock || modal.open) {
        if (s) status("Paused");
        return;
      }
      if (!result?.data) {
        if (connection !== "Live") status("Live");
        return;
      }
      if (!result.data.length) {
        status("No data · retrying");
        return;
      }
      const previous = g,
        scroll = $("content").scrollTop,
        body = $("body")?.scrollTop;
      ingest(result.data);
      const next = decode();
      if (!s) go(next, true);
      else if (sets[next.i].revision === previous.revision) {
        s = next;
        g = sets[next.i];
        n = g.nodes[s.sel];
        sidebar();
      } else {
        const same = sets[next.i].ref === previous.ref;
        go(next, true, {
          cam: same ? viewPos : null,
          scroll: same ? scroll : 0,
        });
        if (same) $("body").scrollTop = body || 0;
        storeCamera();
      }
      revision = result.revision;
      status("Live");
    } catch (error) {
      console.error(error);
      status(s ? "Stale · retrying" : "Offline · retrying");
    } finally {
      if (!signal.aborted) timer = setTimeout(refresh, 2000);
    }
  }
  status(connection);
  refresh();
  return () => {
    clearTimeout(timer);
    clearTimeout(toast.timer);
    clearInterval(clock);
    resize.disconnect();
    observer?.disconnect();
    dispose?.();
    workspace.destroy();
  };
}
if (document.currentScript?.hasAttribute("data-standalone"))
  mountApp(document.getElementById("host"), {
    standalone: true,
    links: JSON.parse(document.currentScript.dataset.links || "[]"),
  });
