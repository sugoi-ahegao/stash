// The bench page's results: everything Stash said about each, and the buttons
// that save the search as a test case. Names come from files and the library:
// React renders them as text, never as markup.
import { cn } from "cn";
import { useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";

import { BADGE, OVERALL, fileLine, sceneUrl, understoodLines } from "../../match.js";
import { stashMatch } from "../../stash.js";
import { detailLine } from "../view.js";
import { CHIP_CLASS, OVERALL_CLASS, VERDICT_CLASS } from "./verdict.js";

const FIRST_SHOWN = 8;

function SaveButton({ label, title, query, sceneId, settings, onSaved }) {
  const [state, setState] = useState({ saving: false });
  async function save() {
    setState({ saving: true });
    try {
      await stashMatch(settings).saveCase(query, sceneId);
      setState({ saved: true });
      onSaved();
    } catch (error) {
      setState({ error: error.message });
    }
  }
  return (
    <Button
      type="button"
      variant="outline"
      size="xs"
      className={cn(
        "shrink-0",
        state.saved && "border-success text-success dark:border-success",
        state.error && "border-destructive text-destructive dark:border-destructive",
      )}
      title={state.error ?? title}
      disabled={state.saving}
      onClick={save}
    >
      {state.saved ? "Saved" : label}
    </Button>
  );
}

function Match({ match, settings, children }) {
  return (
    <div className="flex items-center gap-2 border-t">
      <a
        className="min-w-0 flex-1 rounded-md px-1.5 py-2 hover:bg-card"
        href={sceneUrl(settings.stashUrl, match.sceneId)}
        target="_blank"
        rel="noreferrer"
      >
        <div className="flex items-start justify-between gap-2">
          <span className="font-semibold">{match.title || match.file}</span>
          <Badge variant="outline" className={VERDICT_CLASS[match.verdict]}>
            {BADGE[match.verdict]}
          </Badge>
        </div>
        <div className="text-[13px]">{detailLine(match, true)}</div>
        <div className="truncate font-mono text-[11px] text-muted-foreground">{fileLine(match)}</div>
        <div className="mt-1 flex flex-wrap items-center gap-1">
          {match.chips.map((chip, i) => (
            <Badge key={i} variant="outline" className={cn("px-1.5 py-0 text-[11px]", CHIP_CLASS[chip.tone])}>
              {chip.text}
            </Badge>
          ))}
          <span className="ml-auto font-mono text-[11px] text-muted-foreground">{Math.round(match.score)} pts</span>
        </div>
      </a>
      {children}
    </div>
  );
}

export function DetailedResults({ result, query, settings, onCaseSaved }) {
  const [all, setAll] = useState(false);
  const shown = all ? result.matches : result.matches.slice(0, FIRST_SHOWN);
  const save = { query, settings, onSaved: onCaseSaved };
  return (
    <div className="mt-2">
      <div className="flex items-center justify-between gap-2">
        <strong className={cn("text-base", OVERALL_CLASS[result.verdict])}>{OVERALL[result.verdict]}</strong>
        <SaveButton {...save} label="It's not in my library" title="Save a test case: this search should find nothing strongly" sceneId={0} />
      </div>
      <div className="my-1 text-xs text-muted-foreground">
        {understoodLines(result.understood).map((line) => (
          <div key={line}>{line}</div>
        ))}
      </div>
      {shown.map((match) => (
        <Match key={match.sceneId} match={match} settings={settings}>
          <SaveButton {...save} label="This one" title="Save this search and scene as a test case" sceneId={match.sceneId} />
        </Match>
      ))}
      {shown.length < result.matches.length && (
        <Button type="button" variant="link" size="sm" className="px-0" onClick={() => setAll(true)}>
          Show all {result.matches.length}
        </Button>
      )}
    </div>
  );
}
