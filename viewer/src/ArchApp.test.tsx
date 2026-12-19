import { readFileSync } from "node:fs";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { classifyGraphAnswer, type ArchDoc } from "./arch";
import { ArchApp } from "./ArchApp";

const load = (file: string): ArchDoc => {
  const a = classifyGraphAnswer(200, readFileSync(new URL(`../testdata/${file}`, import.meta.url), "utf8"));
  if (a.state !== "view") throw new Error(`${file} is not a graph-view document`);
  return a.doc;
};
const render = (doc: ArchDoc) => renderToStaticMarkup(<ArchApp doc={doc} onReload={() => {}} onRefused={() => {}} />);

describe("the page opened on a graph", () => {
  for (const [file, name, count] of [
    ["lending-desk.graph-view.json", "lending-desk", 15],
    ["game-engine.graph-view.json", "game-engine", 27],
  ] as const) {
    const html = render(load(file));
    it(`starts the breadcrumb at the product's name (${name})`, () => {
      expect(html).toMatch(new RegExp(`<nav class="fv-crumbs"[^>]*><button class="fv-link"[^>]*>${name}</button>`));
      expect(html).not.toContain(">atlas<");
    });
    it(`shows the product in the panel with nothing selected (${name})`, () => {
      expect(html).toMatch(new RegExp(`<div class="fv-details"><h2>${name}</h2>`));
    });
    it(`counts the product among the nodes (${name})`, () => {
      expect(html).toContain(`${count} nodes`);
    });
    it(`keeps the legend out of the drawing (${name})`, () => {
      // the legend follows the drawing's own box, so it covers none of it
      const legend = html.indexOf('<ul class="fv-legend"');
      expect(legend).toBeGreaterThan(html.indexOf('<div class="fv-flow">'));
      expect(html.slice(html.indexOf('<div class="fv-flow">'), legend)).toMatch(/<\/div>$/);
    });
  }

  it("says atlas when the server names no product", () => {
    const doc = { ...load("lending-desk.graph-view.json"), product: undefined };
    expect(render(doc)).toContain(">atlas<");
  });
});

describe("the legend's style", () => {
  it("does not float over the drawing", () => {
    const css = readFileSync(new URL("./style.css", import.meta.url), "utf8");
    const rule = css.match(/\.fv-legend\s*\{[^}]*\}/)?.[0] ?? "";
    expect(rule).not.toBe("");
    expect(rule).not.toMatch(/position:\s*absolute/);
  });
});
