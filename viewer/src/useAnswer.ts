import { useEffect, useState } from "react";

export interface Answered<T> {
  data?: T;
  error?: string;
  loading: boolean;
}

/** What a question's state says for the question now asked: nothing of an earlier one. */
export function answerFor<T>(state: Answered<T> & { key: string | null }, key: string | null): Answered<T> {
  if (state.key !== key) return { loading: key !== null };
  const { key: _, ...answered } = state;
  return answered;
}

/**
 * Runs an asynchronous question again whenever `key` changes; a null key asks
 * nothing. What an earlier key answered is never returned for a later one.
 * `onError` hears every failure, such as a refusal the page shows as a screen.
 */
export function useAnswer<T>(key: string | null, ask: () => Promise<T>, onError?: (e: unknown) => void): Answered<T> {
  const [state, setState] = useState<Answered<T> & { key: string | null }>({ key, loading: key !== null });
  useEffect(() => {
    if (key === null) {
      setState({ key, loading: false });
      return;
    }
    let live = true;
    setState({ key, loading: true });
    ask().then(
      (data) => live && setState({ key, data, loading: false }),
      (e: unknown) => {
        if (!live) return;
        setState({ key, error: e instanceof Error ? e.message : String(e), loading: false });
        onError?.(e);
      },
    );
    return () => {
      live = false;
    };
    // the key names the question; `ask` and `onError` are rebuilt on each render
  }, [key]); // eslint-disable-line react-hooks/exhaustive-deps
  return answerFor(state, key);
}
