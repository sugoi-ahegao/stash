package looprating

import (
	"context"
	"sort"
	"time"
)

// Batches keep rating fresh. Pairs are drawn only from the active batch (the latest), a
// clip retires after it has been shown MaxShows times, and when the active batch is
// nearly used up the next batch opens with the next generated scenes nobody has rated.
// Newly generated scenes wait in a queue; they never trickle into the active batch.
// A scene may come back after ReturnAfter more batches, with clips it hasn't shown yet
// (cut from its stored windows), filling at most a quarter of a batch.
const (
	DefaultBatchSize   = 8
	DefaultMaxShows    = 4
	DefaultReturnAfter = 3
	// the next batch opens when fewer than this many same-scene pairs remain
	LowPairs = 5
)

// Settings are the user's batch settings (UI config), read when a batch opens.
type Settings struct {
	BatchSize   int
	MaxShows    int
	ReturnAfter int
}

func (s Settings) withDefaults() Settings {
	if s.BatchSize <= 0 {
		s.BatchSize = DefaultBatchSize
	}
	if s.MaxShows <= 0 {
		s.MaxShows = DefaultMaxShows
	}
	if s.ReturnAfter <= 0 {
		s.ReturnAfter = DefaultReturnAfter
	}
	return s
}

// Batch is a stored batch: its scenes (some of them returns) and the clips it can show.
type Batch struct {
	Scenes  []int
	Returns map[int]bool
	Clips   map[int]bool // candidate ids
}

// NewBatch is a batch to open.
type NewBatch struct {
	Scenes  []int
	Returns []int
	Clips   []int
}

// BatchState is what the page header shows.
type BatchState struct {
	Number         int // 1-based; 0 before any batch exists
	ScenesInBatch  int
	PairsLeft      int // same-scene pairs of unretired clips in the active batch
	ScenesWaiting  int // new scenes with clips, in no batch, no picks yet
	BatchesWaiting int // full batches of those
	Returning      int // scenes in the active batch that are returns
	ScenesReady    int // new scenes plus returns ready for the next batch
	BatchSize      int
	OpenedNewBatch bool
}

// BatchPlan is the outcome of planning: the batch to open (nil for none), the state after
// that, and the clips pairs may be drawn from.
type BatchPlan struct {
	Open     *NewBatch
	State    BatchState
	Eligible map[int][]int // scene id -> unretired clip ids of the active batch
}

// ShownCounts counts how often each clip was shown, from both sides of every pick.
func ShownCounts(comps []LoopComparison) map[int]int {
	n := map[int]int{}
	for _, c := range comps {
		n[c.LoopAID]++
		n[c.LoopBID]++
	}
	return n
}

// returnCandidates finds scenes ready to come back: their last batch is at least
// ReturnAfter batches back, and they have at least two fresh clips (with a file, in no
// batch yet). Oldest batch first. needCut lists scenes that would qualify but have
// loop points without clip files yet: the generator cuts those.
func returnCandidates(batches []Batch, cands []LoopCandidate, ratedPairClips map[int]bool, returnAfter int) (ready []int, fresh map[int][]int, needCut []int) {
	last := map[int]int{}
	for i, b := range batches {
		for _, s := range b.Scenes {
			last[s] = i
		}
	}
	inAnyBatch := map[int]bool{}
	for _, b := range batches {
		for id := range b.Clips {
			inAnyBatch[id] = true
		}
	}
	fresh = map[int][]int{}
	uncut := map[int]int{}
	for _, c := range cands {
		if _, ok := last[c.SceneID]; !ok || inAnyBatch[c.ID] || ratedPairClips[c.ID] {
			continue
		}
		if c.ClipPath != nil {
			fresh[c.SceneID] = append(fresh[c.SceneID], c.ID)
		} else if c.StartSeconds != nil && c.EndSeconds != nil {
			uncut[c.SceneID]++
		}
	}
	for s, i := range last {
		if len(batches)-(i+1) < returnAfter {
			continue
		}
		switch {
		case len(fresh[s]) >= 2:
			ready = append(ready, s)
		case len(fresh[s])+uncut[s] >= 2:
			needCut = append(needCut, s)
		}
	}
	sort.Slice(ready, func(a, b int) bool {
		return last[ready[a]] < last[ready[b]] || last[ready[a]] == last[ready[b]] && ready[a] < ready[b]
	})
	sort.Ints(needCut)
	return
}

