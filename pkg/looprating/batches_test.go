package looprating

import "testing"

func clipCands(scene, n, startID int) []LoopCandidate {
	clip := "x.mp4"
	var ret []LoopCandidate
	for i := 0; i < n; i++ {
		ret = append(ret, LoopCandidate{ID: startID + i, SceneID: scene, ClipPath: &clip})
	}
	return ret
}

func batchOf(scenes []int, cands []LoopCandidate) Batch {
	b := Batch{Scenes: scenes, Returns: map[int]bool{}, Clips: map[int]bool{}}
	in := map[int]bool{}
	for _, s := range scenes {
		in[s] = true
	}
	for _, c := range cands {
		if in[c.SceneID] && c.ClipPath != nil {
			b.Clips[c.ID] = true
		}
	}
	return b
}

func TestPlanBatchesOpensNextWhenUsedUp(t *testing.T) {
	cands := clipCands(1, 3, 1)
	for s := 2; s <= 4; s++ {
		cands = append(cands, clipCands(s, 3, s*10)...)
	}
	batches := []Batch{batchOf([]int{1}, cands)}
	// 3 pairs left (< LowPairs), but only 3 scenes wait (< size 4): no partial batch
	p := PlanBatches(batches, cands, nil, Settings{BatchSize: 4})
	if p.Open != nil || p.State.PairsLeft != 3 || p.State.ScenesWaiting != 3 || p.State.Number != 1 {
		t.Fatalf("should not open a partial batch while pairs remain: %+v", p)
	}
	p = PlanBatches(batches, cands, nil, Settings{BatchSize: 3})
	if p.Open == nil || len(p.Open.Scenes) != 3 || p.State.Number != 2 || p.State.ScenesWaiting != 0 {
		t.Fatalf("expected batch 2 of 3 scenes: %+v", p)
	}
	if _, ok := p.Eligible[1]; ok {
		t.Fatalf("old batch's scene must leave the pool")
	}
}

func TestPlanBatchesRetiresClips(t *testing.T) {
	cands := clipCands(1, 3, 1)
	var comps []LoopComparison
	for i := 0; i < 4; i++ { // clip 1 shown 4 times (both sides count)
		comps = append(comps, LoopComparison{SceneID: 1, LoopAID: 1, LoopBID: 2 + i%2})
	}
	p := PlanBatches([]Batch{batchOf([]int{1}, cands)}, cands, comps, Settings{})
	if len(p.Eligible[1]) != 2 || p.State.PairsLeft != 1 {
		t.Fatalf("clip 1 should be retired: %+v", p)
	}
}

func TestPlanBatchesIgnoresRatedScenes(t *testing.T) {
	cands := append(clipCands(1, 3, 1), clipCands(2, 3, 10)...)
	comps := []LoopComparison{{SceneID: 2, LoopAID: 10, LoopBID: 11}}
	p := PlanBatches([]Batch{batchOf([]int{1}, cands)}, cands, comps, Settings{BatchSize: 1})
	if p.Open != nil || p.State.ScenesWaiting != 0 {
		t.Fatalf("a scene with picks must not open as a new batch: %+v", p)
	}
}

func TestSceneReturnsAfterNBatches(t *testing.T) {
	// scene 1 was in batch 1 with clips 1-3; it has later-cut clips 4,5 (no batch yet)
	cands := append(clipCands(1, 5, 1), clipCands(2, 2, 20)...)
	for sc := 3; sc <= 5; sc++ { // three new scenes wait
		cands = append(cands, clipCands(sc, 3, sc*10)...)
	}
	b1 := batchOf([]int{1}, cands[:3])
	b2 := batchOf([]int{2}, cands[5:7])
	// only batches 1 and 2 passed so far: with ReturnAfter 3 it stays away
	p := PlanBatches([]Batch{b1, b2}, cands, nil, Settings{BatchSize: 4, ReturnAfter: 3})
	if p.Open != nil {
		t.Fatalf("scene must not return yet: %+v", p.Open)
	}
	// ReturnAfter 1: batch 2 has passed since; fresh clips 4,5 qualify. Batch 2 has 1 pair
	// left (<5) and the returning scene fills the batch (quarter of 4 = 1)
	p = PlanBatches([]Batch{b1, b2}, cands, nil, Settings{BatchSize: 4, ReturnAfter: 1})
	if p.Open == nil || len(p.Open.Returns) != 1 || p.Open.Returns[0] != 1 || len(p.Open.Scenes) != 4 {
		t.Fatalf("scene 1 should return with its 2 fresh clips: %+v", p.Open)
	}
	if p.State.Returning != 1 || p.State.PairsLeft != 10 {
		t.Fatalf("state: %+v", p.State)
	}
}

func TestRecutDueNeedsLoopPointsNotClips(t *testing.T) {
	clip := "x.mp4"
	st, en := 1.0, 4.0
	cands := []LoopCandidate{
		{ID: 1, SceneID: 1, ClipPath: &clip},
		{ID: 2, SceneID: 1, StartSeconds: &st, EndSeconds: &en},
		{ID: 3, SceneID: 1, StartSeconds: &st, EndSeconds: &en},
		{ID: 4, SceneID: 2, ClipPath: &clip}, // scene 2: no stored windows, never returns
	}
	b := []Batch{batchOf([]int{1, 2}, cands[:1]), {Scenes: []int{9}, Returns: map[int]bool{}, Clips: map[int]bool{}}}
	got := RecutDue(b, cands, nil, Settings{ReturnAfter: 1})
	if len(got) != 1 || got[0] != 1 {
		t.Fatalf("RecutDue = %v", got)
	}
}

func TestPlanBatchesOpenOnlyWhenFull(t *testing.T) {
	cands := append(clipCands(1, 3, 1), clipCands(2, 3, 10)...)
	// the active batch is used up (0 pairs) but only one new scene is ready of 4: wait
	used := batchOf([]int{1}, cands)
	var comps []LoopComparison
	for i := 0; i < 8; i++ {
		comps = append(comps, LoopComparison{SceneID: 1, LoopAID: 1 + i%2, LoopBID: 3})
	}
	p := PlanBatches([]Batch{used}, cands, comps, Settings{BatchSize: 4})
	if p.Open != nil || p.State.PairsLeft != 0 || p.State.ScenesReady != 1 || p.State.BatchSize != 4 {
		t.Fatalf("a partial batch must not open: %+v", p)
	}
	// and the very first batch waits for a full set too
	p = PlanBatches(nil, cands, nil, Settings{BatchSize: 4})
	if p.Open != nil || p.State.ScenesReady != 2 {
		t.Fatalf("first batch must wait until full: %+v", p)
	}
	p = PlanBatches(nil, cands, nil, Settings{BatchSize: 2})
	if p.Open == nil || len(p.Open.Scenes) != 2 {
		t.Fatalf("first batch should open when full: %+v", p)
	}
}
