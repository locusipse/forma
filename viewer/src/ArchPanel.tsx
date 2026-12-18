import { useState, type ReactNode } from "react";
import { addNote, listNotes, query, refusalOf } from "./api";
import {
  evalClass,
  evalSummary,
  evalTag,
  insideLines,
  isComponent,
  isFeature,
  isRecord,
  paragraphs,
  productSummary,
  queueArgs,
  relationsOf,
  systemsOf,
  whereOf,
  type Answer,
  type ArchNode,
  type ArchProduct,
  type DependentsAnswer,
  type EvalItem,
  type EvalsAnswer,
  type Index,
  type Note,
  type NodeAnswer,
  type QueueAnswer,
  type ThreadAnswer,
} from "./arch";
import { useAnswer } from "./useAnswer";

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h3>{title}</h3>
      {children}
    </section>
  );
}

/** The status of one eval: a stale result that said fail keeps a red `was fail` tag beside `stale`. */
function EvalStatus({ e }: { e: EvalItem }) {
  const t = evalTag(e);
  return (
    <>
      <span className={`fv-tag fv-eval-${t.class}`}>{t.text}</span>
      {t.wasFail && <span className="fv-tag fv-was-fail">was fail</span>}
    </>
  );
}

function Failed({ error }: { error?: string }) {
  return error ? <p className="fv-error">{error}</p> : null;
}

function Links({ nodes, onSelect }: { nodes: ArchNode[]; onSelect: (id: string) => void }) {
  if (nodes.length === 0) return <p className="fv-none">none</p>;
  return (
    <ul>
      {nodes.map((n) => (
        <li key={n.id}>
          <button className="fv-link" onClick={() => onSelect(n.id)}>
            {n.name}
          </button>{" "}
          <span className="fv-tag">{n.kind}</span>
          {n.status && <span className="fv-tag">{n.status}</span>}
        </li>
      ))}
    </ul>
  );
}

/** What the panel shows with nothing selected: the product, with the intent and background the program answers for it. */
export function ProductPanel({ product, onRefused }: { product: ArchProduct; onRefused: (a: Answer) => void }) {
  const node = useAnswer(`product:${product.id}`, () => query<NodeAnswer>("node", [product.id]), (e) => {
    const a = refusalOf(e);
    if (a) onRefused(a);
  });
  const s = productSummary(node.data, product);
  return (
    <div className="fv-details">
      <h2>{s.name}</h2>
      <p>
        <span className="fv-tag">product</span>
      </p>
      <Failed error={node.error} />
      {s.intent && <p>{s.intent}</p>}
      {paragraphs(s.background ?? "").map((text, i) => (
        <p key={i}>{text}</p>
      ))}
      <p className="fv-none">Select a node to see what the program says about it.</p>
    </div>
  );
}

