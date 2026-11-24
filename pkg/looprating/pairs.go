package looprating

import (
	"math/rand"
	"sort"
)

// RepeatRate is the share of pairs that re-ask a pair rated before, to measure how
// consistent the picks are.
const RepeatRate = 0.1

// CrossSceneRate is the share of pairs that put loops of two different scenes side by
// side. Those teach the model which scenes he likes (its scene terms); same-scene pairs
// teach which moment.
const CrossSceneRate = 0.3

// PairChoice is the next pair to show. A < B (ids); AFirst says which is shown first.
// SceneID is A's scene and SceneBID B's; they differ for a cross-scene pair.
type PairChoice struct {
	SceneID    int
	SceneBID   int
	A, B       int
	AFirst     bool
	IsRepeat   bool
	CrossScene bool
}

// RatedPair is one past comparison, as the chooser needs it.
type RatedPair struct {
	A, B      int
	SessionID string
}

// ChooseNext picks the next pair: CrossSceneRate of the time two loops of different
// scenes, otherwise two of the same scene. loops maps scene id to its loop ids (only
// loops with a clip). Pairs already asked this session are skipped.
//
// TODO(loops phase 2): after ~30 picks, prefer the pairs the model is least sure
// about (P(A wins) nearest 0.5) instead of random ones (active learning).
func ChooseNext(loops map[int][]int, rated []RatedPair, sessionID string, rng *rand.Rand) *PairChoice {
	if rng.Float64() < CrossSceneRate {
		if c := chooseCrossScene(loops, rated, sessionID, rng); c != nil {
			return c
		}
	}
	if c := chooseSameScene(loops, rated, sessionID, rng); c != nil {
		return c
	}
	return chooseCrossScene(loops, rated, sessionID, rng)
}

// chooseCrossScene picks two scenes at random and a random loop of each. There are far
// more cross-scene pairs than picks will ever cover, so no fewest-asked bookkeeping.
func chooseCrossScene(loops map[int][]int, rated []RatedPair, sessionID string, rng *rand.Rand) *PairChoice {
	var scenes []int
	for s, ids := range loops {
		if len(ids) > 0 {
			scenes = append(scenes, s)
		}
	}
	if len(scenes) < 2 {
		return nil
	}
	sort.Ints(scenes)
	inSession := map[[2]int]bool{}
	for _, r := range rated {
		if r.SessionID == sessionID {
			inSession[[2]int{r.A, r.B}] = true
		}
	}
	for try := 0; try < 50; try++ {
		i := rng.Intn(len(scenes))
		j := rng.Intn(len(scenes) - 1)
		if j >= i {
			j++
		}
		sa, sb := scenes[i], scenes[j]
		a := loops[sa][rng.Intn(len(loops[sa]))]
		b := loops[sb][rng.Intn(len(loops[sb]))]
		if a > b {
			a, b, sa, sb = b, a, sb, sa
		}
		if inSession[[2]int{a, b}] {
			continue
		}
		return &PairChoice{SceneID: sa, SceneBID: sb, A: a, B: b, AFirst: rng.Intn(2) == 0, CrossScene: true}
	}
	return nil
}

// chooseSameScene picks two loops of one scene. It prefers pairs asked the fewest times,
// at random, and now and then re-asks a pair rated in an earlier session.
func chooseSameScene(loops map[int][]int, rated []RatedPair, sessionID string, rng *rand.Rand) *PairChoice {
	count := map[[2]int]int{}
	inSession := map[[2]int]bool{}
	sessionPicks := 0
	for _, r := range rated {
		k := [2]int{r.A, r.B}
		count[k]++
		if r.SessionID == sessionID {
			inSession[k] = true
			sessionPicks++
		}
	}

	type cand struct {
		scene int
		k     [2]int
	}
	var fresh, repeats []cand
	least := -1
	for scene, ids := range loops {
		for i := 0; i < len(ids); i++ {
			for j := i + 1; j < len(ids); j++ {
				a, b := ids[i], ids[j]
				if a > b {
					a, b = b, a
				}
				k := [2]int{a, b}
				if inSession[k] {
					continue
				}
				c := cand{scene, k}
				n := count[k]
				if n > 0 {
					repeats = append(repeats, c)
				}
				switch {
				case least == -1 || n < least:
					least, fresh = n, []cand{c}
				case n == least:
					fresh = append(fresh, c)
				}
			}
		}
	}

	pool, isRepeat := fresh, least > 0
	if sessionPicks >= 3 && len(repeats) > 0 && rng.Float64() < RepeatRate {
		pool, isRepeat = repeats, true
	}
	if len(pool) == 0 {
		return nil
	}
	// map iteration order is random but not uniform; sort for a fair, seedable draw
	sort.Slice(pool, func(i, j int) bool {
		if pool[i].k[0] != pool[j].k[0] {
			return pool[i].k[0] < pool[j].k[0]
		}
		return pool[i].k[1] < pool[j].k[1]
	})
	c := pool[rng.Intn(len(pool))]
	return &PairChoice{SceneID: c.scene, SceneBID: c.scene, A: c.k[0], B: c.k[1], AFirst: rng.Intn(2) == 0, IsRepeat: isRepeat}
}
