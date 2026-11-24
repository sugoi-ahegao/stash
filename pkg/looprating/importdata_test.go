package looprating

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestImportDataRemapsAndIsRepeatable(t *testing.T) {
	ctx := context.Background()
	srcDir := t.TempDir()
	src, err := Open(srcDir)
	if err != nil {
		t.Fatal(err)
	}
	dstDir := t.TempDir()
	dst, err := Open(dstDir)
	if err != nil {
		t.Fatal(err)
	}
	clip, osh := "a.mp4", "abc"
	for i, st := range []float64{10, 50} {
		if err := src.Store().UpsertCandidate(ctx, LoopCandidate{SceneID: 7, FileOshash: &osh, Source: SourceLoopGenerator, Status: StatusPicked,
			WindowStart: st, WindowEnd: st + 5, ClipPath: &clip, Features: "{}", CreatedAt: time.Now()}); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	cands, _ := src.Store().Candidates(ctx)
	one := 1
	if err := src.InTx(ctx, func(s Store) error {
		_, err := s.AddComparison(ctx, LoopComparison{SceneID: 7, FileOshash: &osh, LoopAID: cands[0].ID, LoopBID: cands[1].ID,
			FirstShownID: cands[0].ID, Answer: "a", SessionID: "s", CreatedAt: time.Now(), DecisionMs: &one})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	srcPath := filepath.Join(srcDir, FileName)
	_ = src.db.Close() // flush, then read it as a copy
	for run := 0; run < 2; run++ {
		var res *DataImportResult
		if err := dst.InTx(ctx, func(s Store) error {
			var err error
			res, err = ImportData(ctx, s, srcPath, map[int]int{7: 99})
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if run == 0 && (res.Candidates != 2 || res.Comparisons != 1) {
			t.Fatalf("first run: %+v", res)
		}
		if run == 1 && (res.Comparisons != 0 || res.AlreadyPresent != 1) {
			t.Fatalf("second run must not duplicate: %+v", res)
		}
	}
	comps, _ := dst.Store().Comparisons(ctx)
	if len(comps) != 1 || comps[0].SceneID != 99 || comps[0].ASeenBefore == nil {
		t.Fatalf("comps: %+v", comps)
	}
}
