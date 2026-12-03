// The full-tab page: the ranking's weights, a search, and the test bench. Cases
// are searches with the scene each should find: yours, saved from real
// searches, and generated ones made from the library. Stash keeps them and the
// weights; the bench runs again whenever either changes.
import { cn } from "cn";
import { useEffect, useRef, useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Slider } from "@/components/ui/slider";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";

import { byShape, changedKnobs, listedCases, markText, percent, rates, sceneUrl, summaryLine } from "../match.js";
import { stashMatch } from "../stash.js";
import { DetailedResults } from "./components/detailed-results.jsx";
import { SearchBox, SearchOutput, useSearch } from "./components/search.jsx";
import { MARK_CLASS } from "./components/verdict.js";
import { knobText, oneAtATime } from "./view.js";

const PAGE = 40;
const BENCH_SEARCH = "lastSearch:bench";
const SAVE_MS = 400;

function Toggle({ label, checked, onChange }) {
  return (
    <Label className="cursor-pointer">
      <Checkbox checked={checked} onCheckedChange={(value) => onChange(value === true)} />
      {label}
    </Label>
  );
}

function ShapeTable({ cases }) {
  if (!cases.length) return null;
  return (
    <Table className="mb-4 text-xs">
      <TableHeader>
        <TableRow>
          <TableHead className="h-7">Generated shape</TableHead>
          <TableHead className="h-7 w-24">1st</TableHead>
          <TableHead className="h-7 w-24">Top 3</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {[...byShape(cases)].map(([shape, group]) => {
          const r = rates(group);
          return (
            <TableRow key={shape}>
              <TableCell className="py-1">{shape}</TableCell>
              {r.found ? (
                <>
                  <TableCell className="py-1 font-mono">{percent(r.first, r.found)}</TableCell>
                  <TableCell className="py-1 font-mono">{percent(r.top3, r.found)}</TableCell>
                </>
              ) : (
                <TableCell className="py-1 font-mono" colSpan={2}>
                  quiet {percent(r.quiet, r.absent)}
                </TableCell>
              )}
            </TableRow>
          );
        })}
      </TableBody>
    </Table>
  );
}

const WRAP = "align-top whitespace-normal wrap-anywhere";

function CaseRow({ c, stashUrl, onSearch, onDelete }) {
  return (
    <TableRow>
      <TableCell className="align-top">
        <Badge variant="outline" className={MARK_CLASS[c.mark]}>
          {markText(c)}
        </Badge>
      </TableCell>
      <TableCell className={WRAP}>
        <button type="button" className="text-left underline-offset-4 hover:text-primary hover:underline" title="Search this" onClick={() => onSearch(c.query)}>
          {c.query}
        </button>
        <div className="text-muted-foreground">{c.source === "mine" ? "yours" : `generated: ${c.shape}`}</div>
      </TableCell>
      <TableCell className={WRAP}>
        Expected:{" "}
        {c.sceneId ? (
          <a className="underline underline-offset-4 hover:text-primary" href={sceneUrl(stashUrl, c.sceneId)} target="_blank" rel="noreferrer">
            {c.expected || `scene ${c.sceneId}, no longer there`}
          </a>
        ) : (
          "not in the library"
        )}
        {c.mark !== "pass" && c.top && <div className="text-muted-foreground">Came first: {c.top}</div>}
      </TableCell>
      <TableCell className="align-top">
        {c.source === "mine" && (
          <Button type="button" variant="outline" size="xs" onClick={() => onDelete(c.id)}>
            Delete
          </Button>
        )}
      </TableCell>
    </TableRow>
  );
}

function Summary({ cases }) {
  const mine = cases.filter((c) => c.source === "mine");
  const made = cases.filter((c) => c.source !== "mine");
  return (
    <div className="font-semibold">
      <div>
        {mine.length
          ? summaryLine("Yours", mine)
          : "No cases of yours yet: search, then press “This one” on the right scene."}
      </div>
      <div>{summaryLine("Generated", made)}</div>
    </div>
  );
}

// The bench's cases and how they rank now.
function useBench(api) {
  const [view, setView] = useState({ generated: false, failuresOnly: false, limit: PAGE });
  const [data, setData] = useState(null);
  const [status, setStatus] = useState({ text: "" });
  // read by a run already under way, so it can't wait for a render
  const generated = useRef(false);
  const showError = (error) => setStatus({ text: error.message, error: true });

  const [run] = useState(() => {
    const queued = oneAtATime(async () => {
      setStatus({ text: "Running the cases…" });
      setData(await api.bench(generated.current));
      setStatus({ text: "" });
    });
    return () => queued().catch(showError);
  });

  async function act(action) {
    try {
      await action();
      await run();
    } catch (error) {
      showError(error);
    }
  }

  function toggle(key, value) {
    setView((v) => ({ ...v, [key]: value, limit: PAGE }));
    if (key === "generated") {
      generated.current = value;
      run();
    }
  }

  const more = () => setView((v) => ({ ...v, limit: v.limit + PAGE }));

  return { view, data, status, run, act, toggle, more, showError };
}

