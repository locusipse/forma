import { problemsAt, rulesOf, type GraphDoc, type Loc, type Rule, type Subject, type System } from "./graph";

const at = (l: Loc) => (l.file ? `${l.file}:${l.line}` : "");

function Rules({ title, rules }: { title: string; rules: Rule[] }) {
  if (rules.length === 0) return null;
  return (
    <section>
      <h3>{title}</h3>
      <ul>
        {rules.map((r) => (
          <li key={r.id} title={at(r.loc)}>
            <code>{r.id}</code> <em>{r.kind}</em> {r.text}
          </li>
        ))}
      </ul>
    </section>
  );
}

function List({ title, items }: { title: string; items: string[] }) {
  if (items.length === 0) return null;
  return (
    <section>
      <h3>{title}</h3>
      <p>{items.join(", ")}</p>
    </section>
  );
}

export function Details({ doc, system, subject }: { doc: GraphDoc; system: System; subject: Subject | null }) {
  if (!subject) {
    return (
      <aside className="fv-details">
        <h2>{system.name}</h2>
        {system.version && <p>version {system.version}</p>}
        <p>
          {system.domains.length} domains, {system.features.filter((f) => !f.parked).length} features
          {system.features.some((f) => f.parked) && `, ${system.features.filter((f) => f.parked).length} parked`}
        </p>
        <p>Select a node to see its rules, what it needs, and whether its spec is stale.</p>
        {doc.problems.length > 0 && (
          <section>
            <h3>Problems</h3>
            <ul>
              {doc.problems.map((p, i) => (
                <li key={i} className={`fv-${p.severity}`}>
                  {at(p.loc)} {p.message} <code>{p.code}</code>
                </li>
              ))}
            </ul>
          </section>
        )}
      </aside>
    );
  }
  switch (subject.kind) {
    case "domain": {
      const d = subject.domain;
      return (
        <aside className="fv-details">
          <h2>domain {d.name}</h2>
          <p>
            level {d.level}
            {d.entry && `, entry ${d.entry}`}
            {d.parent && `, inside ${d.parent}`}
          </p>
          <p className="fv-loc">{at(d.loc)}</p>
          <List title="Uses" items={d.uses} />
          {d.interfaces.map((i) => (
            <section key={i.name}>
              <h3>
                {i.name} {i.frozen && <span className="fv-tag fv-frozen">frozen</span>}
              </h3>
              <p>{i.ops.join(", ")}</p>
            </section>
          ))}
          <Rules title="Invariants and quality" rules={d.rules} />
          <List title="Features in it" items={system.features.filter((f) => f.in === d.name).map((f) => f.name + (f.parked ? " (parked)" : ""))} />
          <Problems doc={doc} loc={d.loc} />
        </aside>
      );
    }
    case "feature": {
      const f = subject.feature;
      return (
        <aside className="fv-details">
          <h2>
            feature {f.name} {f.parked && <span className="fv-tag fv-parked">parked</span>}
          </h2>
          <p>
            in {f.in}
            {f.target && `, only for target ${f.target}`}
          </p>
          <p className="fv-loc">{at(f.loc)}</p>
          <List title="Needs" items={f.needs} />
          <List title="Touches" items={f.touches} />
          <List title="Calls" items={f.calls} />
          <Rules title="Rules" rules={f.rules} />
          <Problems doc={doc} loc={f.loc} />
        </aside>
      );
    }
    case "unit": {
      const u = subject.unit;
      return (
        <aside className="fv-details">
          <h2>unit {u.name}</h2>
          <p>
            target {subject.target.name}, domain {u.domain}
            {subject.target.paths[u.domain] && <>, <code>{subject.target.paths[u.domain]}</code></>}
          </p>
          <p>
            spec: <span className={`fv-tag fv-${u.status}`}>{u.status}</span>
          </p>
          <List title="Needs" items={u.needs} />
          <Rules title="Covers" rules={rulesOf(system, u.covers)} />
        </aside>
      );
    }
  }
}

function Problems({ doc, loc }: { doc: GraphDoc; loc: Loc }) {
  const ps = problemsAt(doc, loc);
  if (ps.length === 0) return null;
  return (
    <section>
      <h3>Problems in this file</h3>
      <ul>
        {ps.map((p, i) => (
          <li key={i}>
            {at(p.loc)} {p.message}
          </li>
        ))}
      </ul>
    </section>
  );
}
