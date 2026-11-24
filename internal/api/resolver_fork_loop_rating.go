package api

// fork: loop rating. Pranav compares two loops of the same scene; his picks train a small
// taste model (pkg/looprating). Storage is loops.sqlite (pkg/looprating/db.go), clips are served by
// routes_fork_loop.go. Rating a loop is never a view or a play (decision 0004): nothing
// here touches view or play history. See docs/decisions/0009-loop-rating-storage.md.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stashapp/stash/internal/manager"
	"github.com/stashapp/stash/pkg/hash/oshash"
	"github.com/stashapp/stash/pkg/logger"
	"github.com/stashapp/stash/pkg/looprating"
	"github.com/stashapp/stash/pkg/models"
)

// loopsFolderKey is the UI config setting (Settings > Interface > This library) that
// holds the loop detector's output folder. Clip paths are stored relative to it.
const loopsFolderKey = "loopsFolder"

func loopsFolder() string {
	v, _ := manager.GetInstance().Config.GetUIConfiguration()[loopsFolderKey].(string)
	return strings.TrimSpace(v)
}

// loops.sqlite, next to Stash's database (pkg/looprating/db.go). Opened on first use
// and kept open; a failed open is retried on the next request.
var (
	loopsDBMu sync.Mutex
	loopsDBv  *looprating.DB
)

func openLoopsDB() (*looprating.DB, error) {
	loopsDBMu.Lock()
	defer loopsDBMu.Unlock()
	if loopsDBv != nil {
		return loopsDBv, nil
	}
	dir := filepath.Dir(manager.GetInstance().Config.GetDatabasePath())
	db, err := looprating.Open(dir)
	if err != nil {
		return nil, fmt.Errorf("opening loop rating database: %w", err)
	}
	loopsDBv = db
	return db, nil
}

// loopStore is the loop store outside any transaction.
func loopStore() (looprating.Store, error) {
	db, err := openLoopsDB()
	if err != nil {
		return looprating.Store{}, err
	}
	return db.Store(), nil
}

var loopAnswers = map[LoopComparisonAnswer]string{
	LoopComparisonAnswerA:        "a",
	LoopComparisonAnswerB:        "b",
	LoopComparisonAnswerCantTell: "cant_tell",
	LoopComparisonAnswerBothGood: "both_good",
	LoopComparisonAnswerBothBad:  "both_bad",
}

var loopNoteTargets = map[LoopNoteTarget]string{
	LoopNoteTargetA:    "a",
	LoopNoteTargetB:    "b",
	LoopNoteTargetPair: "pair",
}

const (
	loopPairSameScene  = "same_scene"
	loopPairCrossScene = "cross_scene"
)

func loopCandidateToAPI(ctx context.Context, c looprating.LoopCandidate) *LoopCandidate {
	ret := &LoopCandidate{
		ID:           strconv.Itoa(c.ID),
		SceneID:      strconv.Itoa(c.SceneID),
		Status:       c.Status,
		RejectReason: c.RejectReason,
		Rank:         c.Rank,
		WindowStart:  c.WindowStart,
		WindowEnd:    c.WindowEnd,
		StartSeconds: c.StartSeconds,
		EndSeconds:   c.EndSeconds,
		Features:     map[string]any{},
	}
	_ = json.Unmarshal([]byte(c.Features), &ret.Features)
	if c.ClipPath != nil {
		baseURL, _ := ctx.Value(BaseURLCtxKey).(string)
		u := fmt.Sprintf("%s/loop/%d/clip", baseURL, c.ID)
		ret.ClipURL = &u
	}
	return ret
}

// loopsByScene groups the ids of loops that have a clip by scene.
func loopsByScene(cands []looprating.LoopCandidate) map[int][]int {
	ret := map[int][]int{}
	for _, c := range cands {
		if c.ClipPath != nil {
			ret[c.SceneID] = append(ret[c.SceneID], c.ID)
		}
	}
	return ret
}

// UI config settings (Loops page and Settings > Interface > This library): scenes per
// rating batch (default 8), showings that retire a clip (4), batches before a scene may
// come back (3). loopsClipsPerScene (6) is read by the generator plugin.
const (
	loopsBatchSizeKey   = "loopsBatchSize"
	loopsMaxShowsKey    = "loopsMaxShows"
	loopsReturnAfterKey = "loopsReturnAfter"
)

