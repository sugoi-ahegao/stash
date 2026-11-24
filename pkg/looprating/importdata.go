package looprating

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jmoiron/sqlx"
)

// DataImportResult counts what ImportData merged.
type DataImportResult struct {
	DetectorVersions int
	Candidates       int // matched to a scene here (new or updated)
	Comparisons      int // new picks
	AlreadyPresent   int // picks that were already here
	Notes            int
	Fits             int
	Batches          int
	UnmatchedScenes  []int // scene ids in the source with no scene here (their rows were skipped)
	SkippedRows      int   // rows left out because a scene or loop didn't map
}

// ReadSceneFiles lists a source file's scenes with their fingerprints, so the caller can
// find the same scenes here: scene id -> (oshash, md5), from candidates and picks.
func ReadSceneFiles(ctx context.Context, srcPath string) (map[int][2]*string, error) {
	src, err := openReadOnly(srcPath)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	var rows []struct {
		SceneID int     `db:"scene_id"`
		Oshash  *string `db:"file_oshash"`
		MD5     *string `db:"file_md5"`
	}
	if err := src.SelectContext(ctx, &rows, `SELECT scene_id, file_oshash, file_md5 FROM loop_candidates
		WHERE file_oshash IS NOT NULL OR file_md5 IS NOT NULL ORDER BY id`); err != nil {
		return nil, err
	}
	ret := map[int][2]*string{}
	for _, r := range rows {
		if _, ok := ret[r.SceneID]; !ok {
			ret[r.SceneID] = [2]*string{r.Oshash, r.MD5}
		}
	}
	return ret, nil
}

func openReadOnly(path string) (*sqlx.DB, error) {
	return sqlx.Open("sqlite3", "file:"+path+"?mode=ro&_busy_timeout=5000")
}

