// The "do I already have this?" search box, searching as you type, in the panel
// and on the bench page. Each page draws the results its own way.
import { cn } from "cn";
import { useCallback, useEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";

import { stashMatch } from "../../stash.js";
import { TYPE_DELAY_MS, debounced } from "../view.js";
import { ClearIcon, SearchIcon } from "./toolbar-icons.jsx";

// useSearch holds one search. settings() gives the current Stash URL and key;
// lastKey is where the last search is kept for this session.
export function useSearch({ settings, lastKey }) {
  const input = useRef(null);
  const [text, setText] = useState("");
  // null, { searching }, { error } or { result, query }; id is the run's, so a
  // new result starts with fresh buttons
  const [output, setOutput] = useState(null);
  const latest = useRef(0);
  const searched = useRef("");
  const current = useRef(settings);
  current.current = settings;

  // Only the latest run's answer is shown: a slow one for older text is dropped.
  const run = useCallback(async (query) => {
    const id = ++latest.current;
    searched.current = query;
    if (!query) {
      setOutput(null);
      return;
    }
    // the old results stay up until the new ones arrive
    setOutput((shown) => (shown?.result ? shown : { id, searching: true }));
    try {
      const result = await stashMatch(current.current()).search(query);
      if (id === latest.current) setOutput({ id, query, result });
    } catch (error) {
      if (id === latest.current) setOutput({ id, error: error.message });
    }
  }, []);

  const [later] = useState(() => debounced(run, TYPE_DELAY_MS));
  // kept so the panel, which every page load starts afresh, comes back to it
  const remember = (query) => chrome.storage.session.set({ [lastKey]: query });

  // searches at once
  const search = useCallback(
    (value) => {
      later.cancel();
      setText(value);
      remember(value.trim());
      return run(value.trim());
    },
    [run, later],
  );

  // searches once the typing pauses; an emptied box clears at once
  const type = useCallback(
    (value) => {
      setText(value);
      const query = value.trim();
      remember(query);
      later.cancel();
      if (!query) run("");
      else if (query !== searched.current) later(query);
    },
    [run, later],
  );

  const rerun = useCallback(() => run(searched.current), [run]);

  // the last search comes back, unless something was typed already
  const restore = useCallback(async () => {
    const stored = (await chrome.storage.session.get(lastKey))[lastKey];
    if (!stored || input.current.value) return;
    flushSync(() => setText(stored));
    await run(stored);
  }, [run]);

  return { input, text, output, search, type, rerun, restore, settings: () => current.current() };
}

// The Scenes page's search bar (ui/v2.5 List/ToolbarSearch.tsx); its styles are
// in ../index.css.
export function SearchBox({ search, className, autoFocus }) {
  return (
    <form
      role="search"
      className={cn("toolbar-search", search.text && "has-value", className)}
      onClick={() => search.input.current.focus()}
      onSubmit={(event) => {
        event.preventDefault();
        search.search(search.text);
      }}
    >
      <SearchIcon className="toolbar-search-icon" />
      <input
        ref={search.input}
        className="toolbar-search-input"
        type="search"
        placeholder="Do I have this? Paste a name"
        aria-label="Do I already have this?"
        spellCheck={false}
        autoComplete="off"
        autoFocus={autoFocus}
        value={search.text}
        onChange={(event) => search.type(event.target.value)}
      />
      {search.text && (
        <button type="button" className="toolbar-search-clear" aria-label="Clear" title="Clear" onClick={() => search.search("")}>
          <ClearIcon />
        </button>
      )}
    </form>
  );
}

// Searching and errors; children draws a result.
export function SearchOutput({ output, className, children }) {
  if (!output) return null;
  return (
    <div className={cn("wrap-anywhere", className)}>
      {output.searching && <div className="text-xs text-muted-foreground">Searching…</div>}
      {output.error && <p className="text-xs text-destructive">{output.error}</p>}
      {output.result && children(output)}
    </div>
  );
}
