// fork: what the loop taste model has learned so far, kept small and out of the way.
import React, { useState } from "react";
import { Button } from "react-bootstrap";
import * as GQL from "src/core/generated-graphql";

// plain words for the detector features (pkg/looprating FeatureNames)
const featureLabels: Record<string, string> = {
  final: "detector score",
  rhythm: "rhythm",
  intensity: "intensity",
  motion_rel: "motion",
  explicitness: "explicitness",
  graphic_area: "close-up area",
  face_frac: "face visible",
  luma: "brightness",
  steady: "steady camera",
  centre_ratio: "centred motion",
  position: "later in scene",
  loop_dur: "loop length",
  seam_ratio: "rough seam",
};

const pct = (v?: number | null) =>
  v === null || v === undefined ? "–" : `${Math.round(v * 100)}%`;

export const LoopModelReadoutView: React.FC<{
  readout?: GQL.LoopModelReadoutQuery["loopModelReadout"];
  stats?: GQL.LoopRatingStatsQuery["loopRatingStats"];
  onRefit: () => void;
  onImport: () => void;
}> = ({ readout, stats, onRefit, onImport }) => {
  const [open, setOpen] = useState(false);
  const cur = readout?.current;
  const prev = readout?.previous;

  let summary: string;
  if (!cur || cur.accuracy === null || cur.accuracy === undefined) {
    summary = `Model: needs a few more picks (${cur?.picks ?? stats?.decisive_picks ?? 0} so far)`;
  } else {
    summary = `Model predicts ${pct(cur.accuracy)} of your picks`;
    if (prev?.accuracy !== null && prev?.accuracy !== undefined)
      summary += ` (was ${pct(prev.accuracy)})`;
    summary += ` · detector alone ${pct(cur.baseline_accuracy)}`;
  }
  const top = (cur?.weights ?? []).slice(0, 3);

  return (
    <div className="loop-rating-readout">
      <button
        type="button"
        className="btn btn-link loop-rating-readout-toggle"
        onClick={() => setOpen(!open)}
      >
        {summary}
        {top.length > 0 && cur?.accuracy != null && (
          <span className="loop-rating-top">
            {" · "}
            {top
              .map(
                (w) =>
                  `${featureLabels[w.name] ?? w.name} ${w.weight >= 0 ? "↑" : "↓"}`
              )
              .join(", ")}
          </span>
        )}
      </button>
      {open && cur && (
        <div className="loop-rating-readout-detail">
          <p>
            {cur.picks} A/B picks. Leave-one-out: each pick is predicted by a
            model fitted on the others. Shown-first loop won{" "}
            {pct(cur.first_shown_pick_rate)} (bias{" "}
            {cur.first_shown_weight.toFixed(2)}). Repeated pairs answered the
            same: {pct(cur.repeat_agreement)} of {cur.repeats}. Same-scene picks{" "}
            {pct(cur.same_scene_accuracy)} of {cur.same_scene_picks}, two-scene
            picks {pct(cur.cross_scene_accuracy)} of {cur.cross_scene_picks}.
          </p>
          <table className="table table-sm">
            <thead>
              <tr>
                <th>Feature</th>
                <th>Weight</th>
                <th>Change</th>
              </tr>
            </thead>
            <tbody>
              {cur.weights.map((w) => (
                <tr key={w.name}>
                  <td>{featureLabels[w.name] ?? w.name}</td>
                  <td>{w.weight.toFixed(2)}</td>
                  <td>
                    {w.change === null || w.change === undefined
                      ? ""
                      : `${w.change >= 0 ? "+" : ""}${w.change.toFixed(2)}`}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {stats && (
            <p className="text-muted">
              {stats.scenes} scenes, {stats.loops_with_clips} loops with clips (
              {stats.loops_without_clips} scored windows without a clip
              aren&apos;t shown yet), {stats.total_picks} answers in all.
            </p>
          )}
          <Button size="sm" variant="secondary" onClick={onRefit}>
            Refit now
          </Button>{" "}
          <Button size="sm" variant="secondary" onClick={onImport}>
            Re-import loops
          </Button>
        </div>
      )}
    </div>
  );
};