// ImportData merges another loops.sqlite (a copy of the dev one, outside Stash's folder)
// into this one: detector versions, candidates, picks, notes, fits and batches. sceneMap
// maps the source's scene ids to this library's (by fingerprint); rows of unmapped scenes
// are skipped and counted. It is safe to run twice: picks already here are recognised
// (same time, loops and session) and not duplicated.
func ImportData(ctx context.Context, dst Store, srcPath string, sceneMap map[int]int) (*DataImportResult, error) {
	sx, err := openReadOnly(srcPath)
	if err != nil {
		return nil, err
	}
	defer sx.Close()
	var ver int
	if err := sx.GetContext(ctx, &ver, "PRAGMA user_version"); err != nil {
		return nil, fmt.Errorf("%s: %w", srcPath, err)
	}
	if ver < 5 {
		return nil, fmt.Errorf("%s is loops.sqlite schema %d: open it with a current build first", srcPath, ver)
	}
	src := Store{q: sx}
	res := &DataImportResult{}

	// detector versions, by fingerprint
	var versions []DetectorVersion
	if err := sx.SelectContext(ctx, &versions, "SELECT * FROM detector_versions ORDER BY id"); err != nil {
		return nil, err
	}
	verMap := map[int]int{}
	for _, v := range versions {
		have, err := dst.DetectorVersionByFingerprint(ctx, v.Fingerprint)
		if err != nil {
			return nil, err
		}
		if have == nil {
			if _, err := dst.q.ExecContext(ctx, `INSERT INTO detector_versions
				(fingerprint, name, settings, code_version, code_hash, diff, note, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				v.Fingerprint, v.Name, v.Settings, v.CodeVersion, v.CodeHash, v.Diff, v.Note, sqliteTime(v.CreatedAt)); err != nil {
				return nil, err
			}
			res.DetectorVersions++
			if have, err = dst.DetectorVersionByFingerprint(ctx, v.Fingerprint); err != nil {
				return nil, err
			}
		}
		verMap[v.ID] = have.ID
	}

	// candidates, keyed (scene, source, window start)
	cands, err := src.Candidates(ctx)
	if err != nil {
		return nil, err
	}
	unmatched := map[int]bool{}
	candMap := map[int]int{}
	for _, c := range cands {
		scene, ok := sceneMap[c.SceneID]
		if !ok {
			unmatched[c.SceneID] = true
			res.SkippedRows++
			continue
		}
		old := c.ID
		c.SceneID = scene
		if c.DetectorVersionID != nil {
			if n, ok := verMap[*c.DetectorVersionID]; ok {
				c.DetectorVersionID = &n
			}
		}
		if err := dst.UpsertCandidate(ctx, c); err != nil {
			return nil, err
		}
		var id int
		if err := dst.q.GetContext(ctx, &id, "SELECT id FROM loop_candidates WHERE scene_id = ? AND source = ? AND window_start = ?",
			scene, c.Source, c.WindowStart); err != nil {
			return nil, err
		}
		candMap[old] = id
		res.Candidates++
	}

	// picks, oldest first
	comps, err := src.Comparisons(ctx)
	if err != nil {
		return nil, err
	}
	compMap := map[int]int{}
	for _, c := range comps {
		scene, ok1 := sceneMap[c.SceneID]
		a, ok2 := candMap[c.LoopAID]
		b, ok3 := candMap[c.LoopBID]
		first, ok4 := candMap[c.FirstShownID]
		if !ok1 || !ok2 || !ok3 || !ok4 {
			res.SkippedRows++
			continue
		}
		c.SceneID = scene
		if c.SceneBID != nil {
			if sb, ok := sceneMap[*c.SceneBID]; ok {
				c.SceneBID = &sb
			}
		}
		c.FirstShownID = first
		if a > b { // keep loop_a < loop_b: swap the sides and the answer with them
			a, b = b, a
			c.FileOshash, c.FileBOshash = c.FileBOshash, c.FileOshash
			c.FileMD5, c.FileBMD5 = c.FileBMD5, c.FileMD5
			c.ASeenBefore, c.BSeenBefore = c.BSeenBefore, c.ASeenBefore
			switch c.Answer {
			case "a":
				c.Answer = "b"
			case "b":
				c.Answer = "a"
			}
			if c.SceneBID != nil {
				sa := c.SceneID
				c.SceneID, c.SceneBID = *c.SceneBID, &sa
			}
		}
		c.LoopAID, c.LoopBID = a, b
		var existing int
		err := dst.q.GetContext(ctx, &existing, `SELECT COUNT(*) FROM loop_comparisons
			WHERE created_at = ? AND loop_a_id = ? AND loop_b_id = ? AND session_id = ?`,
			sqliteTime(c.CreatedAt), a, b, c.SessionID)
		if err != nil {
			return nil, err
		}
		oldID := c.ID
		if existing > 0 {
			var id int
			if err := dst.q.GetContext(ctx, &id, `SELECT id FROM loop_comparisons
				WHERE created_at = ? AND loop_a_id = ? AND loop_b_id = ? AND session_id = ? LIMIT 1`,
				sqliteTime(c.CreatedAt), a, b, c.SessionID); err != nil {
				return nil, err
			}
			compMap[oldID] = id
			res.AlreadyPresent++
			continue
		}
		r, err := dst.q.ExecContext(ctx, `INSERT INTO loop_comparisons
			(scene_id, file_oshash, file_md5, pair_type, scene_b_id, file_b_oshash, file_b_md5,
			 loop_a_id, loop_b_id, first_shown_id, answer, note, flips, is_repeat, session_id,
			 device, question, decision_ms, created_at, a_seen_before, b_seen_before)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			c.SceneID, c.FileOshash, c.FileMD5, c.PairType, c.SceneBID, c.FileBOshash, c.FileBMD5, a, b, c.FirstShownID,
			c.Answer, c.Note, c.Flips, c.IsRepeat, c.SessionID, c.Device, c.Question, c.DecisionMs,
			sqliteTime(c.CreatedAt), c.ASeenBefore, c.BSeenBefore)
		if err != nil {
			return nil, err
		}
		id, _ := r.LastInsertId()
		compMap[oldID] = int(id)
		res.Comparisons++
	}

	// notes on the picks that came across
	var notes []LoopNote
	if err := sx.SelectContext(ctx, &notes, "SELECT * FROM loop_notes ORDER BY id"); err != nil {
		return nil, err
	}
	for _, n := range notes {
		cid, ok := compMap[n.ComparisonID]
		if !ok {
			res.SkippedRows++
			continue
		}
		var have int
		if err := dst.q.GetContext(ctx, &have, "SELECT COUNT(*) FROM loop_notes WHERE comparison_id = ? AND target = ? AND note = ?",
			cid, n.Target, n.Note); err != nil {
			return nil, err
		}
		if have > 0 {
			continue
		}
		var loop *int
		if n.LoopID != nil {
			if l, ok := candMap[*n.LoopID]; ok {
				loop = &l
			}
		}
		if _, err := dst.q.ExecContext(ctx, `INSERT INTO loop_notes (comparison_id, target, loop_id, note, created_at)
			VALUES (?, ?, ?, ?, ?)`, cid, n.Target, loop, n.Note, sqliteTime(n.CreatedAt)); err != nil {
			return nil, err
		}
		res.Notes++
	}

	// model fits, with their scene ids remapped
	fits, err := func() ([]LoopModelFit, error) {
		var f []LoopModelFit
		return f, sx.SelectContext(ctx, &f, "SELECT * FROM loop_model_fits ORDER BY id")
	}()
	if err != nil {
		return nil, err
	}
	for _, f := range fits {
		var have int
		if err := dst.q.GetContext(ctx, &have, "SELECT COUNT(*) FROM loop_model_fits WHERE created_at = ? AND picks = ?",
			sqliteTime(f.CreatedAt), f.Picks); err != nil {
			return nil, err
		}
		if have > 0 {
			continue
		}
		var m map[string]json.RawMessage
		if err := json.Unmarshal([]byte(f.Model), &m); err == nil {
			var scenes []int
			var terms []float64
			_ = json.Unmarshal(m["scenes"], &scenes)
			_ = json.Unmarshal(m["scene_terms"], &terms)
			var ns []int
			var nt []float64
			for i, s := range scenes {
				if d, ok := sceneMap[s]; ok && i < len(terms) {
					ns, nt = append(ns, d), append(nt, terms[i])
				}
			}
			m["scenes"] = json.RawMessage(jsonText(ns))
			m["scene_terms"] = json.RawMessage(jsonText(nt))
			if b, err := json.Marshal(m); err == nil {
				f.Model = string(b)
			}
		}
		if _, err := dst.AddModelFit(ctx, f); err != nil {
			return nil, err
		}
		res.Fits++
	}

	// batches: drop this side's empty placeholder (schema 4 creates batch 1 with no scenes),
	// then append the source's, in order, unless a batch with the same opening time exists
	if _, err := dst.q.ExecContext(ctx, `DELETE FROM loop_batches WHERE id NOT IN (SELECT batch_id FROM loop_batch_scenes)`); err != nil {
		return nil, err
	}
	var batchRows []struct {
		ID       int    `db:"id"`
		OpenedAt string `db:"opened_at"`
	}
	if err := sx.SelectContext(ctx, &batchRows, "SELECT id, opened_at FROM loop_batches ORDER BY id"); err != nil {
		return nil, err
	}
	sbatches, err := src.Batches(ctx)
	if err != nil {
		return nil, err
	}
	for i, br := range batchRows {
		var have int
		if err := dst.q.GetContext(ctx, &have, "SELECT COUNT(*) FROM loop_batches WHERE opened_at = ?", br.OpenedAt); err != nil {
			return nil, err
		}
		if have > 0 {
			continue
		}
		nb := NewBatch{}
		for _, s := range sbatches[i].Scenes {
			if d, ok := sceneMap[s]; ok {
				nb.Scenes = append(nb.Scenes, d)
				if sbatches[i].Returns[s] {
					nb.Returns = append(nb.Returns, d)
				}
			}
		}
		for id := range sbatches[i].Clips {
			if d, ok := candMap[id]; ok {
				nb.Clips = append(nb.Clips, d)
			}
		}
		if len(nb.Scenes) == 0 {
			continue
		}
		r, err := dst.q.ExecContext(ctx, "INSERT INTO loop_batches (opened_at) VALUES (?)", br.OpenedAt)
		if err != nil {
			return nil, err
		}
		bid, _ := r.LastInsertId()
		ret := map[int]bool{}
		for _, s := range nb.Returns {
			ret[s] = true
		}
		for _, s := range nb.Scenes {
			if _, err := dst.q.ExecContext(ctx, "INSERT OR IGNORE INTO loop_batch_scenes (batch_id, scene_id, is_return) VALUES (?, ?, ?)", bid, s, ret[s]); err != nil {
				return nil, err
			}
		}
		for _, c := range nb.Clips {
			if _, err := dst.q.ExecContext(ctx, "INSERT OR IGNORE INTO loop_batch_clips (batch_id, candidate_id) VALUES (?, ?)", bid, c); err != nil {
				return nil, err
			}
		}
		res.Batches++
	}
	for s := range unmatched {
		res.UnmatchedScenes = append(res.UnmatchedScenes, s)
	}
	return res, nil
}
