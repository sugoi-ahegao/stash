// fork: loop rating. Pranav compares two loops (usually of the same scene, sometimes of
// two scenes); each pick trains a small taste model on the server (pkg/looprating).
// Self-contained: <LoopRating /> can be mounted on any page; LoopRatingPage is /loops.
//
// Friction is the priority: pairs play at once, one key or tap answers and loads the
// next pair, notes are optional, and sessions are implicit (session.ts).
// Rating a loop is not a view or a play: nothing here calls sceneAddView or the player.
import React, { useCallback, useEffect, useRef, useState } from "react";
import { Button } from "react-bootstrap";
import { Helmet } from "react-helmet";
import { Link } from "react-router-dom";
import * as GQL from "src/core/generated-graphql";
import { useTitleProps } from "src/hooks/title";
import { LoadingIndicator } from "../Shared/LoadingIndicator";
import { useDecisionTimer } from "./decisionTimer";
import { LoopBatchControls } from "./LoopBatchControls";
import { LoopGenerator } from "./LoopGenerator";
import { LoopModelReadoutView } from "./LoopModelReadout";
import { currentSession, newSession, touchSession } from "./session";

// Labels are what he sees: A is the loop shown first. The server stores answers against
// the lower-id loop_a / loop_b, so labels are mapped at the edge (canonical()).
type Label = "A" | "B";
// Both good / both bad are ties with an absolute label. ("Can't tell" was dropped from
// the page; old cant_tell rows stay valid on the server.)
type Answer = Label | "BOTH_GOOD" | "BOTH_BAD";
type NoteTarget = Label | "PAIR";
type Loop = GQL.LoopCandidateDataFragment;

// The question every pick answers. Its id is stored with each pick; change the id
// whenever the wording changes, so picks under different wordings can be told apart.
export const ratingQuestion = {
  id: "want-to-watch-1",
  text: "Which one makes you want to watch?",
};

// refit the model after this many A/B picks in a row (it runs in milliseconds)
const REFIT_EVERY = 10;

function useIsPhone() {
  const query = "(max-width: 767px)";
  const [phone, setPhone] = useState(() => window.matchMedia(query).matches);
  useEffect(() => {
    const m = window.matchMedia(query);
    const on = () => setPhone(m.matches);
    m.addEventListener("change", on);
    return () => m.removeEventListener("change", on);
  }, []);
  return phone;
}

// A hard-cut loop: the browser's own loop jumps straight back to the first frame.
const LoopVideo: React.FC<{
  loop: Loop;
  active?: boolean;
  onClick?: () => void;
  onPlaying?: () => void;
}> = ({ loop, active = true, onClick, onPlaying }) => {
  const ref = useRef<HTMLVideoElement>(null);
  useEffect(() => {
    const v = ref.current;
    if (!v) return;
    if (active) {
      v.currentTime = 0;
      v.play().catch(() => {});
    } else {
      v.pause();
    }
  }, [active]);
  return (
    <video
      ref={ref}
      className="loop-rating-video"
      src={loop.clip_url ?? undefined}
      muted
      autoPlay={active}
      loop
      playsInline
      preload="auto"
      disablePictureInPicture
      onClick={onClick}
      onPlaying={onPlaying}
    />
  );
};

const Key: React.FC<{ k: string; show: boolean }> = ({ k, show }) =>
  show ? <kbd>{k}</kbd> : null;