// RecutDue lists the scenes that are due to return but have no fresh clip files yet.
func RecutDue(batches []Batch, cands []LoopCandidate, comps []LoopComparison, s Settings) []int {
	s = s.withDefaults()
	_, _, need := returnCandidates(batches, cands, shownSet(comps), s.ReturnAfter)
	return need
}

func shownSet(comps []LoopComparison) map[int]bool {
	ret := map[int]bool{}
	for id := range ShownCounts(comps) {
		ret[id] = true
	}
	return ret
}

// PlanBatches decides what is eligible and whether the next batch opens.
func PlanBatches(batches []Batch, cands []LoopCandidate, comps []LoopComparison, set Settings) BatchPlan {
	set = set.withDefaults()
	shown := ShownCounts(comps)
	ratedScene := map[int]bool{}
	for _, c := range comps {
		ratedScene[c.SceneID] = true
		if c.SceneBID != nil {
			ratedScene[*c.SceneBID] = true
		}
	}
	inBatch := map[int]bool{}
	for _, b := range batches {
		for _, s := range b.Scenes {
			inBatch[s] = true
		}
	}
	// new scenes wait in the order they were generated (first candidate id)
	first := map[int]int{}
	clipsOf := map[int][]int{}
	for _, c := range cands {
		if c.ClipPath == nil || inBatch[c.SceneID] || ratedScene[c.SceneID] {
			continue
		}
		clipsOf[c.SceneID] = append(clipsOf[c.SceneID], c.ID)
		if f, ok := first[c.SceneID]; !ok || c.ID < f {
			first[c.SceneID] = c.ID
		}
	}
	waiting := make([]int, 0, len(first))
	for s := range first {
		waiting = append(waiting, s)
	}
	sort.Slice(waiting, func(i, j int) bool { return first[waiting[i]] < first[waiting[j]] })

	byID := map[int]LoopCandidate{}
	for _, c := range cands {
		byID[c.ID] = c
	}
	eligible := func(b Batch) (map[int][]int, int) {
		el := map[int][]int{}
		ids := make([]int, 0, len(b.Clips))
		for id := range b.Clips {
			ids = append(ids, id)
		}
		sort.Ints(ids)
		for _, id := range ids {
			if c, ok := byID[id]; ok && c.ClipPath != nil && shown[id] < set.MaxShows {
				el[c.SceneID] = append(el[c.SceneID], id)
			}
		}
		pairs := 0
		for _, ids := range el {
			pairs += len(ids) * (len(ids) - 1) / 2
		}
		return el, pairs
	}

	var active Batch
	if len(batches) > 0 {
		active = batches[len(batches)-1]
	}
	el, pairs := eligible(active)
	plan := BatchPlan{Eligible: el}
	number := len(batches)

	ready, fresh, _ := returnCandidates(batches, cands, shown2(shown), set.ReturnAfter)
	quarter := set.BatchSize / 4
	nRet := len(ready)
	if nRet > quarter {
		nRet = quarter
	}
	nNew := len(waiting)
	if nNew > set.BatchSize-nRet {
		nNew = set.BatchSize - nRet
	}
	full := nNew+nRet >= set.BatchSize
	// a batch opens only when it is full, the first one included: scenes that are ready
	// wait until a whole batch of them is
	open := full && (len(batches) == 0 || pairs < LowPairs)
	if open {
		nb := &NewBatch{}
		for _, s := range waiting[:nNew] {
			nb.Scenes = append(nb.Scenes, s)
			nb.Clips = append(nb.Clips, clipsOf[s]...)
		}
		for _, s := range ready[:nRet] {
			nb.Scenes = append(nb.Scenes, s)
			nb.Returns = append(nb.Returns, s)
			nb.Clips = append(nb.Clips, fresh[s]...)
		}
		plan.Open = nb
		active = Batch{Scenes: nb.Scenes, Returns: map[int]bool{}, Clips: map[int]bool{}}
		for _, s := range nb.Returns {
			active.Returns[s] = true
		}
		for _, id := range nb.Clips {
			active.Clips[id] = true
		}
		el, pairs = eligible(active)
		plan.Eligible = el
		waiting = waiting[nNew:]
		nRet = 0
		number++
		plan.State.OpenedNewBatch = true
	}
	plan.State.Number = number
	plan.State.ScenesInBatch = len(active.Scenes)
	plan.State.Returning = len(active.Returns)
	plan.State.PairsLeft = pairs
	plan.State.ScenesWaiting = len(waiting)
	plan.State.BatchesWaiting = len(waiting) / set.BatchSize
	plan.State.ScenesReady = len(waiting) + nRet
	plan.State.BatchSize = set.BatchSize
	return plan
}

