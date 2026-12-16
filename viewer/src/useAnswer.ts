import { useEffect, useState } from "react";

export interface Answered<T> {
  data?: T;
  error?: string;
  loading: boolean;
}

/** Runs an asynchronous question again whenever `key` changes; a null key asks nothing. */
export function useAnswer<T>(key: string | null, ask: () => Promise<T>): Answered<T> {
  const [state, setState] = useState<Answered<T>>({ loading: key !== null });
  useEffect(() => {
    if (key === null) {
      setState({ loading: false });
      return;
    }
    let live = true;
    setState({ loading: true });
    ask().then(
      (data) => live && setState({ data, loading: false }),
      (e: Error) => live && setState({ error: e.message, loading: false }),
    );
    return () => {
      live = false;
    };
    // the key names the question; `ask` is rebuilt on each render
  }, [key]); // eslint-disable-line react-hooks/exhaustive-deps
  return state;
}
