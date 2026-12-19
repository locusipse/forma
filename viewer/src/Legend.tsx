import { EVAL_LEGEND, INSIDE_LEGEND } from "./arch";

/** What the colours and marks are. It sits below the drawing, so it covers no node. */
export function Legend() {
  return (
    <ul className="fv-legend" aria-label="colours">
      {EVAL_LEGEND.map((l) => (
        <li key={l.class}>
          <span className={`fv-swatch fv-eval-${l.class}`} /> {l.text}
        </li>
      ))}
      {INSIDE_LEGEND.map((l) => (
        <li key={`inside-${l.class}`}>
          <span className={`fv-swatch fv-inside-swatch-${l.class}`} /> {l.text}
        </li>
      ))}
    </ul>
  );
}
