package looprating

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
)

// Sources: the prototype's out2 results, and the generator plugin's.
const (
	SourceDetectorV2    = "loopdetect_v2"
	SourceLoopGenerator = "loop_generator"
)

// Candidate statuses.
const (
	StatusPicked   = "picked"
	StatusNearMiss = "near_miss"
	StatusRejected = "rejected"
)

// DetectorResult is one result.json: one source video and its candidates.
type DetectorResult struct {
	File       string // the result.json, relative to the loops folder
	SourcePath string // the source video's path when the detector ran
	// fingerprints of the source video, if result.json carries them (later detector
	// versions should write them; v2 doesn't)
	Oshash, MD5 string
	// the detector version that produced it; nil for the prototype's results
	Detector   *DetectorInfo
	Candidates []ImportedCandidate
}

// DetectorInfo is how a generator result names its detector version.
type DetectorInfo struct {
	Fingerprint string         `json:"fingerprint"`
	Settings    map[string]any `json:"settings"`
	CodeVersion string         `json:"code_version"`
	CodeHash    string         `json:"code_hash"`
}

// Source is the candidates' source label: the prototype's or the generator plugin's.
func (r DetectorResult) Source() string {
	if r.Detector != nil {
		return SourceLoopGenerator
	}
	return SourceDetectorV2
}

// ImportedCandidate is one candidate read from a detector result.json.
type ImportedCandidate struct {
	Status       string
	RejectReason *string
	Rank         *int
	WindowStart  float64
	WindowEnd    float64
	StartSeconds *float64
	EndSeconds   *float64
	ClipPath     *string // the loop clip relative to the loops folder (slash-separated), if one was cut
	Features     string  // JSON
}

type resultJSON struct {
	Oshash   string                       `json:"oshash"`
	Detector *DetectorInfo                `json:"detector"`
	MD5      string                       `json:"md5"`
	Path     string                       `json:"path"`
	Duration float64                      `json:"duration"`
	Tuning   map[string]any               `json:"tuning"`
	Loops    []resultLoop                 `json:"loops"`
	Windows  []map[string]json.RawMessage `json:"nudenet_candidates"`
}

type resultLoop struct {
	Rank   int                        `json:"rank"`
	Window map[string]json.RawMessage `json:"window"`
	Loop   loopCut                    `json:"loop"`
}

// loopCut is a loop found inside a window and cut to a clip.
type loopCut struct {
	Start     float64 `json:"start"`
	Frames    int     `json:"frames"`
	Dur       float64 `json:"dur"`
	SeamCost  float64 `json:"seam_cost"`
	SeamRatio float64 `json:"seam_ratio"`
	File      string  `json:"file"`
}

// features are the loop's own values, merged into the window's features.
func (l loopCut) features() map[string]any {
	return map[string]any{
		"loop_start": l.Start, "loop_dur": l.Dur, "loop_frames": l.Frames,
		"loop_seam_cost": l.SeamCost, "loop_seam_ratio": l.SeamRatio,
	}
}

// ReadDetectorDir reads every result.json one or two folders below dir: the prototype's
// <dir>/<scene>/ layout, and the generator plugin's <dir>/generated/<oshash>/. Clips are
// used in place; nothing is copied. (Glob follows symlinked folders.)
func ReadDetectorDir(dir string) ([]DetectorResult, error) {
	var matches []string
	for _, pattern := range []string{
		filepath.Join(dir, "*", "result.json"),
		filepath.Join(dir, "*", "*", "result.json"),
	} {
		m, err := filepath.Glob(pattern)
		if err != nil {
			return nil, err
		}
		matches = append(matches, m...)
	}
	sort.Strings(matches)
	var ret []DetectorResult
	for _, m := range matches {
		r, err := readResult(dir, m)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m, err)
		}
		ret = append(ret, *r)
	}
	return ret, nil
}

func readResult(root, path string) (*DetectorResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var r resultJSON
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)
	rel := func(p string) string {
		r, err := filepath.Rel(root, p)
		if err != nil {
			return filepath.ToSlash(p)
		}
		return filepath.ToSlash(r)
	}
	res := &DetectorResult{File: rel(path), SourcePath: r.Path, Oshash: r.Oshash, MD5: r.MD5, Detector: r.Detector}
	clipPath := func(file string) *string {
		if file == "" {
			return nil
		}
		clip := filepath.Join(dir, filepath.FromSlash(file))
		if _, err := os.Stat(clip); err != nil {
			return nil
		}
		p := rel(clip)
		return &p
	}
	// keys added to every window's features
	extra := map[string]any{"scene_duration": r.Duration, "detector_version": r.Tuning["version"]}

	var ret []ImportedCandidate
	picked := map[float64]bool{}
	for _, l := range r.Loops {
		t0, t1 := num(l.Window, "t0"), num(l.Window, "t1")
		picked[t0] = true
		more := l.Loop.features()
		more["rank"] = l.Rank
		feat := merge(l.Window, extra, more)
		c := ImportedCandidate{
			Status:      StatusPicked,
			WindowStart: t0, WindowEnd: t1, Features: feat,
		}
		rank, start, end := l.Rank, l.Loop.Start, l.Loop.Start+l.Loop.Dur
		c.Rank, c.StartSeconds, c.EndSeconds = &rank, &start, &end
		c.ClipPath = clipPath(l.Loop.File)
		ret = append(ret, c)
	}
	// the windows the detector scored closely but did not pick: near-misses, and those
	// it rejected on a hard gate. The prototype cut no clip for them; the generator
	// plugin does, as a "loop" object inside the window.
	for _, w := range r.Windows {
		t0, t1 := num(w, "t0"), num(w, "t1")
		if picked[t0] {
			continue
		}
		var lc *loopCut
		if raw, ok := w["loop"]; ok {
			_ = json.Unmarshal(raw, &lc)
			delete(w, "loop")
		}
		var more map[string]any
		if lc != nil {
			more = lc.features()
		}
		c := ImportedCandidate{
			Status:      StatusNearMiss,
			WindowStart: t0, WindowEnd: t1, Features: merge(w, extra, more),
		}
		if lc != nil {
			// the loop point is kept even when no clip was cut for it (the generator cuts
			// only the clips that will be rated); ClipPath is nil then
			start, end := lc.Start, lc.Start+lc.Dur
			c.StartSeconds, c.EndSeconds, c.ClipPath = &start, &end, clipPath(lc.File)
		}
		var reason *string
		_ = json.Unmarshal(w["rejected"], &reason)
		if reason != nil {
			c.Status, c.RejectReason = StatusRejected, reason
		}
		ret = append(ret, c)
	}
	res.Candidates = ret
	return res, nil
}

// SourceBasename is the source video's file name, whichever OS wrote the path.
func (r DetectorResult) SourceBasename() string {
	p := r.SourcePath
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' || p[i] == '\\' {
			return p[i+1:]
		}
	}
	return p
}

func num(m map[string]json.RawMessage, k string) float64 {
	var v float64
	if err := json.Unmarshal(m[k], &v); err != nil {
		return math.NaN()
	}
	return v
}

func merge(raw map[string]json.RawMessage, extra, more map[string]any) string {
	out := map[string]any{}
	for k, v := range raw {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	for k, v := range more {
		out[k] = v
	}
	b, err := json.Marshal(out)
	if err != nil {
		return "{}"
	}
	return string(b)
}
