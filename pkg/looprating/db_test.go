package looprating

import (
	"context"
	"testing"
	"time"
)

// loops.sqlite is created with its schema, round-trips a pick, and reopens cleanly.
func TestDBRoundTrip(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	db, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	clip := "1/loop1.mp4"
	for i, start := range []float64{10, 50} {
		if err := db.Store().UpsertCandidate(ctx, LoopCandidate{
			SceneID: 1, Source: SourceDetectorV2, Status: StatusPicked, WindowStart: start,
			WindowEnd: start + 5, ClipPath: &clip, Features: "{}", CreatedAt: time.Now(),
		}); err != nil {
			t.Fatalf("upsert %d: %v", i, err)
		}
	}
	cands, err := db.Store().Candidates(ctx)
	if err != nil || len(cands) != 2 {
		t.Fatalf("candidates = %d, %v", len(cands), err)
	}
	q, ms := "want-to-watch-1", 1234
	err = db.InTx(ctx, func(s Store) error {
		id, err := s.AddComparison(ctx, LoopComparison{
			SceneID: 1, LoopAID: cands[0].ID, LoopBID: cands[1].ID, FirstShownID: cands[1].ID,
			Answer: "b", SessionID: "s", Device: "phone", Question: &q, DecisionMs: &ms, CreatedAt: time.Now(),
		})
		if err != nil {
			return err
		}
		return s.AddNote(ctx, LoopNote{ComparisonID: id, Target: "b", LoopID: &cands[1].ID, Note: "n", CreatedAt: time.Now()})
	})
	if err != nil {
		t.Fatalf("InTx: %v", err)
	}
	comps, err := db.Store().Comparisons(ctx)
	if err != nil || len(comps) != 1 || comps[0].Question == nil || *comps[0].Question != q || comps[0].PairType != "same_scene" ||
		comps[0].DecisionMs == nil || *comps[0].DecisionMs != ms {
		t.Fatalf("comparisons = %+v, %v", comps, err)
	}
	_ = db.Close()

	db, err = Open(dir)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db.Close()
	if comps, _ := db.Store().Comparisons(ctx); len(comps) != 1 {
		t.Fatalf("after reopen: %d picks", len(comps))
	}
}