/** What the program answers about one selected node, and its notes. */
export function NodePanel({
  ix,
  id,
  onSelect,
  onThread,
  onRefused,
}: {
  ix: Index;
  id: string;
  onSelect: (id: string) => void;
  onThread: (id: string) => void;
  onRefused: (a: Answer) => void;
}) {
  const n = ix.byId.get(id);
  const refuse = (e: unknown) => {
    const a = refusalOf(e);
    if (a) onRefused(a);
  };
  const [rev, setRev] = useState(0);
  const ref = n?.name ?? "";
  const node = useAnswer(n ? `node:${id}` : null, () => query<NodeAnswer>("node", [ref]), refuse);
  const evals = useAnswer(n ? `evals:${id}` : null, () => query<EvalsAnswer>("evals", [ref]), refuse);
  const dependents = useAnswer(n && isComponent(n) ? `dependents:${id}` : null, () => query<DependentsAnswer>("dependents", [ref]), refuse);
  const thread = useAnswer(n && isFeature(n) ? `thread:${id}` : null, () => query<ThreadAnswer>("thread", [ref]), refuse);
  const notes = useAnswer(n ? `notes:${id}:${rev}` : null, () => listNotes(ref), refuse);
  if (!n) return null;
  const rel = relationsOf(ix, id);
  const a = node.data;
  return (
    <div className="fv-details">
      <h2>{n.name}</h2>
      <p>
        <span className="fv-tag">{n.kind}</span>
        <span className={`fv-tag fv-eval-${evalClass(n.evals)}`}>{evalSummary(n.evals)}</span>
        {n.flagged && <span className="fv-tag">flagged</span>}
        {n.audience && <span className="fv-tag">{n.audience}</span>}
      </p>
      {insideLines(n).map((line) => (
        <p key={line.class} className={`fv-inside-line fv-inside-line-${line.class}`}>
          Inside: {line.label}:{" "}
          {line.names.map((name, i) => {
            const target = ix.byName.get(name);
            return (
              <span key={name}>
                {i > 0 && ", "}
                {target ? (
                  <button className="fv-link" onClick={() => onSelect(target.id)}>
                    {name}
                  </button>
                ) : (
                  name
                )}
              </span>
            );
          })}
        </p>
      ))}
      <Failed error={node.error} />
      {a && (
        <>
          {a.intent && <p>{a.intent}</p>}
          {a.text && <p>{a.text}</p>}
          <dl className="fv-fields">
            {a.status && (
              <>
                <dt>status</dt>
                <dd>{a.status}</dd>
              </>
            )}
            {a.class && (
              <>
                <dt>class</dt>
                <dd>{a.class}</dd>
              </>
            )}
            {a.state && (
              <>
                <dt>state</dt>
                <dd>{a.state}</dd>
              </>
            )}
            {a.pattern && (
              <>
                <dt>pattern</dt>
                <dd>
                  {a.pattern}
                  {a.pattern_version ? ` ${a.pattern_version}` : ""}
                </dd>
              </>
            )}
            <dt>requires</dt>
            <dd>{a.requires}</dd>
            <dt>required by</dt>
            <dd>{a.required_by}</dd>
            <dt>where</dt>
            <dd className="fv-loc">
              {whereOf(a)}
            </dd>
          </dl>
        </>
      )}
      {isFeature(n) && (
        <p>
          <button onClick={() => onThread(id)}>Show thread</button>
        </p>
      )}
      <Section title="Evals">
        <Failed error={evals.error} />
        {evals.data && evals.data.evals.length === 0 && <p className="fv-none">none</p>}
        <ul>
          {evals.data?.evals.map((e) => (
            <li key={e.id}>
              <EvalStatus e={e} />{" "}
              <span className="fv-tag">{e.kind}</span> {e.text}
              {e.result?.detail && <div className="fv-sub">{e.result.detail}</div>}
              {e.result?.measured && <div className="fv-sub">measured {e.result.measured}</div>}
            </li>
          ))}
        </ul>
      </Section>
      {isRecord(n) ? (
        <Section title="About">
          <Links nodes={rel.about} onSelect={onSelect} />
          {rel.supersedes.length > 0 && <Links nodes={rel.supersedes} onSelect={onSelect} />}
        </Section>
      ) : (
        <Section title="Records about it">
          <Links nodes={rel.records} onSelect={onSelect} />
        </Section>
      )}
      {(rel.supersededBy.length > 0 || rel.cites.length > 0) && (
        <Section title="Superseded by, cites">
          <Links nodes={[...rel.supersededBy, ...rel.cites]} onSelect={onSelect} />
        </Section>
      )}
      {isComponent(n) && (
        <Section title="Features that depend on it">
          <Failed error={dependents.error} />
          <Links nodes={(dependents.data?.features ?? []).flatMap((f) => ix.byId.get(f.id) ?? [])} onSelect={onSelect} />
        </Section>
      )}
      {isFeature(n) && (
        <Section title="Thread">
          <Failed error={thread.error} />
          <Links nodes={(thread.data?.components ?? []).flatMap((c) => ix.byId.get(c.id) ?? [])} onSelect={onSelect} />
        </Section>
      )}
      <Section title="Notes">
        <Failed error={notes.error} />
        <ul>
          {notes.data?.map((note: Note) => (
            <li key={note.id}>
              {note.text}
              <div className="fv-sub">
                {note.at}
                {note.orphaned ? " (orphaned)" : ""}
              </div>
            </li>
          ))}
        </ul>
        {notes.data?.length === 0 && <p className="fv-none">none</p>}
        <NoteBox key={id} node={ref} onAdded={() => setRev((r) => r + 1)} onRefused={refuse} />
      </Section>
    </div>
  );
}

function NoteBox({ node, onAdded, onRefused }: { node: string; onAdded: () => void; onRefused: (e: unknown) => void }) {
  const [text, setText] = useState("");
  const [error, setError] = useState("");
  const submit = () => {
    const t = text.trim();
    if (!t) return;
    addNote(node, t).then(
      () => {
        setText("");
        setError("");
        onAdded();
      },
      (e: Error) => {
        setError(e.message);
        onRefused(e);
      },
    );
  };
  return (
    <div className="fv-notebox">
      <textarea value={text} onChange={(e) => setText(e.target.value)} placeholder="Add a note" rows={3} />
      <button onClick={submit} disabled={text.trim() === ""}>
        Add note
      </button>
      <Failed error={error} />
    </div>
  );
}

/** What waits on the author, oldest first, of one system or of all. */
export function QueuePanel({ ix, onSelect, onRefused }: { ix: Index; onSelect: (id: string) => void; onRefused: (a: Answer) => void }) {
  const [system, setSystem] = useState("");
  const q = useAnswer(
    `queue:${system}`,
    () => query<QueueAnswer>("queue", queueArgs(system)),
    (e) => {
      const a = refusalOf(e);
      if (a) onRefused(a);
    },
  );
  return (
    <div className="fv-details">
      <h2>Queue</h2>
      <label>
        system{" "}
        <select value={system} onChange={(e) => setSystem(e.target.value)}>
          <option value="">all</option>
          {systemsOf(ix.doc).map((s) => (
            <option key={s.id}>{s.name}</option>
          ))}
        </select>
      </label>
      <Failed error={q.error} />
      {q.data?.queue.length === 0 && <p className="fv-none">nothing waits on the author</p>}
      <ol className="fv-queue">
        {q.data?.queue.map((item) => (
          <li key={item.id}>
            <button className="fv-link" onClick={() => onSelect(item.id)}>
              {item.name}
            </button>{" "}
            <span className="fv-tag">{item.kind}</span>
            {item.system && <span className="fv-tag">{item.system}</span>}
            {item.intent && <div>{item.intent}</div>}
            <div className="fv-sub">
              {item.minted_at.slice(0, 10)}
              {item.about.length > 0 ? ` · about ${item.about.join(", ")}` : ""}
            </div>
          </li>
        ))}
      </ol>
    </div>
  );
}
