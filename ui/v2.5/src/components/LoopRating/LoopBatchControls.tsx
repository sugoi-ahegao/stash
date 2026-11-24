// fork: the rating batch settings, tuned from the /loops page. They are UI config values
// (loopsBatchSize, loopsMaxShows, loopsReturnAfter, loopsClipsPerScene); a change applies
// from the next batch, not the one that is open.
import React from "react";
import { Form } from "react-bootstrap";
import { useConfigurationContext } from "src/hooks/Config";
import { useConfigureUI } from "src/core/StashService";

const FIELDS = [
  { key: "loopsBatchSize", label: "Scenes per batch", def: 8 },
  { key: "loopsClipsPerScene", label: "Clips per scene", def: 6 },
  { key: "loopsMaxShows", label: "Shown at most", def: 4 },
  { key: "loopsReturnAfter", label: "Scene returns after batches", def: 3 },
] as const;

export const LoopBatchControls: React.FC = () => {
  const { configuration } = useConfigurationContext();
  const [saveUI] = useConfigureUI();
  const ui = (configuration?.ui ?? {}) as Record<string, unknown>;
  const val = (k: string, def: number) =>
    typeof ui[k] === "number" && (ui[k] as number) >= 1
      ? (ui[k] as number)
      : def;
  const picks = Math.round(
    (val("loopsBatchSize", 8) *
      val("loopsClipsPerScene", 6) *
      val("loopsMaxShows", 4)) /
      2
  );

  return (
    <details className="loop-batch-controls">
      <summary>Batch settings · ≈ {picks} picks per batch</summary>
      {FIELDS.map((f) => (
        <Form.Group key={f.key} className="loop-batch-field">
          <Form.Label>{f.label}</Form.Label>
          <Form.Control
            type="number"
            min={1}
            size="sm"
            defaultValue={val(f.key, f.def)}
            onBlur={(e: React.FocusEvent<HTMLInputElement>) => {
              const n = Math.max(1, parseInt(e.currentTarget.value || "0", 10));
              if (n !== val(f.key, f.def))
                saveUI({ variables: { partial: { [f.key]: n } } });
            }}
          />
        </Form.Group>
      ))}
      <div className="text-muted small">
        Applies from the next batch. Clips per scene is used when new scenes are
        generated.
      </div>
    </details>
  );
};
