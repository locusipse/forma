import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { domainGraph, featureGraph, graphFor, parseGraph, rulesOf, unitGraph } from "./graph";
import { layout } from "./layout";

// testdata/tic-tac-toe.json is what `forma graph` writes for the design's
// example; a Go test in the forma program keeps it current.
const doc = parseGraph(readFileSync(new URL("../testdata/tic-tac-toe.json", import.meta.url), "utf8"));
const ttt = doc.systems[0];

describe("parseGraph", () => {
  it("rejects what is not a graph document", () => {
    expect(() => parseGraph("nope")).toThrow(/not JSON/);
    expect(() => parseGraph('{"forma":"lock"}')).toThrow(/not a forma graph/);
    expect(() => parseGraph('{"forma":"graph","version":2,"systems":[],"problems":[]}')).toThrow(/version 2/);
  });
  it("reads the example", () => {
    expect(ttt.name).toBe("tic-tac-toe");
    // nothing implements rules.restart yet (P-188): the one finding
    expect(doc.problems.map((p) => [p.severity, p.code])).toEqual([["warning", "unimplemented-operation"]]);
  });
});

describe("domainGraph", () => {
  const g = domainGraph(ttt);
  it("puts each domain on its level", () => {
    expect(g.nodes.map((n) => [n.label, n.layer])).toEqual([
      ["board", 0],
      ["rules", 1],
      ["ui", 2],
    ]);
  });
  it("draws one edge per uses line, from user to used", () => {
    expect(g.edges.map((e) => `${e.source}>${e.target}`).sort()).toEqual(["d:rules>d:board", "d:ui>d:rules"]);
  });
  it("tags a domain whose interface is frozen", () => {
    expect(g.nodes.find((n) => n.label === "rules")?.tags).toContain("frozen");
    expect(g.nodes.find((n) => n.label === "board")?.tags).not.toContain("frozen");
  });
});

describe("featureGraph", () => {
  it("shows a target's own features only for that target", () => {
    const c = featureGraph(ttt, "terminal-c").nodes.map((n) => n.label);
    const w = featureGraph(ttt, "web").nodes.map((n) => n.label);
    expect(c).toContain("keyboard-pick");
    expect(c).not.toContain("click-pick");
    expect(w).toContain("click-pick");
    expect(featureGraph(ttt).nodes.map((n) => n.label)).not.toContain("keyboard-pick");
  });
  it("keeps parked features, tagged, with dashed edges", () => {
    const g = featureGraph(ttt, "web");
    const parked = g.nodes.filter((n) => n.tags.includes("parked")).map((n) => n.label);
    for (const e of g.edges) {
      const ends = [e.source, e.target].map((id) => id.slice(2));
      expect(e.dashed).toBe(ends.some((x) => parked.includes(x)));
    }
  });
  it("draws needs from the feature to what it needs", () => {
    const g = featureGraph(ttt, "terminal-c");
    expect(g.edges.map((e) => `${e.source}>${e.target}`)).toContain("f:keyboard-pick>f:play");
  });
});

describe("unitGraph", () => {
  it("lists the units in build order, numbered, with their status", () => {
    const g = unitGraph(ttt, "terminal-c");
    expect(g.nodes.map((n) => n.label)).toEqual([
      "1. board",
      "2. place-mark",
      "3. detect-outcome",
      "4. game-view",
      "5. play",
      "6. keyboard-pick",
    ]);
    // no partition was written for the fixture, so every unit is new
    expect(g.nodes.every((n) => n.tags.includes("new"))).toBe(true);
  });
  it("is empty for an unknown target", () => {
    expect(unitGraph(ttt, "nope").nodes).toEqual([]);
    expect(graphFor(ttt, "units").nodes).toEqual([]);
  });
});

describe("rulesOf", () => {
  it("finds a unit's rules by id across domains and features", () => {
    const u = ttt.targets[0].units.find((x) => x.name === "place-mark")!;
    const rules = rulesOf(ttt, u.covers);
    expect(rules.find((r) => r.id === "place-mark.2")?.text).toMatch(/occupied cell/);
    expect(rules.find((r) => r.id === "rejections.1")).toMatchObject({ kind: "must", text: "every rejected request says why" });
  });
});

describe("layout", () => {
  it("places higher levels above lower ones", async () => {
    const pos = await layout(domainGraph(ttt));
    const y = (n: string) => pos.get(`d:${n}`)!.y;
    expect(y("ui")).toBeLessThan(y("rules"));
    expect(y("rules")).toBeLessThan(y("board"));
  });
  it("places every node of every view", async () => {
    for (const view of ["domains", "features", "units"] as const) {
      const g = graphFor(ttt, view, "terminal-c");
      const pos = await layout(g);
      expect(pos.size).toBe(g.nodes.length);
    }
  });
});