export const LoopRating: React.FC = () => {
  const phone = useIsPhone();
  const [sessionId, setSessionId] = useState(() => currentSession());
  const [notes, setNotes] = useState<Partial<Record<NoteTarget, string>>>({});
  const [noteTarget, setNoteTarget] = useState<NoteTarget>("PAIR");
  const [noteOpen, setNoteOpen] = useState(false);
  const [shown, setShown] = useState<Label>("A");
  const [flips, setFlips] = useState(0);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const sincefit = useRef(0);
  const noteRef = useRef<HTMLInputElement>(null);

  const pairQuery = GQL.useLoopRatingNextPairQuery({
    variables: { session_id: sessionId },
    fetchPolicy: "network-only",
    notifyOnNetworkStatusChange: true,
  });
  const statsQuery = GQL.useLoopRatingStatsQuery({
    variables: { session_id: sessionId },
    fetchPolicy: "network-only",
  });
  const readoutQuery = GQL.useLoopModelReadoutQuery({
    fetchPolicy: "network-only",
  });
  const [addComparison] = GQL.useLoopComparisonAddMutation();
  const [refit] = GQL.useLoopModelRefitMutation();
  const [importLoops, importState] = GQL.useLoopCandidatesImportMutation();

  const pair = pairQuery.data?.loopRatingNextPair;
  const stats = statsQuery.data?.loopRatingStats;
  const cross = pair?.pair_type === "cross_scene";

  // the loop shown first is "A" (left on desktop, first on a phone)
  const aFirst = pair ? pair.first_shown_id === pair.loop_a.id : true;
  const first = pair && (aFirst ? pair.loop_a : pair.loop_b);
  const second = pair && (aFirst ? pair.loop_b : pair.loop_a);
  const titleOf = (label: Label) => {
    if (!pair) return "";
    return (label === "A") === aFirst ? pair.scene_title : pair.scene_b_title;
  };
  // a shown label as the server's loop_a / loop_b
  const canonical = useCallback(
    (label: Label): "A" | "B" => ((label === "A") === aFirst ? "A" : "B"),
    [aFirst]
  );

  const doRefit = useCallback(async () => {
    sincefit.current = 0;
    await refit({ variables: { session_id: sessionId } });
    readoutQuery.refetch();
  }, [refit, readoutQuery, sessionId]);

  // on open, catch the model up with picks made since its last fit
  const caughtUp = useRef(false);
  useEffect(() => {
    if (caughtUp.current || !stats || readoutQuery.loading) return;
    caughtUp.current = true;
    const fitted = readoutQuery.data?.loopModelReadout.current?.picks ?? 0;
    if (stats.decisive_picks > fitted) doRefit();
  }, [stats, readoutQuery.loading, readoutQuery.data, doRefit]);

  // a new pair starts on A; on a phone, B follows once A has played through
  const pairKey = pair
    ? `${pair.loop_a.id}-${pair.loop_b.id}-${sessionId}`
    : "";
  const timer = useDecisionTimer(pairKey, noteOpen);
  const userFlipped = useRef(false);
  const firstSecs = first
    ? (first.end_seconds ?? 0) - (first.start_seconds ?? 0) || 4
    : 4;
  useEffect(() => {
    setShown("A");
    setFlips(0);
    userFlipped.current = false;
    if (!phone || !pairKey) return;
    const t = setTimeout(() => {
      if (!userFlipped.current) setShown("B");
    }, firstSecs * 1000);
    return () => clearTimeout(t);
  }, [pairKey, phone, firstSecs]);

  const flip = useCallback((to?: Label) => {
    userFlipped.current = true;
    setShown((s) => {
      const next = to ?? (s === "A" ? "B" : "A");
      if (next !== s) setFlips((f) => f + 1);
      return next;
    });
  }, []);

  const openNote = useCallback(() => {
    // on a phone a note is about the clip on screen unless he picks otherwise
    setNoteTarget(phone ? shown : "PAIR");
    setNoteOpen(true);
    setTimeout(() => noteRef.current?.focus());
  }, [phone, shown]);

  const answer = useCallback(
    async (a: Answer) => {
      if (!pair || saving) return;
      const value: GQL.LoopComparisonAnswer = {
        A:
          canonical("A") === "A"
            ? GQL.LoopComparisonAnswer.A
            : GQL.LoopComparisonAnswer.B,
        B:
          canonical("B") === "A"
            ? GQL.LoopComparisonAnswer.A
            : GQL.LoopComparisonAnswer.B,
        BOTH_GOOD: GQL.LoopComparisonAnswer.BothGood,
        BOTH_BAD: GQL.LoopComparisonAnswer.BothBad,
      }[a];
      const noteInputs = (Object.keys(notes) as NoteTarget[])
        .filter((t) => notes[t]?.trim())
        .map((t) => ({
          target:
            t === "PAIR"
              ? GQL.LoopNoteTarget.Pair
              : canonical(t) === "A"
                ? GQL.LoopNoteTarget.A
                : GQL.LoopNoteTarget.B,
          note: (notes[t] ?? "").trim(),
        }));
      // a long gap since the last pick starts a new session
      const sid = currentSession();
      setSaving(true);
      setError(undefined);
      try {
        await addComparison({
          variables: {
            input: {
              loop_a_id: pair.loop_a.id,
              loop_b_id: pair.loop_b.id,
              first_shown_id: pair.first_shown_id,
              answer: value,
              notes: noteInputs,
              flips: phone ? flips : 0,
              is_repeat: pair.is_repeat,
              session_id: sid,
              device: phone ? "phone" : "desktop",
              question: ratingQuestion.id,
              decision_ms: timer.elapsed(),
            },
          },
        });
        touchSession(sid);
        setNotes({});
        setNoteOpen(false);
        if (sid !== sessionId) {
          setSessionId(sid); // refetches the pair and stats with the new id
        } else {
          await Promise.all([pairQuery.refetch(), statsQuery.refetch()]);
        }
        if (a === "A" || a === "B") {
          sincefit.current++;
          if (sincefit.current >= REFIT_EVERY) doRefit();
        }
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e));
      } finally {
        setSaving(false);
      }
    },
    [
      pair,
      saving,
      canonical,
      notes,
      addComparison,
      phone,
      flips,
      sessionId,
      pairQuery,
      statsQuery,
      doRefit,
      timer,
    ]
  );

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement;
      if (t.closest("input, textarea, select, [contenteditable]")) {
        if (e.key === "Escape" || e.key === "Enter") t.blur();
        if (e.key === "Escape") setNoteOpen(false);
        return;
      }
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      const keys: Record<string, () => void> = {
        ArrowLeft: () => answer("A"),
        a: () => answer("A"),
        ArrowRight: () => answer("B"),
        b: () => answer("B"),
        ArrowUp: () => answer("BOTH_GOOD"),
        g: () => answer("BOTH_GOOD"),
        ArrowDown: () => answer("BOTH_BAD"),
        x: () => answer("BOTH_BAD"),
        " ": () => flip(),
        n: openNote,
        Escape: () => setNoteOpen(false),
      };
      const fn = keys[e.key];
      if (fn) {
        e.preventDefault();
        e.stopPropagation();
        fn();
      }
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [answer, flip, openNote]);

  if (statsQuery.loading && !stats) return <LoadingIndicator />;

  if (stats && stats.loops_with_clips === 0) {
    return (
      <div className="loop-rating loop-rating-empty">
        <h2>No loops to rate yet</h2>
        <p>
          Set the loops folder in{" "}
          <Link to="/settings?tab=interface">Settings › Interface</Link>, then
          import it.
        </p>
        <Button
          disabled={importState.loading}
          onClick={async () => {
            try {
              await importLoops();
              statsQuery.refetch();
              pairQuery.refetch();
            } catch (e) {
              setError(e instanceof Error ? e.message : String(e));
            }
          }}
        >
          Import loops
        </Button>
        {error && <div className="text-danger mt-2">{error}</div>}
      </div>
    );
  }

  const readout = (
    <LoopModelReadoutView
      readout={readoutQuery.data?.loopModelReadout}
      stats={stats}
      onRefit={doRefit}
      onImport={async () => {
        await importLoops();
        statsQuery.refetch();
      }}
    />
  );

  if (!pair || !first || !second) {
    if (pairQuery.loading) return <LoadingIndicator />;
    return (
      <div className="loop-rating loop-rating-done">
        <h2>
          {stats &&
          stats.batch.pairs_left === 0 &&
          stats.batch.scenes_waiting === 0
            ? "Nothing left to rate"
            : "Every pair rated this round"}
        </h2>
        {stats &&
        stats.batch.pairs_left === 0 &&
        stats.batch.scenes_waiting === 0 ? (
          <p>
            Every clip in batch {stats.batch.number} has been shown enough
            times. Next batch: {stats.batch.scenes_ready} of{" "}
            {stats.batch.batch_size} scenes ready. Generate more loops:
          </p>
        ) : (
          <Button onClick={() => setSessionId(newSession())}>
            Another round
          </Button>
        )}
        <LoopGenerator
          onGenerated={() => {
            statsQuery.refetch();
            pairQuery.refetch();
          }}
        />
        <LoopBatchControls />
        {readout}
      </div>
    );
  }

  const keys = !phone;

  const progress = stats && (
    <span className="loop-rating-progress">
      batch {stats.batch.number} · {stats.batch.pairs_left} pairs left
      {stats.batch.batches_waiting > 0
        ? ` · ${stats.batch.batches_waiting} batches waiting`
        : ""}{" "}
      · {stats.session_picks} this session
    </span>
  );

  const noteTargets: { t: NoteTarget; label: string }[] = [
    { t: "A", label: "A" },
    { t: "B", label: "B" },
    { t: "PAIR", label: cross ? "Both" : "Pair / scene" },
  ];
  const noteBox = noteOpen ? (
    <div className="loop-rating-note-box">
      <div className="loop-rating-note-targets">
        {noteTargets.map(({ t, label }) => (
          <button
            key={t}
            type="button"
            className={`btn btn-sm note-target-${t.toLowerCase()} ${
              noteTarget === t ? "active" : ""
            } ${notes[t]?.trim() ? "has-note" : ""}`}
            onClick={() => {
              setNoteTarget(t);
              setTimeout(() => noteRef.current?.focus());
            }}
          >
            {label}
          </button>
        ))}
      </div>
      <input
        ref={noteRef}
        className="form-control loop-rating-note"
        placeholder={
          noteTarget === "PAIR"
            ? "About both / the scene (optional)"
            : `About ${noteTarget} (optional)`
        }
        value={notes[noteTarget] ?? ""}
        maxLength={200}
        onChange={(e) =>
          setNotes((n) => ({ ...n, [noteTarget]: e.target.value }))
        }
      />
    </div>
  ) : (
    <button
      type="button"
      className="btn btn-link loop-rating-note-toggle"
      onClick={openNote}
    >
      + note
      <Key k="N" show={keys} />
    </button>
  );

  const secondary = (
    <div className="loop-rating-secondary">
      <Button
        variant="outline-secondary"
        size="sm"
        disabled={saving}
        onClick={() => answer("BOTH_GOOD")}
      >
        Both good
        <Key k="↑" show={keys} />
      </Button>
      <Button
        variant="outline-secondary"
        size="sm"
        disabled={saving}
        onClick={() => answer("BOTH_BAD")}
      >
        Both bad
        <Key k="↓" show={keys} />
      </Button>
    </div>
  );

  const caption = (label: Label) =>
    cross && <span className="loop-rating-caption">{titleOf(label)}</span>;

  return (
    <div className={`loop-rating ${phone ? "phone" : "desktop"}`}>
      <div className="loop-rating-question">{ratingQuestion.text}</div>
      <div className="loop-rating-head">
        <span className="loop-rating-scene">
          {cross ? "Two scenes" : pair.scene_title}
        </span>
        {progress}
      </div>
      {phone ? (
        <>
          <div className="loop-rating-flip">
            {(["A", "B"] as Label[]).map((l) => (
              <button
                key={l}
                type="button"
                className={`btn flip-${l.toLowerCase()} ${shown === l ? "active" : ""}`}
                onClick={() => flip(l)}
              >
                {l}
              </button>
            ))}
          </div>
          <div className="loop-rating-stage" key={pairKey}>
            <div className={shown === "A" ? "" : "d-none"}>
              <LoopVideo
                loop={first}
                active={shown === "A"}
                onPlaying={timer.onPlaying}
                onClick={() => flip()}
              />
            </div>
            <div className={shown === "B" ? "" : "d-none"}>
              <LoopVideo
                loop={second}
                active={shown === "B"}
                onPlaying={timer.onPlaying}
                onClick={() => flip()}
              />
            </div>
            <span className={`loop-rating-label label-${shown.toLowerCase()}`}>
              {shown}
            </span>
            {caption(shown)}
          </div>
          <div className="loop-rating-answers">
            <Button
              variant="none"
              className={`answer-this pick-${shown.toLowerCase()}`}
              disabled={saving}
              onClick={() => answer(shown)}
            >
              Pick this one · {shown}
            </Button>
          </div>
        </>
      ) : (
        <>
          <div className="loop-rating-pair" key={pairKey}>
            <div className="loop-rating-side">
              <LoopVideo loop={first} onPlaying={timer.onPlaying} />
              <span className="loop-rating-label label-a">A</span>
              {caption("A")}
            </div>
            <div className="loop-rating-side">
              <LoopVideo loop={second} onPlaying={timer.onPlaying} />
              <span className="loop-rating-label label-b">B</span>
              {caption("B")}
            </div>
          </div>
          <div className="loop-rating-answers">
            <Button
              variant="none"
              className="pick-a"
              disabled={saving}
              onClick={() => answer("A")}
            >
              A<Key k="←" show />
            </Button>
            <Button
              variant="none"
              className="pick-b"
              disabled={saving}
              onClick={() => answer("B")}
            >
              B<Key k="→" show />
            </Button>
          </div>
        </>
      )}
      <div className="loop-rating-foot">
        {secondary}
        {noteBox}
      </div>
      {error && <div className="text-danger">{error}</div>}
      {readout}
      <LoopGenerator onGenerated={() => statsQuery.refetch()} />
      <LoopBatchControls />
    </div>
  );
};

const LoopRatingPage: React.FC = () => {
  const titleProps = useTitleProps("Loops");
  return (
    <>
      <Helmet {...titleProps} />
      <LoopRating />
    </>
  );
};

export default LoopRatingPage;
