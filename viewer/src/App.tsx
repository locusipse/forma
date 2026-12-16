import { useCallback, useEffect, useState } from "react";
import { loadGraph } from "./api";
import type { Answer } from "./arch";
import { ArchApp } from "./ArchApp";
import { IntentApp } from "./IntentApp";

/**
 * Served by `forma serve`, the page shows the architecture graph it
 * answers with. Anywhere else (a graph.json beside the page, a dropped file)
 * it shows the intent map as before.
 */
export function App() {
  const [answer, setAnswer] = useState<Answer | undefined>();
  const ask = useCallback(() => {
    loadGraph().then(setAnswer);
  }, []);
  useEffect(ask, [ask]);

  if (!answer) return <div className="fv-empty">Looking for the program…</div>;
  if (answer.state === "none") return <IntentApp />;
  if (answer.state === "error") {
    return (
      <div className="fv-empty">
        <h1>The program could not answer</h1>
        <p className="fv-error">{answer.message}</p>
        <button onClick={ask}>Try again</button>
      </div>
    );
  }
  if (answer.state === "refused") {
    return (
      <div className="fv-empty">
        <h1>The graph has errors</h1>
        <p className="fv-error">{answer.message}</p>
        <ul className="fv-problem-list">
          {answer.problems.map((p, i) => (
            <li key={i}>
              <span className="fv-loc">
                {p.file}:{p.line}:{p.col}
              </span>{" "}
              <span className="fv-tag">{p.severity}</span> <span className="fv-tag">{p.code}</span> {p.message}
            </li>
          ))}
        </ul>
        <button onClick={ask}>Try again</button>
      </div>
    );
  }
  return <ArchApp doc={answer.doc} onReload={ask} onRefused={setAnswer} />;
}
