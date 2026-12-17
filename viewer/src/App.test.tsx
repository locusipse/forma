import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { Screen } from "./App";

describe("the page without a program", () => {
  it("says there is no program to ask and offers Try again", () => {
    const html = renderToStaticMarkup(<Screen answer={{ state: "none" }} ask={() => {}} onRefused={() => {}} />);
    expect(html).toContain("No program to ask");
    expect(html).toContain("<button>Try again</button>");
  });

  it("waits quietly before the first answer", () => {
    const html = renderToStaticMarkup(<Screen answer={undefined} ask={() => {}} onRefused={() => {}} />);
    expect(html).toContain("Looking for the program");
    expect(html).not.toContain("Try again");
  });
});
