// The panel's results, in Stash's order, as cards like the Scenes page's, one to
// a row: thumbnail on the left, title, studio · date, performers and the match row beside it.
// One thing says why: the match row, the same four pips on every card (view.js
// pips). Names are rendered as text, never as markup.
import { cn } from "cn";
import { FilmIcon } from "lucide-react";
import { useState } from "react";

import { Button } from "@/components/ui/button";

import { sceneUrl } from "../../match.js";
import { detailLine, hoverText, pips, thumbnailUrl } from "../view.js";
import { PIP_CLASS } from "./verdict.js";

const FIRST_SHOWN = 8;
const PERFORMERS_NAMED = 2;

// Many screenshots are black in this library on purpose: the text carries the card.
function Thumbnail({ match, settings }) {
  const [broken, setBroken] = useState(false);
  return (
    <div className="flex aspect-video w-36 shrink-0 items-center justify-center self-center overflow-hidden bg-black text-muted-foreground">
      {broken ? (
        <FilmIcon className="size-5" />
      ) : (
        <img className="size-full object-contain" src={thumbnailUrl(settings, match.sceneId)} alt="" loading="lazy" onError={() => setBroken(true)} />
      )}
    </div>
  );
}

// One line, the ones that were typed first; the count of the rest is never cut off.
function Performers({ match }) {
  const typed = match.hits?.performers ?? [];
  const names = [...(match.performers ?? [])].sort((a, b) => typed.includes(b) - typed.includes(a));
  const rest = names.length - PERFORMERS_NAMED;
  return (
    <div data-performers className="flex gap-1 text-[11px] text-muted-foreground">
      <span className="truncate">{names.slice(0, PERFORMERS_NAMED).join(", ") || "\u00a0"}</span>
      {rest > 0 && <span className="shrink-0">+{rest}</span>}
    </div>
  );
}

function Pips({ match, query, understood }) {
  return (
    <div className="grid flex-1 grid-cols-4 gap-1">
      {pips(match, query, understood).map((pip) => (
        <span key={pip.key} data-pip={pip.key} data-tone={pip.tone} title={pip.detail} className={cn("truncate rounded-full text-center text-[10px] leading-[18px] font-semibold", PIP_CLASS[pip.tone])}>
          {pip.label}
        </span>
      ))}
    </div>
  );
}

function Card({ match, query, understood, settings, index }) {
  return (
    <a
      data-card
      className={cn(
        "flex shrink-0 overflow-hidden rounded-[3px] bg-black ring-1 ring-border transition-shadow duration-150 hover:ring-input",
        "animate-in fill-mode-backwards duration-200 fade-in slide-in-from-bottom-1",
      )}
      style={{ animationDelay: `${index * 25}ms` }}
      href={sceneUrl(settings.stashUrl, match.sceneId)}
      target="_blank"
      rel="noreferrer"
      title={hoverText(match)}
    >
      <Thumbnail match={match} settings={settings} />
      <div className="flex min-w-0 flex-1 flex-col gap-1 p-2">
        <div className="line-clamp-2 text-[13px] leading-snug font-medium">{match.title || match.file}</div>
        <div className="truncate text-[11px] text-muted-foreground">{detailLine(match) || "\u00a0"}</div>
        <Performers match={match} />
        <div className="mt-auto flex items-center gap-1.5 pt-1">
          <Pips match={match} query={query} understood={understood} />
          <span data-score className="w-5 shrink-0 text-right font-mono text-[11px] text-muted-foreground">
            {match.percent}
          </span>
        </div>
      </div>
    </a>
  );
}

export function CompactResults({ result, query, settings }) {
  // the result shown in full: a new one starts short again
  const [allOf, setAllOf] = useState(null);
  if (!result.matches.length) return <div className="animate-in px-1 py-2 text-xs text-muted-foreground fade-in">Nothing found</div>;
  const shown = allOf === result ? result.matches : result.matches.slice(0, FIRST_SHOWN);
  return (
    <div className="flex flex-col gap-3 p-px">
      {shown.map((match, i) => (
        <Card key={match.sceneId} match={match} query={query} understood={result.understood} settings={settings} index={Math.min(i, FIRST_SHOWN)} />
      ))}
      {shown.length < result.matches.length && (
        <Button type="button" variant="ghost" size="xs" className="self-start text-muted-foreground" onClick={() => setAllOf(result)}>
          {result.matches.length - shown.length} more
        </Button>
      )}
    </div>
  );
}
