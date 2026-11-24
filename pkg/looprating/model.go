// Package looprating is the fork's loop rating logic: reading the loop detector's output,
// choosing which two loops of a scene to compare next, and fitting a small taste model
// (Bradley-Terry / logistic regression on feature differences) to Pranav's picks.
// Storage is loops.sqlite (db.go); the API is internal/api/resolver_fork_loop_rating.go.
package looprating

import (
	"encoding/json"
	"math"
	"sort"
)

// FeatureNames are the detector values the model weighs. Each is read from a
// candidate's features JSON (see Features).
var FeatureNames = []string{
	"final",        // the detector's own score (v2)
	"rhythm",       // periodic motion, 0..1
	"intensity",    // how hard the motion is, relative to the scene
	"motion_rel",   // motion relative to the scene's range
	"explicitness", // NudeNet, 0..1
	"graphic_area", // share of the frame that is a genital close-up
	"face_frac",    // share of sampled frames with a face
	"luma",         // brightness, 0..255
	"steady",       // 1 = no camera movement
	"centre_ratio", // motion in the centre vs the border
	"position",     // where in the scene, 0..1
	"loop_dur",     // loop length, seconds
	"seam_ratio",   // seam cost / a typical frame step (lower = cleaner cut)
}

// Features reads the model's features from a candidate's stored features JSON.
// Missing values are NaN (filled with the mean when standardised).
func Features(featuresJSON string) []float64 {
	var m map[string]any
	_ = json.Unmarshal([]byte(featuresJSON), &m)
	num := func(k string) float64 {
		if v, ok := m[k].(float64); ok {
			return v
		}
		return math.NaN()
	}
	ret := make([]float64, len(FeatureNames))
	for i, name := range FeatureNames {
		switch name {
		case "position":
			ret[i] = num("t0") / num("scene_duration")
		case "loop_dur":
			ret[i] = num("loop_dur")
		case "seam_ratio":
			ret[i] = num("loop_seam_ratio")
		default:
			ret[i] = num(name)
		}
	}
	return ret
}

// Pick is one decisive answer between loop A (the lower id) and loop B: did A win, and
// was A shown first. SceneA and SceneB are equal for a same-scene pair.
type Pick struct {
	A, B           []float64 // raw features
	SceneA, SceneB int
	AWon           bool
	AFirst         bool
	ADetector      float64 // detector score of A and B, for the baseline
	BDetector      float64
}

// SameScene says whether both loops come from one scene.
func (p Pick) SameScene() bool { return p.SceneA == p.SceneB }

// Model is a fitted taste model. A loop's utility is its moment score (feature weights)
// plus its scene's term. In a same-scene pair the scene terms cancel, so those picks
// teach only "which moment"; cross-scene pairs also teach the scene terms, which rank
// scenes. Score(features) ranks moments within a scene.
type Model struct {
	Features   []string  `json:"features"`
	Mean       []float64 `json:"mean"`
	Std        []float64 `json:"std"`
	Weights    []float64 `json:"weights"`
	FirstShown float64   `json:"first_shown"`
	Scenes     []int     `json:"scenes"`
	SceneTerms []float64 `json:"scene_terms"`
}

// Score is the model's preference for a moment with these raw features, scene aside.
func (m Model) Score(f []float64) float64 {
	z := standardise(f, m.Mean, m.Std)
	s := 0.0
	for i, w := range m.Weights {
		s += w * z[i]
	}
	return s
}

// SceneTerm is a scene's learned preference (0 for a scene no cross-scene pick touched).
func (m Model) SceneTerm(scene int) float64 {
	for i, s := range m.Scenes {
		if s == scene {
			return m.SceneTerms[i]
		}
	}
	return 0
}

// PA is the probability that A wins over B, given which was shown first.
func (m Model) PA(p Pick) float64 {
	u := m.Score(p.A) - m.Score(p.B) + m.FirstShown*sign(p.AFirst)
	if !p.SameScene() {
		u += m.SceneTerm(p.SceneA) - m.SceneTerm(p.SceneB)
	}
	return sigmoid(u)
}

// Scaling computes the mean and spread of each feature over all loops, so weights are
// comparable across features. A feature that never varies gets std 0 and weight 0.
func Scaling(all [][]float64) (mean, std []float64) {
	d := len(FeatureNames)
	mean = make([]float64, d)
	std = make([]float64, d)
	for j := 0; j < d; j++ {
		n, s, ss := 0.0, 0.0, 0.0
		for _, f := range all {
			if !math.IsNaN(f[j]) && !math.IsInf(f[j], 0) {
				n++
				s += f[j]
				ss += f[j] * f[j]
			}
		}
		if n == 0 {
			continue
		}
		mean[j] = s / n
		v := ss/n - mean[j]*mean[j]
		if v > 1e-12 {
			std[j] = math.Sqrt(v)
		}
	}
	return mean, std
}

