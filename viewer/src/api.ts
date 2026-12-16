// The page's only way to the program: the routes of `forma serve`, asked
// with relative addresses so the page works wherever it is served from.
import { classifyGraphAnswer, type Answer, type Note } from "./arch";

export type Fetcher = (input: string, init?: RequestInit) => Promise<Response>;

const here: Fetcher = (input, init) => fetch(input, init);

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}

/** GET api/graph. A network failure is "none": there is no server. */
export async function loadGraph(f: Fetcher = here): Promise<Answer> {
  try {
    const r = await f("api/graph");
    return classifyGraphAnswer(r.status, await r.text());
  } catch {
    return { state: "none" };
  }
}

async function readJSON<T>(r: Response): Promise<T> {
  const text = await r.text();
  let body: unknown;
  try {
    body = JSON.parse(text);
  } catch {
    throw new ApiError(r.status, `${r.status}: not JSON`);
  }
  if (!r.ok) {
    const e = (body as { error?: string } | null)?.error;
    throw new ApiError(r.status, e ?? `${r.status}`);
  }
  return body as T;
}

/** The address of a query: its name and each argument as a `ref`. */
export function queryURL(name: string, refs: string[] = []): string {
  const q = refs.map((r) => `ref=${encodeURIComponent(r)}`).join("&");
  return `api/query/${name}${q ? `?${q}` : ""}`;
}

export async function query<T>(name: string, refs: string[] = [], f: Fetcher = here): Promise<T> {
  return readJSON<T>(await f(queryURL(name, refs)));
}

export async function listNotes(node: string, f: Fetcher = here): Promise<Note[]> {
  return readJSON<Note[]>(await f(`api/notes?node=${encodeURIComponent(node)}`));
}

export async function addNote(node: string, text: string, f: Fetcher = here): Promise<Note> {
  return readJSON<Note>(
    await f("api/notes", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ node, text }) }),
  );
}
