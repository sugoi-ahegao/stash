// fork: the loop generator plugin (plugins/loop-generator): Start and Stop buttons and its
// status. Start runs the plugin task, which works through the scene queue until stopped;
// Stop asks it to finish the scene it is on and exit. A run that fell back to the CPU
// shows a warning: the GPU is expected for NudeNet and encoding.
import React from "react";
import { Button } from "react-bootstrap";
import * as GQL from "src/core/generated-graphql";
import { useToast } from "src/hooks/Toast";

const PLUGIN_ID = "loop-generator";
const TASK = "Generate loops";

interface IStatus {
  running?: boolean;
  stopping?: boolean;
  killed?: boolean;
  updated_at?: string;
  scenes_this_run?: number;
  scenes_left?: number;
  current_scene?: { id: string; title: string } | null;
  gpu?: Record<string, string | null>;
  last_error?: string | null;
}

const stepNames: Record<string, string> = {
  decode: "decoding",
  nudenet: "NudeNet",
  encode: "encoding",
};

export const LoopGenerator: React.FC<{ onGenerated?: () => void }> = ({
  onGenerated,
}) => {
  const Toast = useToast();
  const statusQuery = GQL.useLoopGeneratorStatusQuery({
    fetchPolicy: "network-only",
    pollInterval: 10000,
  });
  const [runTask, runState] = GQL.useRunPluginTaskMutation();
  const [stop, stopState] = GQL.useLoopGeneratorStopMutation();
  const status = statusQuery.data?.loopGeneratorStatus as IStatus | null;

  // new loops get imported as each scene finishes: refresh the page's counts
  const lastScenes = React.useRef<number>();
  React.useEffect(() => {
    const n = status?.scenes_this_run;
    if (
      n !== undefined &&
      lastScenes.current !== undefined &&
      n > lastScenes.current
    )
      onGenerated?.();
    lastScenes.current = n;
  }, [status?.scenes_this_run, onGenerated]);

  const cpuSteps = Object.entries(status?.gpu ?? {})
    .filter(([, v]) => v === "cpu")
    .map(([k]) => stepNames[k] ?? k);

  const running = !!status?.running;
  let line: string;
  if (!status) {
    line = "Idle. The loop generator hasn't run yet.";
  } else if (running) {
    line = `${status.stopping ? "Stopping after this scene" : "Running"}: ${
      status.current_scene?.title ?? "starting"
    } · ${status.scenes_this_run ?? 0} scenes done this run`;
  } else {
    line = `Idle. Last run: ${status.scenes_this_run ?? 0} scenes${
      status.killed ? " (cancelled; the scene it was on starts over)" : ""
    }${status.scenes_left !== undefined ? `, ${status.scenes_left} left` : ""}`;
  }

  const nudenet = status?.gpu?.nudenet;
  const gpuNote =
    nudenet === "gpu"
      ? "NudeNet on GPU"
      : nudenet === "cpu"
        ? "NudeNet on CPU"
        : null;

  return (
    <div className="loop-generator">
      <span className="loop-generator-line">
        {line}
        {gpuNote ? ` · ${gpuNote}` : ""}
      </span>
      {running ? (
        <Button
          size="sm"
          variant="outline-secondary"
          disabled={stopState.loading || status?.stopping}
          onClick={async () => {
            try {
              await stop();
              Toast.success("Stopping after the current scene");
              statusQuery.refetch();
            } catch (e) {
              Toast.error(e);
            }
          }}
        >
          Stop
        </Button>
      ) : (
        <Button
          size="sm"
          variant="outline-secondary"
          disabled={runState.loading}
          onClick={async () => {
            try {
              await runTask({
                variables: { plugin_id: PLUGIN_ID, task_name: TASK },
              });
              Toast.success("Loop generation started");
              setTimeout(() => statusQuery.refetch(), 3000);
            } catch (e) {
              Toast.error(e);
            }
          }}
        >
          Start generating
        </Button>
      )}
      {cpuSteps.length > 0 && (
        <div className="loop-generator-warning text-warning">
          ⚠ The last run used the CPU for {cpuSteps.join(", ")}: the GPU
          wasn&apos;t available. See the task log.
        </div>
      )}
      {status?.last_error && (
        <div className="loop-generator-warning text-danger">
          {status.last_error}
        </div>
      )}
    </div>
  );
};