func standardise(f, mean, std []float64) []float64 {
	z := make([]float64, len(f))
	for j := range f {
		if std[j] == 0 || math.IsNaN(f[j]) || math.IsInf(f[j], 0) {
			continue
		}
		z[j] = (f[j] - mean[j]) / std[j]
	}
	return z
}

// lambda is the L2 penalty: with ~100 picks and 13 features, strong enough to keep
// weights near zero until the picks clearly move them. Scene terms share it.
const lambda = 2.0

// design turns picks into regression rows: feature differences, the first-shown sign,
// then one column per scene seen in a cross-scene pick (+1 for A's scene, -1 for B's).
func design(picks []Pick, mean, std []float64, scenes []int) ([][]float64, []float64) {
	d := len(FeatureNames)
	col := map[int]int{}
	for i, s := range scenes {
		col[s] = d + 1 + i
	}
	rows := make([][]float64, len(picks))
	ys := make([]float64, len(picks))
	for i, p := range picks {
		za, zb := standardise(p.A, mean, std), standardise(p.B, mean, std)
		r := make([]float64, d+1+len(scenes))
		for j := 0; j < d; j++ {
			r[j] = za[j] - zb[j]
		}
		r[d] = sign(p.AFirst)
		if !p.SameScene() {
			if c, ok := col[p.SceneA]; ok {
				r[c] = 1
			}
			if c, ok := col[p.SceneB]; ok {
				r[c] = -1
			}
		}
		rows[i] = r
		if p.AWon {
			ys[i] = 1
		}
	}
	return rows, ys
}

// crossScenes lists the scenes that appear in cross-scene picks, sorted.
func crossScenes(picks []Pick) []int {
	seen := map[int]bool{}
	var ret []int
	for _, p := range picks {
		if p.SameScene() {
			continue
		}
		for _, s := range []int{p.SceneA, p.SceneB} {
			if !seen[s] {
				seen[s] = true
				ret = append(ret, s)
			}
		}
	}
	sort.Ints(ret)
	return ret
}

// Fit fits the model on picks by Newton's method with an L2 penalty.
func Fit(picks []Pick, mean, std []float64) Model {
	return fitFrom(picks, mean, std, crossScenes(picks), nil)
}

// fitFrom fits with a fixed scene list, starting from theta (nil = zeros).
func fitFrom(picks []Pick, mean, std []float64, scenes []int, theta []float64) Model {
	d := len(FeatureNames)
	rows, ys := design(picks, mean, std, scenes)
	theta = newton(rows, ys, d+1+len(scenes), theta)
	return Model{
		Features:   FeatureNames,
		Mean:       mean,
		Std:        std,
		Weights:    theta[:d],
		FirstShown: theta[d],
		Scenes:     scenes,
		SceneTerms: theta[d+1:],
	}
}

func (m Model) theta() []float64 {
	return append(append(append([]float64{}, m.Weights...), m.FirstShown), m.SceneTerms...)
}

func newton(rows [][]float64, ys []float64, k int, start []float64) []float64 {
	theta := make([]float64, k)
	copy(theta, start)
	for iter := 0; iter < 30; iter++ {
		g := make([]float64, k)
		h := make([][]float64, k)
		for a := range h {
			h[a] = make([]float64, k)
			h[a][a] = lambda
			g[a] = lambda * theta[a]
		}
		for i, r := range rows {
			p := sigmoid(dot(theta, r))
			w := p * (1 - p)
			for a := 0; a < k; a++ {
				if r[a] == 0 {
					continue
				}
				g[a] += (p - ys[i]) * r[a]
				for b := 0; b < k; b++ {
					h[a][b] += w * r[a] * r[b]
				}
			}
		}
		step := solve(h, g)
		maxStep := 0.0
		for a := range theta {
			theta[a] -= step[a]
			maxStep = math.Max(maxStep, math.Abs(step[a]))
		}
		if maxStep < 1e-6 {
			break
		}
	}
	return theta
}

func solve(h [][]float64, g []float64) []float64 {
	n := len(g)
	m := make([][]float64, n)
	for i := range m {
		m[i] = append(append([]float64{}, h[i]...), g[i])
	}
	for c := 0; c < n; c++ {
		p := c
		for r := c + 1; r < n; r++ {
			if math.Abs(m[r][c]) > math.Abs(m[p][c]) {
				p = r
			}
		}
		m[c], m[p] = m[p], m[c]
		for r := c + 1; r < n; r++ {
			f := m[r][c] / m[c][c]
			for k := c; k <= n; k++ {
				m[r][k] -= f * m[c][k]
			}
		}
	}
	x := make([]float64, n)
	for r := n - 1; r >= 0; r-- {
		s := m[r][n]
		for k := r + 1; k < n; k++ {
			s -= m[r][k] * x[k]
		}
		x[r] = s / m[r][r]
	}
	return x
}