func loopUIInt(key string, def int) int {
	if v, ok := manager.GetInstance().Config.GetUIConfiguration()[key].(float64); ok && v >= 1 {
		return int(v)
	}
	return def
}

func loopBatchSettings() looprating.Settings {
	return looprating.Settings{
		BatchSize:   loopUIInt(loopsBatchSizeKey, looprating.DefaultBatchSize),
		MaxShows:    loopUIInt(loopsMaxShowsKey, looprating.DefaultMaxShows),
		ReturnAfter: loopUIInt(loopsReturnAfterKey, looprating.DefaultReturnAfter),
	}
}

var loopBatchMu sync.Mutex

// loopBatchPlan works out the active batch and opens the next one when it is nearly used
// up (see looprating.PlanBatches).
func loopBatchPlan(ctx context.Context, ls looprating.Store, cands []looprating.LoopCandidate, comps []looprating.LoopComparison) (looprating.BatchPlan, error) {
	// the page asks for stats and the next pair at the same time: without the lock both
	// would open the same next batch
	loopBatchMu.Lock()
	defer loopBatchMu.Unlock()
	batches, err := ls.Batches(ctx)
	if err != nil {
		return looprating.BatchPlan{}, err
	}
	plan := looprating.PlanBatches(batches, cands, comps, loopBatchSettings())
	if plan.Open != nil {
		if err := ls.OpenBatch(ctx, *plan.Open); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

// LoopRecutDue lists scenes due to come back to rating whose clips haven't been cut yet:
// the generator cuts them from the windows it stored.
func (r *queryResolver) LoopRecutDue(ctx context.Context) ([]string, error) {
	ls, err := loopStore()
	if err != nil {
		return nil, err
	}
	cands, err := ls.Candidates(ctx)
	if err != nil {
		return nil, err
	}
	comps, err := ls.Comparisons(ctx)
	if err != nil {
		return nil, err
	}
	batches, err := ls.Batches(ctx)
	if err != nil {
		return nil, err
	}
	ret := []string{}
	for _, id := range looprating.RecutDue(batches, cands, comps, loopBatchSettings()) {
		ret = append(ret, strconv.Itoa(id))
	}
	return ret, nil
}

func (r *queryResolver) LoopRatingNextPair(ctx context.Context, sessionID string) (ret *LoopRatingPair, err error) {
	ls, err := loopStore()
	if err != nil {
		return nil, err
	}
	// the read transaction is Stash's, for scene titles; loop data comes from loops.sqlite
	if err := r.withReadTxn(ctx, func(ctx context.Context) error {
		cands, err := ls.Candidates(ctx)
		if err != nil {
			return err
		}
		comps, err := ls.Comparisons(ctx)
		if err != nil {
			return err
		}
		rated := make([]looprating.RatedPair, len(comps))
		for i, c := range comps {
			rated[i] = looprating.RatedPair{A: c.LoopAID, B: c.LoopBID, SessionID: c.SessionID}
		}
		rng := rand.New(rand.NewSource(time.Now().UnixNano()))
		plan, err := loopBatchPlan(ctx, ls, cands, comps)
		if err != nil {
			return err
		}
		choice := looprating.ChooseNext(plan.Eligible, rated, sessionID, rng)
		if choice == nil {
			return nil
		}
		byID := map[int]looprating.LoopCandidate{}
		for _, c := range cands {
			byID[c.ID] = c
		}
		title := func(id int) string {
			if scene, err := r.repository.Scene.Find(ctx, id); err == nil && scene != nil {
				return scene.GetTitle()
			}
			return ""
		}
		pairType := loopPairSameScene
		if choice.CrossScene {
			pairType = loopPairCrossScene
		}
		first := choice.B
		if choice.AFirst {
			first = choice.A
		}
		ret = &LoopRatingPair{
			PairType:     pairType,
			SceneID:      strconv.Itoa(choice.SceneID),
			SceneTitle:   title(choice.SceneID),
			SceneBID:     strconv.Itoa(choice.SceneBID),
			SceneBTitle:  title(choice.SceneBID),
			LoopA:        loopCandidateToAPI(ctx, byID[choice.A]),
			LoopB:        loopCandidateToAPI(ctx, byID[choice.B]),
			FirstShownID: strconv.Itoa(first),
			IsRepeat:     choice.IsRepeat,
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return ret, nil
}

func (r *queryResolver) LoopRatingStats(ctx context.Context, sessionID *string) (ret *LoopRatingStats, err error) {
	ret = &LoopRatingStats{}
	ls, err := loopStore()
	if err != nil {
		return nil, err
	}
	if err := func() error {
		cands, err := ls.Candidates(ctx)
		if err != nil {
			return err
		}
		comps, err := ls.Comparisons(ctx)
		if err != nil {
			return err
		}
		byScene := loopsByScene(cands)
		ret.Scenes = len(byScene)
		for _, ids := range byScene {
			ret.LoopsWithClips += len(ids)
			ret.Pairs += len(ids) * (len(ids) - 1) / 2
		}
		ret.LoopsWithoutClips = len(cands) - ret.LoopsWithClips
		rated := map[[2]int]bool{}
		for _, c := range comps {
			ret.TotalPicks++
			if c.Answer == "a" || c.Answer == "b" {
				ret.DecisivePicks++
			}
			if sessionID != nil && c.SessionID == *sessionID {
				ret.SessionPicks++
			}
			rated[[2]int{c.LoopAID, c.LoopBID}] = true
		}
		ret.PairsRated = len(rated)
		plan, err := loopBatchPlan(ctx, ls, cands, comps)
		if err != nil {
			return err
		}
		ret.Batch = &LoopBatchInfo{
			Number: plan.State.Number, ScenesInBatch: plan.State.ScenesInBatch,
			PairsLeft: plan.State.PairsLeft, ScenesWaiting: plan.State.ScenesWaiting,
			BatchesWaiting: plan.State.BatchesWaiting, ScenesReady: plan.State.ScenesReady, BatchSize: plan.State.BatchSize, ScenesReturning: plan.State.Returning,
		}
		return nil
	}(); err != nil {
		return nil, err
	}
	return ret, nil
}

func (r *queryResolver) LoopModelReadout(ctx context.Context) (*LoopModelReadout, error) {
	ls, err := loopStore()
	if err != nil {
		return nil, err
	}
	return loopReadout(ctx, ls)
}

func (r *queryResolver) LoopScenesWithLoops(ctx context.Context) ([]string, error) {
	ls, err := loopStore()
	if err != nil {
		return nil, err
	}
	cands, err := ls.Candidates(ctx)
	if err != nil {
		return nil, err
	}
	seen := map[int]bool{}
	ret := []string{}
	for _, c := range cands {
		if !seen[c.SceneID] {
			seen[c.SceneID] = true
			ret = append(ret, strconv.Itoa(c.SceneID))
		}
	}
	return ret, nil
}

func (r *queryResolver) LoopGeneratorStatus(ctx context.Context) (map[string]any, error) {
	folder := loopsFolder()
	if folder == "" {
		return nil, nil
	}
	statusPath := filepath.Join(folder, "generated", "status.json")
	data, err := os.ReadFile(statusPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ret map[string]any
	if err := json.Unmarshal(data, &ret); err != nil {
		return nil, fmt.Errorf("reading loop generator status: %w", err)
	}
	// the generator rewrites the file every few seconds while it runs; a "running" file
	// that has gone quiet means the run was killed (Stash's task Cancel) mid-way
	if running, _ := ret["running"].(bool); running {
		if fi, err := os.Stat(statusPath); err == nil && time.Since(fi.ModTime()) > loopStatusStale {
			ret["running"] = false
			ret["killed"] = true
			ret["current_scene"] = nil
		} else if _, err := os.Stat(filepath.Join(folder, "generated", loopStopFlag)); err == nil {
			ret["stopping"] = true
		}
	}
	return ret, nil
}

const (
	loopStopFlag    = "stop.flag"
	loopStatusStale = 90 * time.Second
)

// LoopGeneratorStop asks the running generator to stop after its current scene: it checks
// for the flag file between scenes, finishes that scene (clips and import), then exits.
func (r *mutationResolver) LoopGeneratorStop(ctx context.Context) (bool, error) {
	folder := loopsFolder()
	if folder == "" {
		return false, fmt.Errorf("set the Loops folder first")
	}
	dir := filepath.Join(folder, "generated")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	return true, os.WriteFile(filepath.Join(dir, loopStopFlag), []byte("stop"), 0o644)
}

func loopReadout(ctx context.Context, ls looprating.Store) (*LoopModelReadout, error) {
	fits, err := ls.LatestModelFits(ctx, 2)
	if err != nil {
		return nil, err
	}
	ret := &LoopModelReadout{}
	var prev *looprating.Evaluation
	if len(fits) > 1 {
		ret.Previous, prev = loopFitToAPI(fits[1], nil)
	}
	if len(fits) > 0 {
		ret.Current, _ = loopFitToAPI(fits[0], prev)
	}
	return ret, nil
}

func loopFitToAPI(f looprating.LoopModelFit, prev *looprating.Evaluation) (*LoopModelFit, *looprating.Evaluation) {
	var ev looprating.Evaluation
	_ = json.Unmarshal([]byte(f.Model), &ev)
	prevW := map[string]float64{}
	if prev != nil {
		for i, n := range prev.Model.Features {
			if i < len(prev.Model.Weights) {
				prevW[n] = prev.Model.Weights[i]
			}
		}
	}
	ret := &LoopModelFit{
		ID:                 strconv.Itoa(f.ID),
		Picks:              f.Picks,
		Accuracy:           ev.Accuracy,
		BaselineAccuracy:   ev.Baseline,
		FirstShownWeight:   ev.Model.FirstShown,
		FirstShownPickRate: ev.FirstShownRate,
		RepeatAgreement:    ev.RepeatAgreement,
		Repeats:            ev.Repeats,
		SameSceneAccuracy:  ev.SameSceneAccuracy,
		CrossSceneAccuracy: ev.CrossSceneAccuracy,
		SameScenePicks:     ev.SameScenePicks,
		CrossScenePicks:    ev.CrossScenePicks,
		SceneTerms:         []*LoopSceneTerm{},
		CreatedAt:          f.CreatedAt,
	}
	for i, id := range ev.Model.Scenes {
		if i < len(ev.Model.SceneTerms) {
			ret.SceneTerms = append(ret.SceneTerms, &LoopSceneTerm{SceneID: strconv.Itoa(id), Term: ev.Model.SceneTerms[i]})
		}
	}
	sort.SliceStable(ret.SceneTerms, func(i, j int) bool { return ret.SceneTerms[i].Term > ret.SceneTerms[j].Term })
	for _, w := range ev.Model.TopWeights() {
		fw := &LoopModelFeatureWeight{Name: w.Name, Weight: w.Weight}
		if p, ok := prevW[w.Name]; ok {
			c := w.Weight - p
			fw.Change = &c
		}
		ret.Weights = append(ret.Weights, fw)
	}
	return ret, &ev
}

func (r *mutationResolver) LoopComparisonAdd(ctx context.Context, input LoopComparisonInput) (string, error) {
	a, errA := strconv.Atoi(input.LoopAID)
	b, errB := strconv.Atoi(input.LoopBID)
	first, errF := strconv.Atoi(input.FirstShownID)
	if errA != nil || errB != nil || errF != nil {
		return "", fmt.Errorf("invalid loop id")
	}
	if a >= b {
		return "", fmt.Errorf("loop_a_id must be lower than loop_b_id")
	}
	if first != a && first != b {
		return "", fmt.Errorf("first_shown_id must be one of the pair")
	}
	answer, ok := loopAnswers[input.Answer]
	if !ok {
		return "", fmt.Errorf("invalid answer %q", input.Answer)
	}
	device := input.Device
	if device != "phone" && device != "desktop" {
		return "", fmt.Errorf("device must be phone or desktop")
	}
	type note struct {
		target string
		loopID *int
		text   string
	}
	var notes []note
	for _, n := range input.Notes {
		text := strings.TrimSpace(n.Note)
		if text == "" {
			continue
		}
		target, ok := loopNoteTargets[n.Target]
		if !ok {
			return "", fmt.Errorf("invalid note target %q", n.Target)
		}
		var loopID *int
		switch target {
		case "a":
			loopID = &a
		case "b":
			loopID = &b
		}
		notes = append(notes, note{target, loopID, text})
	}
	now := time.Now()
	c := looprating.LoopComparison{
		LoopAID: a, LoopBID: b, FirstShownID: first, Answer: answer,
		SessionID: input.SessionID, Device: device, CreatedAt: now,
	}
	if input.Flips != nil {
		c.Flips = *input.Flips
	}
	if input.IsRepeat != nil {
		c.IsRepeat = *input.IsRepeat
	}
	if input.Question != nil && strings.TrimSpace(*input.Question) != "" {
		q := strings.TrimSpace(*input.Question)
		if len(q) > 64 {
			return "", fmt.Errorf("question id too long")
		}
		c.Question = &q
	}
	if input.DecisionMs != nil && *input.DecisionMs >= 0 {
		c.DecisionMs = input.DecisionMs
	}

	db, err := openLoopsDB()
	if err != nil {
		return "", err
	}
	var id int
	if err := db.InTx(ctx, func(ls looprating.Store) error {
		la, err := ls.Candidate(ctx, a)
		if err != nil {
			return err
		}
		lb, err := ls.Candidate(ctx, b)
		if err != nil {
			return err
		}
		if la == nil || lb == nil {
			return fmt.Errorf("loop not found")
		}
		c.SceneID, c.FileOshash, c.FileMD5 = la.SceneID, la.FileOshash, la.FileMD5
		c.SceneBID, c.FileBOshash, c.FileBMD5 = &lb.SceneID, lb.FileOshash, lb.FileMD5
		c.PairType = loopPairSameScene
		if la.SceneID != lb.SceneID {
			c.PairType = loopPairCrossScene
		}
		id, err = ls.AddComparison(ctx, c)
		if err != nil {
			return err
		}
		for _, n := range notes {
			if err := ls.AddNote(ctx, looprating.LoopNote{
				ComparisonID: id, Target: n.target, LoopID: n.loopID, Note: n.text, CreatedAt: now,
			}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return "", err
	}
	return strconv.Itoa(id), nil
}

func (r *mutationResolver) LoopModelRefit(ctx context.Context, sessionID *string) (ret *LoopModelReadout, err error) {
	db, err := openLoopsDB()
	if err != nil {
		return nil, err
	}
	if err := db.InTx(ctx, func(ls looprating.Store) error {
		cands, err := ls.Candidates(ctx)
		if err != nil {
			return err
		}
		comps, err := ls.Comparisons(ctx)
		if err != nil {
			return err
		}
		feats := map[int][]float64{}
		detector := map[int]float64{}
		sceneOf := map[int]int{}
		var all [][]float64
		for _, c := range cands {
			f := looprating.Features(c.Features)
			feats[c.ID] = f
			sceneOf[c.ID] = c.SceneID
			detector[c.ID] = f[0] // "final"
			if c.ClipPath != nil {
				all = append(all, f)
			}
		}
		mean, std := looprating.Scaling(all)
		var picks []looprating.Pick
		answers := make([]looprating.PairAnswer, 0, len(comps))
		for _, c := range comps {
			answers = append(answers, looprating.PairAnswer{Pair: [2]int{c.LoopAID, c.LoopBID}, Answer: c.Answer})
			// only A/B picks train the model; ties (can't tell, both good, both bad) are
			// kept for an absolute signal later. Skip picks whose loops are gone.
			if c.Answer != "a" && c.Answer != "b" || feats[c.LoopAID] == nil || feats[c.LoopBID] == nil {
				continue
			}
			picks = append(picks, looprating.Pick{
				A: feats[c.LoopAID], B: feats[c.LoopBID],
				SceneA: sceneOf[c.LoopAID], SceneB: sceneOf[c.LoopBID],
				AWon: c.Answer == "a", AFirst: c.FirstShownID == c.LoopAID,
				ADetector: detector[c.LoopAID], BDetector: detector[c.LoopBID],
			})
		}
		ev := looprating.Evaluate(picks, mean, std, answers)
		model, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		fit := looprating.LoopModelFit{
			SessionID: sessionID, Picks: len(picks), BaselineAccuracy: ev.Baseline,
			Model: string(model), CreatedAt: time.Now(),
		}
		if ev.Accuracy != nil {
			fit.Accuracy = *ev.Accuracy
		}
		if _, err := ls.AddModelFit(ctx, fit); err != nil {
			return err
		}
		ret, err = loopReadout(ctx, ls)
		return err
	}); err != nil {
		return nil, err
	}
	return ret, nil
}

func (r *mutationResolver) LoopCandidatesImport(ctx context.Context) (*LoopImportResult, error) {
	folder := loopsFolder()
	if folder == "" {
		return nil, fmt.Errorf("set the loops folder first (Settings > Interface > This library)")
	}
	results, err := looprating.ReadDetectorDir(folder)
	if err != nil {
		return nil, err
	}
	ret := &LoopImportResult{Unmatched: []string{}}
	// match each result to a scene through Stash's repository first, then write loops.sqlite
	matched := make([]*loopSceneFile, len(results))
	if err := r.withReadTxn(ctx, func(ctx context.Context) error {
		for i, res := range results {
			sf, err := r.matchLoopScene(ctx, res)
			if err != nil {
				return err
			}
			matched[i] = sf
		}
		return nil
	}); err != nil {
		return nil, err
	}
	db, err := openLoopsDB()
	if err != nil {
		return nil, err
	}
	scenes := map[int]bool{}
	if err := db.InTx(ctx, func(ls looprating.Store) error {
		for i, res := range results {
			sf := matched[i]
			if sf == nil {
				ret.Unmatched = append(ret.Unmatched, res.File)
				continue
			}
			versionID, err := loopDetectorVersionID(ctx, ls, res)
			if err != nil {
				return err
			}
			scenes[sf.SceneID] = true
			now := time.Now()
			for _, c := range res.Candidates {
				if err := ls.UpsertCandidate(ctx, looprating.LoopCandidate{
					SceneID: sf.SceneID, FileOshash: sf.Oshash, FileMD5: sf.MD5, DetectorVersionID: versionID,
					Source: res.Source(), Status: c.Status, RejectReason: c.RejectReason,
					Rank: c.Rank, WindowStart: c.WindowStart, WindowEnd: c.WindowEnd,
					StartSeconds: c.StartSeconds, EndSeconds: c.EndSeconds, ClipPath: c.ClipPath,
					Features: c.Features, CreatedAt: now,
				}); err != nil {
					return err
				}
				ret.Candidates++
				if c.ClipPath != nil {
					ret.WithClips++
				}
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	ret.Scenes = len(scenes)
	sort.Strings(ret.Unmatched)
	logger.Infof("loop rating: imported %d candidates (%d with clips) for %d scenes from %s; %d unmatched",
		ret.Candidates, ret.WithClips, ret.Scenes, folder, len(ret.Unmatched))
	return ret, nil
}

// loopDetectorVersionID is the detector version a result came from: registered from the
// result's own detector block, or the prototype's fixed version for out2 results.
func loopDetectorVersionID(ctx context.Context, ls looprating.Store, res looprating.DetectorResult) (*int, error) {
	if res.Detector == nil {
		v, err := ls.DetectorVersionByFingerprint(ctx, looprating.PrototypeDetectorFingerprint)
		if err != nil || v == nil {
			return nil, err
		}
		return &v.ID, nil
	}
	settings, err := json.Marshal(res.Detector.Settings)
	if err != nil {
		return nil, err
	}
	v, _, err := ls.RegisterDetectorVersion(ctx, looprating.DetectorVersion{
		Fingerprint: res.Detector.Fingerprint, Settings: string(settings),
		CodeVersion: nilIfEmpty(res.Detector.CodeVersion), CodeHash: nilIfEmpty(res.Detector.CodeHash),
		CreatedAt: time.Now(),
	})
	if err != nil {
		return nil, err
	}
	return &v.ID, nil
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (r *mutationResolver) LoopDetectorVersion(ctx context.Context, input LoopDetectorVersionInput) (*LoopDetectorVersion, error) {
	if strings.TrimSpace(input.Fingerprint) == "" {
		return nil, fmt.Errorf("fingerprint is required")
	}
	settings, err := json.Marshal(input.Settings)
	if err != nil {
		return nil, err
	}
	db, err := openLoopsDB()
	if err != nil {
		return nil, err
	}
	var ret *LoopDetectorVersion
	err = db.InTx(ctx, func(ls looprating.Store) error {
		v, isNew, err := ls.RegisterDetectorVersion(ctx, looprating.DetectorVersion{
			Fingerprint: input.Fingerprint, Settings: string(settings),
			CodeVersion: input.CodeVersion, CodeHash: input.CodeHash, Note: input.Note, CreatedAt: time.Now(),
		})
		if err != nil {
			return err
		}
		diff := []string{}
		if v.Diff != nil {
			_ = json.Unmarshal([]byte(*v.Diff), &diff)
		}
		ret = &LoopDetectorVersion{
			ID: strconv.Itoa(v.ID), Fingerprint: v.Fingerprint, CodeVersion: v.CodeVersion,
			IsNew: isNew, Diff: diff, Note: v.Note, CreatedAt: v.CreatedAt,
		}
		return nil
	})
	return ret, err
}

// loopSceneFile is the scene a detector result belongs to, and its file's fingerprints.
type loopSceneFile struct {
	SceneID int
	Oshash  *string
	MD5     *string
}

// matchLoopScene finds the scene a detector result belongs to, independent of scene ids
// (which differ between libraries): by a fingerprint in result.json, then by the source
// file's oshash if the file is reachable from here, then by its file name. Lookups go
// through Stash's repository (loops.sqlite can't join to Stash's tables). Nil unless
// exactly one scene matches.
func (r *mutationResolver) matchLoopScene(ctx context.Context, res looprating.DetectorResult) (*loopSceneFile, error) {
	fromFiles := func(files []models.File) (*loopSceneFile, error) {
		var found *loopSceneFile
		for _, f := range files {
			scenes, err := r.repository.Scene.FindByFileID(ctx, f.Base().ID)
			if err != nil {
				return nil, err
			}
			for _, sc := range scenes {
				if found != nil && found.SceneID != sc.ID {
					return nil, nil // ambiguous
				}
				fps := f.Base().Fingerprints
				sf := &loopSceneFile{SceneID: sc.ID}
				if v := fps.GetString(models.FingerprintTypeOshash); v != "" {
					sf.Oshash = &v
				}
				if v := fps.GetString(models.FingerprintTypeMD5); v != "" {
					sf.MD5 = &v
				}
				found = sf
			}
		}
		return found, nil
	}
	try := func(fpType, fp string) (*loopSceneFile, error) {
		if fp == "" {
			return nil, nil
		}
		files, err := r.repository.File.FindByFingerprint(ctx, models.Fingerprint{Type: fpType, Fingerprint: fp})
		if err != nil {
			return nil, err
		}
		return fromFiles(files)
	}
	if sf, err := try(models.FingerprintTypeOshash, res.Oshash); sf != nil || err != nil {
		return sf, err
	}
	if sf, err := try(models.FingerprintTypeMD5, res.MD5); sf != nil || err != nil {
		return sf, err
	}
	if _, err := os.Stat(res.SourcePath); err == nil {
		if h, err := oshash.FromFilePath(res.SourcePath); err == nil {
			if sf, err := try(models.FingerprintTypeOshash, h); sf != nil || err != nil {
				return sf, err
			}
		}
	}
	// by file name, in any folder: a LIKE pattern, so check the name exactly after
	base := res.SourceBasename()
	files, err := r.repository.File.FindAllByPath(ctx, filepath.Join("%", base), true)
	if err != nil {
		return nil, err
	}
	var exact []models.File
	for _, f := range files {
		if f.Base().Basename == base {
			exact = append(exact, f)
		}
	}
	return fromFiles(exact)
}

// LoopRatingImportData merges a copy of another loops.sqlite into this one
// (looprating.ImportData), matching its scenes to this library's by fingerprint.
func (r *mutationResolver) LoopRatingImportData(ctx context.Context, path string) (*LoopDataImportResult, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("loops.sqlite copy: %w", err)
	}
	files, err := looprating.ReadSceneFiles(ctx, path)
	if err != nil {
		return nil, err
	}
	sceneMap := map[int]int{}
	if err := r.withReadTxn(ctx, func(ctx context.Context) error {
		for srcID, fp := range files {
			res := looprating.DetectorResult{}
			if fp[0] != nil {
				res.Oshash = *fp[0]
			}
			if fp[1] != nil {
				res.MD5 = *fp[1]
			}
			sf, err := r.matchLoopScene(ctx, res)
			if err != nil {
				return err
			}
			if sf != nil {
				sceneMap[srcID] = sf.SceneID
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	db, err := openLoopsDB()
	if err != nil {
		return nil, err
	}
	var out *looprating.DataImportResult
	if err := db.InTx(ctx, func(ls looprating.Store) error {
		var err error
		out, err = looprating.ImportData(ctx, ls, path, sceneMap)
		return err
	}); err != nil {
		return nil, err
	}
	ret := &LoopDataImportResult{
		DetectorVersions: out.DetectorVersions, Candidates: out.Candidates, Picks: out.Comparisons,
		PicksAlreadyPresent: out.AlreadyPresent, Notes: out.Notes, Fits: out.Fits, Batches: out.Batches,
		SkippedRows: out.SkippedRows, UnmatchedSceneIds: []string{},
	}
	for _, id := range out.UnmatchedScenes {
		ret.UnmatchedSceneIds = append(ret.UnmatchedSceneIds, strconv.Itoa(id))
	}
	return ret, nil
}