function Bench({ bench, api, stashUrl, onSearch }) {
  const { view, data, status, run, act, toggle, more } = bench;
  const listed = data ? listedCases(data.cases, view.failuresOnly) : [];
  return (
    <section>
      <h2 className="mb-2 text-base font-semibold">Test bench</h2>
      <div className={cn("text-xs empty:hidden", status.error ? "text-destructive" : "text-muted-foreground")} aria-live="polite">
        {status.text}
      </div>
      {data && (
        <>
          <Summary cases={data.cases} />
          <div className="my-3 flex flex-wrap items-center gap-5">
            <Toggle label={`Generated cases (${data.generatedTotal})`} checked={view.generated} onChange={(v) => toggle("generated", v)} />
            <Toggle label="Only close and missed" checked={view.failuresOnly} onChange={(v) => toggle("failuresOnly", v)} />
            {view.generated && (
              <Button type="button" variant="outline" size="xs" onClick={() => act(() => api.generateCases())}>
                {data.generatedTotal ? "Regenerate" : "Generate"}
              </Button>
            )}
          </div>
          <ShapeTable cases={data.cases.filter((c) => c.source !== "mine")} />
          <Table className="table-fixed text-xs">
            <colgroup>
              <col className="w-24" />
              <col />
              <col />
              <col className="w-20" />
            </colgroup>
            <TableBody className="border-t">
              {listed.slice(0, view.limit).map((c) => (
                <CaseRow
                  key={`${c.source}-${c.id}`}
                  c={c}
                  stashUrl={stashUrl}
                  onSearch={onSearch}
                  onDelete={(id) => act(() => api.deleteCase(id))}
                />
              ))}
            </TableBody>
          </Table>
          {listed.length > view.limit && (
            <Button type="button" variant="link" size="sm" className="px-0" onClick={more}>
              Show more ({listed.length - view.limit} left)
            </Button>
          )}
        </>
      )}
    </section>
  );
}

function Tuning({ knobs, error, onChange }) {
  if (error) return <p className="text-xs text-destructive">{error}</p>;
  if (!knobs) return null;
  return (
    <div className="flex flex-col gap-4">
      {knobs.map((k) => (
        <div key={k.key} className="grid gap-2 text-xs">
          <div className="flex justify-between gap-3">
            <span>{k.label}</span>
            <span className={cn("font-mono whitespace-nowrap", k.value === k.default ? "text-muted-foreground" : "text-warning")}>
              {knobText(k)}
            </span>
          </div>
          <Slider
            // the theme's muted track is hard to see on a card
            className="[&_[data-slot=slider-track]]:bg-border"
            aria-label={k.label}
            min={k.min}
            max={k.max}
            step={k.step}
            value={[k.value]}
            onValueChange={([value]) => onChange(knobs.map((other) => (other.key === k.key ? { ...other, value } : other)))}
          />
        </div>
      ))}
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={knobs.every((k) => k.value === k.default)}
        onClick={() => onChange(knobs.map((k) => ({ ...k, value: k.default })))}
      >
        Reset to defaults
      </Button>
    </div>
  );
}

export function BenchPage({ initial: settings }) {
  const [api] = useState(() => stashMatch(settings));
  const bench = useBench(api);
  const search = useSearch({ settings: () => settings, lastKey: BENCH_SEARCH });
  const [knobs, setKnobs] = useState(null);
  const [tuningError, setTuningError] = useState(null);
  const timer = useRef();
  const top = useRef(null);

  useEffect(() => {
    (async () => {
      try {
        setKnobs((await api.tuning()).knobs);
      } catch (error) {
        setTuningError(error.message);
      }
      await search.restore();
      await bench.run();
    })();
  }, []);

  function changeKnobs(next) {
    setKnobs(next);
    clearTimeout(timer.current);
    timer.current = setTimeout(async () => {
      try {
        await api.saveTuning(changedKnobs(next));
        search.rerun();
        await bench.run();
      } catch (error) {
        bench.showError(error);
      }
    }, SAVE_MS);
  }

  function searchCase(query) {
    search.search(query);
    top.current.scrollIntoView({ behavior: "smooth" });
  }

  return (
    <div className="mx-auto max-w-[1500px] px-5 py-4">
      <header className="mb-4 flex items-center gap-2">
        <img src="icons/falcon-32.png" alt="" width="24" height="24" className="rounded-sm" />
        <h1 className="text-lg font-semibold tracking-wide">Library check: tuning and test bench</h1>
      </header>
      <div className="grid grid-cols-[340px_minmax(0,1fr)] items-start gap-6">
        {/* the knobs stay in view while the cases scroll */}
        <Card className="sticky top-3 max-h-[calc(100vh-24px)] gap-3 overflow-y-auto px-4 py-4">
          <h2 className="text-base font-semibold">Match tuning</h2>
          <Tuning knobs={knobs} error={tuningError} onChange={changeKnobs} />
        </Card>
        <main className="flex min-w-0 flex-col gap-3">
          <div ref={top}>
            <SearchBox search={search} autoFocus />
            <SearchOutput output={search.output}>
              {({ id, query, result }) => (
                <DetailedResults key={id} query={query} result={result} settings={settings} onCaseSaved={bench.run} />
              )}
            </SearchOutput>
          </div>
          <Bench bench={bench} api={api} stashUrl={settings.stashUrl} onSearch={searchCase} />
        </main>
      </div>
    </div>
  );
}
