import { useEffect } from "react";
import { useHistory, useLocation } from "react-router-dom";
import { ListFilterModel } from "src/models/list-filter/filter";

// fork: Back or Forward to a list puts the scroll position back too.
// docs/decisions/0016-back-undoes-list-changes.md

type History = ReturnType<typeof useHistory>;

// the page's scroll, and the table view's, which scrolls inside a box of its own
interface IPosition {
  y: number;
  table?: number;
}

const tableBox = () => document.querySelector(".table-list");

const read = (): IPosition => ({
  y: window.scrollY,
  table: tableBox()?.scrollTop,
});

// where each history entry was last scrolled to, by location.key
const positions = new Map<string | undefined, IPosition>();

// where the entry just gone back (or forward) to should end up, until its
// results are in
let pending: (IPosition & { pathname: string }) | undefined;

// ends the attempts to get there
let stop: (() => void) | undefined;

let tracking = false;

function cancel() {
  pending = undefined;
  stop?.();
}

// from the first list on, for as long as the app runs
function track(history: History) {
  if (tracking) return;
  tracking = true;

  let previous = history.location;
  positions.set(previous.key, read());

  // a scroll event comes after any navigation, so history.location is the
  // entry it belongs to
  window.addEventListener(
    "scroll",
    (e) => {
      if (e.target === document || e.target === tableBox()) {
        positions.set(history.location.key, read());
      }
    },
    { capture: true, passive: true }
  );

  // A page that redirects as it renders (a detail page naming its tab) does
  // so before this hears of the navigation that led there: hence nothing here
  // assumes the order, and an entry's position is kept as it's scrolled
  // rather than read on the way out.
  history.listen((location, action) => {
    if (action === "REPLACE") {
      // a replaced entry gets a new key: take its position along
      const kept = positions.get(previous.key);
      if (kept && previous.pathname === location.pathname) {
        positions.set(location.key, kept);
      }
    } else if (action === "PUSH") {
      cancel();
      positions.set(location.key, read());
    }
    previous = history.location;
  });

  // Runs after the router has rendered the entry gone to (hence the frame
  // useRestoreScroll waits), and before any scroll event can overwrite what's
  // kept for it.
  window.addEventListener("popstate", (e) => {
    cancel();
    const to = positions.get(e.state?.key);
    if (to) pending = { ...to, pathname: window.location.pathname };
  });

  // anyone scrolling for themselves wins
  for (const type of ["touchstart", "wheel", "mousedown", "keydown"]) {
    window.addEventListener(type, cancel, { passive: true });
  }
}

// cards size themselves after they arrive, so the page may not be tall enough
// yet: keep at it as it grows, for a few seconds at most
function scrollWhenTallEnough({ y, table }: IPosition) {
  const near = (a: number | undefined, b: number) =>
    a !== undefined && Math.abs(a - b) <= 1;
  const attempt = () => {
    window.scrollTo(0, y);
    const box = tableBox();
    if (box && table !== undefined) box.scrollTop = table;
    if (
      near(window.scrollY, y) &&
      (table === undefined || near(box?.scrollTop, table))
    ) {
      stop?.();
    }
  };
  const observer = new ResizeObserver(attempt);
  const timeout = window.setTimeout(() => stop?.(), 3000);
  stop = () => {
    observer.disconnect();
    window.clearTimeout(timeout);
    stop = undefined;
  };
  observer.observe(document.body);
  attempt();
}

export function useRestoreScroll(
  filter: ListFilterModel,
  loading: boolean,
  // as useFilterURL has it: only a list told otherwise leaves the URL alone
  active = true
) {
  const history = useHistory();
  const location = useLocation();

  useEffect(() => {
    if (active) track(history);
  }, [active, history]);

  useEffect(() => {
    if (!active || loading) return;

    // A frame later: the router renders a list with cached results, effects
    // and all, before the popstate listener above has run. And anything else
    // that scrolls on new results has by then.
    const frame = window.requestAnimationFrame(() => {
      if (pending?.pathname !== window.location.pathname) return;

      // not until the filter is the one the URL names. A URL may leave things
      // out, so compare what it reads as, not its text
      const named = filter.empty();
      named.configureFromQueryString(location.search);
      if (named.makeQueryParameters() !== filter.makeQueryParameters()) return;

      const to = pending;
      pending = undefined;
      scrollWhenTallEnough(to);
    });
    return () => window.cancelAnimationFrame(frame);
  }, [active, loading, filter, location]);
}
