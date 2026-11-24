package looprating

import (
	"math"
	"math/rand"
	"testing"
)

// A model fitted on picks made by a known rule should learn that rule's direction and
// predict held-out picks well.
func TestFitRecoversPreference(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	d := len(FeatureNames)
	loop := func() []float64 {
		f := make([]float64, d)
		for j := range f {
			f[j] = rng.NormFloat64()
		}
		return f
	}
	var loops [][]float64
	for i := 0; i < 40; i++ {
		loops = append(loops, loop())
	}
	mean, std := Scaling(loops)
	// the hidden taste: likes rhythm (index 1), dislikes explicitness (index 4)
	utility := func(f []float64) float64 { return 2*f[1] - 2*f[4] }
	var picks []Pick
	for i := 0; i < 120; i++ {
		a, b := loops[rng.Intn(40)], loops[rng.Intn(40)]
		picks = append(picks, Pick{A: a, B: b, AWon: utility(a) > utility(b), AFirst: rng.Intn(2) == 0})
	}
	ev := Evaluate(picks, mean, std, nil)
	if ev.Accuracy == nil || *ev.Accuracy < 0.8 {
		t.Fatalf("accuracy = %v, want >= 0.8", ev.Accuracy)
	}
	w := ev.Model.Weights
	if w[1] <= 0 || w[4] >= 0 {
		t.Fatalf("weights rhythm %.2f explicitness %.2f: wrong direction", w[1], w[4])
	}
	if math.Abs(ev.Model.FirstShown) > 0.5 {
		t.Fatalf("first-shown weight %.2f, want near 0 (order was random)", ev.Model.FirstShown)
	}
}

func TestEvaluateFewPicksHasNoAccuracy(t *testing.T) {
	f := make([]float64, len(FeatureNames))
	ev := Evaluate([]Pick{{A: f, B: f, AWon: true}}, make([]float64, len(f)), make([]float64, len(f)), nil)
	if ev.Accuracy != nil {
		t.Fatal("accuracy reported with one pick")
	}
}

func TestRepeatAgreement(t *testing.T) {
	answers := []PairAnswer{{[2]int{1, 2}, "a"}, {[2]int{1, 3}, "b"}, {[2]int{1, 2}, "a"}, {[2]int{1, 3}, "both_bad"}}
	ev := Evaluate(nil, nil, nil, answers)
	if ev.Repeats != 2 || ev.RepeatAgreement == nil || *ev.RepeatAgreement != 0.5 {
		t.Fatalf("repeats %d agreement %v, want 2 and 0.5", ev.Repeats, ev.RepeatAgreement)
	}
}

func TestChooseNextSameSceneAndUnrated(t *testing.T) {
	loops := map[int][]int{10: {1, 2, 3}, 20: {4, 5}}
	rated := []RatedPair{{1, 2, "s"}, {1, 3, "s"}, {2, 3, "old"}}
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 50; i++ {
		c := chooseSameScene(loops, rated, "s", rng)
		if c == nil {
			t.Fatal("no pair")
		}
		if c.A >= c.B {
			t.Fatalf("A %d >= B %d", c.A, c.B)
		}
		// (4,5) is the only never-rated pair; (2,3) may come back as a repeat
		ok := (c.SceneID == 20 && c.A == 4 && c.B == 5 && !c.IsRepeat) ||
			(c.SceneID == 10 && c.A == 2 && c.B == 3 && c.IsRepeat)
		if !ok {
			t.Fatalf("unexpected pick %+v", c)
		}
	}
	all := append(append([]RatedPair{}, rated...), RatedPair{4, 5, "s"}, RatedPair{2, 3, "s"})
	if c := chooseSameScene(loops, all, "s", rng); c != nil {
		t.Fatalf("every pair asked this session, got %+v", c)
	}
}

func TestChooseNextMixesCrossScene(t *testing.T) {
	loops := map[int][]int{10: {1, 2, 3, 4}, 20: {5, 6, 7, 8}, 30: {9, 10, 11, 12}}
	rng := rand.New(rand.NewSource(2))
	sceneOf := map[int]int{}
	for s, ids := range loops {
		for _, id := range ids {
			sceneOf[id] = s
		}
	}
	cross := 0
	for i := 0; i < 1000; i++ {
		c := ChooseNext(loops, nil, "s", rng)
		if c.A >= c.B || sceneOf[c.A] != c.SceneID || sceneOf[c.B] != c.SceneBID {
			t.Fatalf("bad choice %+v", c)
		}
		if c.CrossScene != (c.SceneID != c.SceneBID) {
			t.Fatalf("CrossScene flag wrong: %+v", c)
		}
		if c.CrossScene {
			cross++
		}
	}
	if cross < 250 || cross > 350 {
		t.Fatalf("cross-scene share %d/1000, want about 300", cross)
	}
}

// Cross-scene picks driven by a scene preference should give that scene the top term.
func TestSceneTermsRankScenes(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	d := len(FeatureNames)
	feat := func() []float64 {
		f := make([]float64, d)
		for j := range f {
			f[j] = rng.NormFloat64()
		}
		return f
	}
	var picks []Pick
	for i := 0; i < 90; i++ {
		sa, sb := 1+rng.Intn(3), 1+rng.Intn(3)
		if sa == sb {
			continue
		}
		// scene 3 is loved, scene 1 is not
		picks = append(picks, Pick{A: feat(), B: feat(), SceneA: sa, SceneB: sb, AWon: sa > sb, AFirst: rng.Intn(2) == 0})
	}
	mean, std := Scaling([][]float64{feat(), feat(), feat()})
	m := Fit(picks, mean, std)
	if !(m.SceneTerm(3) > m.SceneTerm(2) && m.SceneTerm(2) > m.SceneTerm(1)) {
		t.Fatalf("scene terms %v for scenes %v: want 3 > 2 > 1", m.SceneTerms, m.Scenes)
	}
}

func TestSourceBasename(t *testing.T) {
	for in, want := range map[string]string{
		"/mnt/f/a/b.mp4": "b.mp4",
		`F:\a\b c.mp4`:   "b c.mp4",
		"plain.mp4":      "plain.mp4",
	} {
		if got := (DetectorResult{SourcePath: in}).SourceBasename(); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}
