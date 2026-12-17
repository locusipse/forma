import { useCallback, useEffect, useState } from "react";
import { loadGraph } from "./api";
import type { Answer } from "./arch";
import { ArchApp } from "./ArchApp";

/**
 * Served by `forma serve`, the page shows the architecture graph it
 * answers with. Anywhere else it says that it has no program to ask.
 */
export function App() {
  const [answer, setAnswer] = useState<Answer | undefined>();
  const ask = useCallback(() => {
    loadGraph().then(setAnswer);
  }, []);
  useEffect(ask, [ask]);

  return <Screen answer={answer} ask={ask} onRefused={setAnswer} />;
}

/** What the page shows for the program's answer, or for none yet. */
export function Screen({ answer, ask, onRefused }: { answer: Answer | undefined; ask: () => void; onRefused: (a: Answer) => void }) {
  if (!answer) return <div className="fv-empty">Looking for the program…</div>;
  if (answer.state === "none") {
    return (
      <div className="fv-empty">
        <h1>No program to ask</h1>
        <p>This page draws the architecture graph that forma serve answers with. Serve it with forma serve &lt;folder&gt; --page &lt;this folder&gt;.</p>
        <button onClick={ask}>Try again</button>
      </div>
    );
  }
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
  return <ArchApp doc={answer.doc} onReload={ask} onRefused={onRefused} />;
}
