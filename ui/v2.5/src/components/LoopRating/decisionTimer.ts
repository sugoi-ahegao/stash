// fork: times how long a pick takes, counting only time the pair was actually in front
// of him: from the pair first playing to the answer, paused while the tab is hidden or
// the note box is open. Stored with the pick as decision_ms.
import { useCallback, useEffect, useRef } from "react";

export function useDecisionTimer(pairKey: string, noteOpen: boolean) {
  const started = useRef(false);
  const runningSince = useRef<number | null>(null); // null while paused
  const total = useRef(0);
  const paused = useRef({ hidden: document.hidden, note: noteOpen });

  const update = useCallback(() => {
    const now = performance.now();
    const shouldRun =
      started.current && !paused.current.hidden && !paused.current.note;
    if (shouldRun && runningSince.current === null) {
      runningSince.current = now;
    } else if (!shouldRun && runningSince.current !== null) {
      total.current += now - runningSince.current;
      runningSince.current = null;
    }
  }, []);

  // a new pair: reset, and wait for it to play
  // biome-ignore lint/correctness/useExhaustiveDependencies: reset on each new pair (pairKey)
  useEffect(() => {
    started.current = false;
    runningSince.current = null;
    total.current = 0;
  }, [pairKey]);

  useEffect(() => {
    paused.current.note = noteOpen;
    update();
  }, [noteOpen, update]);

  useEffect(() => {
    const on = () => {
      paused.current.hidden = document.hidden;
      update();
    };
    document.addEventListener("visibilitychange", on);
    return () => document.removeEventListener("visibilitychange", on);
  }, [update]);

  // the pair is on screen and playing: start the clock (once per pair)
  const onPlaying = useCallback(() => {
    if (started.current) return;
    started.current = true;
    update();
  }, [update]);

  // ms so far, or undefined if the pair never played
  const elapsed = useCallback((): number | undefined => {
    if (!started.current) return undefined;
    const running =
      runningSince.current === null
        ? 0
        : performance.now() - runningSince.current;
    return Math.round(total.current + running);
  }, []);

  return { onPlaying, elapsed };
}