func shown2(shown map[int]int) map[int]bool {
	ret := map[int]bool{}
	for id := range shown {
		ret[id] = true
	}
	return ret
}

// Batches lists every batch, oldest first.
func (s Store) Batches(ctx context.Context) ([]Batch, error) {
	var ids []int
	if err := s.q.SelectContext(ctx, &ids, "SELECT id FROM loop_batches ORDER BY id"); err != nil {
		return nil, err
	}
	var scenes []struct {
		BatchID  int  `db:"batch_id"`
		SceneID  int  `db:"scene_id"`
		IsReturn bool `db:"is_return"`
	}
	if err := s.q.SelectContext(ctx, &scenes, "SELECT batch_id, scene_id, is_return FROM loop_batch_scenes ORDER BY batch_id, scene_id"); err != nil {
		return nil, err
	}
	var clips []struct {
		BatchID     int `db:"batch_id"`
		CandidateID int `db:"candidate_id"`
	}
	if err := s.q.SelectContext(ctx, &clips, "SELECT batch_id, candidate_id FROM loop_batch_clips"); err != nil {
		return nil, err
	}
	idx := map[int]int{}
	ret := make([]Batch, len(ids))
	for i, id := range ids {
		idx[id] = i
		ret[i] = Batch{Returns: map[int]bool{}, Clips: map[int]bool{}}
	}
	for _, r := range scenes {
		b := &ret[idx[r.BatchID]]
		b.Scenes = append(b.Scenes, r.SceneID)
		if r.IsReturn {
			b.Returns[r.SceneID] = true
		}
	}
	for _, r := range clips {
		ret[idx[r.BatchID]].Clips[r.CandidateID] = true
	}
	return ret, nil
}

// OpenBatch records a new batch.
func (s Store) OpenBatch(ctx context.Context, nb NewBatch) error {
	res, err := s.q.ExecContext(ctx, "INSERT INTO loop_batches (opened_at) VALUES (?)", sqliteTime(time.Now()))
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	ret := map[int]bool{}
	for _, sc := range nb.Returns {
		ret[sc] = true
	}
	for _, sc := range nb.Scenes {
		if _, err := s.q.ExecContext(ctx, "INSERT OR IGNORE INTO loop_batch_scenes (batch_id, scene_id, is_return) VALUES (?, ?, ?)", id, sc, ret[sc]); err != nil {
			return err
		}
	}
	for _, c := range nb.Clips {
		if _, err := s.q.ExecContext(ctx, "INSERT OR IGNORE INTO loop_batch_clips (batch_id, candidate_id) VALUES (?, ?)", id, c); err != nil {
			return err
		}
	}
	return nil
}