// Evaluation is what the readout shows about a fit.
// Evaluation is what the readout shows about a fit.
type Evaluation struct {
	Model Model `json:"model"`
	// Accuracy is leave-one-out: each pick is predicted by a model fitted on the others,
	// so it is an honest "predicts X% of your picks". Nil below MinPicks.
	Accuracy *float64 `json:"accuracy"`
	// the same, split by pair type (nil when that type has no picks)
	SameSceneAccuracy  *float64 `json:"same_scene_accuracy"`
	CrossSceneAccuracy *float64 `json:"cross_scene_accuracy"`
	SameScenePicks     int      `json:"same_scene_picks"`
	CrossScenePicks    int      `json:"cross_scene_picks"`
	// Baseline is how often the detector's own score (higher wins) matched the pick.
	Baseline *float64 `json:"baseline"`
	// FirstShownRate is how often the loop shown first won.
	FirstShownRate *float64 `json:"first_shown_rate"`
	// RepeatAgreement is how often a re-asked pair got the same answer as before.
	RepeatAgreement *float64 `json:"repeat_agreement"`
	Repeats         int      `json:"repeats"`
	Picks           int      `json:"picks"`
}

// MinPicks is the fewest decisive picks before an accuracy is reported.
const MinPicks = 8

// Evaluate fits on all picks and measures it. answers holds every comparison (including
// ties) in order, as (pair, answer), for the repeat agreement.
func Evaluate(picks []Pick, mean, std []float64, answers []PairAnswer) Evaluation {
	full := Fit(picks, mean, std)
	ev := Evaluation{Model: full, Picks: len(picks)}
	n := len(picks)
	if n >= MinPicks {
		var right, base, first float64
		var rightBy, nBy [2]float64 // [same, cross]
		start := full.theta()
		for i := range picks {
			rest := make([]Pick, 0, n-1)
			rest = append(rest, picks[:i]...)
			rest = append(rest, picks[i+1:]...)
			// warm start from the full fit: a couple of Newton steps instead of ~8
			m := fitFrom(rest, mean, std, full.Scenes, start)
			h := hit(m.PA(picks[i]), picks[i].AWon)
			right += h
			t := 0
			if !picks[i].SameScene() {
				t = 1
			}
			rightBy[t] += h
			nBy[t]++
			base += hit(sigmoid(picks[i].ADetector-picks[i].BDetector), picks[i].AWon)
			if picks[i].AWon == picks[i].AFirst {
				first++
			}
		}
		acc, b, f := right/float64(n), base/float64(n), first/float64(n)
		ev.Accuracy, ev.Baseline, ev.FirstShownRate = &acc, &b, &f
		if nBy[0] > 0 {
			v := rightBy[0] / nBy[0]
			ev.SameSceneAccuracy = &v
		}
		if nBy[1] > 0 {
			v := rightBy[1] / nBy[1]
			ev.CrossSceneAccuracy = &v
		}
	}
	for _, p := range picks {
		if p.SameScene() {
			ev.SameScenePicks++
		} else {
			ev.CrossScenePicks++
		}
	}
	last := map[[2]int]string{}
	same := 0
	for _, a := range answers {
		if prev, ok := last[a.Pair]; ok {
			ev.Repeats++
			if prev == a.Answer {
				same++
			}
		}
		last[a.Pair] = a.Answer
	}
	if ev.Repeats > 0 {
		r := float64(same) / float64(ev.Repeats)
		ev.RepeatAgreement = &r
	}
	return ev
}

type PairAnswer struct {
	Pair   [2]int
	Answer string
}

// TopWeights returns feature weights sorted by size, largest first.
func (m Model) TopWeights() []FeatureWeight {
	ret := make([]FeatureWeight, len(m.Weights))
	for i, w := range m.Weights {
		ret[i] = FeatureWeight{Name: m.Features[i], Weight: w}
	}
	sort.SliceStable(ret, func(i, j int) bool { return math.Abs(ret[i].Weight) > math.Abs(ret[j].Weight) })
	return ret
}

type FeatureWeight struct {
	Name   string
	Weight float64
}

func hit(p float64, aWon bool) float64 {
	switch {
	case p == 0.5:
		return 0.5
	case (p > 0.5) == aWon:
		return 1
	}
	return 0
}

func sigmoid(x float64) float64 { return 1 / (1 + math.Exp(-x)) }

func sign(b bool) float64 {
	if b {
		return 1
	}
	return -1
}

func dot(a, b []float64) float64 {
	s := 0.0
	for i := range a {
		s += a[i] * b[i]
	}
	return s
}
