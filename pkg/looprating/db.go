package looprating

// loops.sqlite: loop rating's own database, a file next to Stash's database. It is kept
// out of Stash's schema on purpose (docs/decisions/0009-loop-rating-storage.md): no
// migration touches Stash's DB, so the experiment is one file that is easy to delete,
// back up or ship. Scenes are referenced by Stash's scene id plus the source file's
// oshash / md5; lookups into Stash go through its repository, not SQL joins.
// Nothing here counts as a view or a play.

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3" // registers the "sqlite3" driver
)

// FileName is the database file, created next to Stash's database.
const FileName = "loops.sqlite"

//go:embed schema/*.sql
var schemaFS embed.FS

type queryer interface {
	sqlx.ExecerContext
	SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
	GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
}

// DB is an open loops.sqlite.
type DB struct {
	db *sqlx.DB
}

// Store reads and writes the loop tables, on the database or inside a transaction.
type Store struct {
	q queryer
}

// Open opens (creating if needed) loops.sqlite in dir and brings its schema up to date.
func Open(dir string) (*DB, error) {
	path := filepath.Join(dir, FileName)
	x, err := sqlx.Open("sqlite3", "file:"+path+"?_busy_timeout=5000&_journal_mode=WAL")
	if err != nil {
		return nil, err
	}
	x.SetMaxOpenConns(1) // SQLite: one writer; keeps transactions simple
	d := &DB{db: x}
	if err := d.migrate(); err != nil {
		_ = x.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return d, nil
}

// migrate runs schema/<n>.sql for every n above the file's user_version, in order, each
// in a transaction that also bumps user_version. Steps are forward-only: add a new
// numbered file, never edit one that has run.
func (d *DB) migrate() error {
	var version int
	if err := d.db.Get(&version, "PRAGMA user_version"); err != nil {
		return err
	}
	entries, err := schemaFS.ReadDir("schema")
	if err != nil {
		return err
	}
	var steps []int
	for _, e := range entries {
		n, err := strconv.Atoi(strings.TrimSuffix(e.Name(), ".sql"))
		if err != nil {
			return fmt.Errorf("schema file %s: not <n>.sql", e.Name())
		}
		steps = append(steps, n)
	}
	sort.Ints(steps)
	if len(steps) > 0 && version > steps[len(steps)-1] {
		return fmt.Errorf("schema version %d is newer than this build (%d)", version, steps[len(steps)-1])
	}
	for _, n := range steps {
		if n <= version {
			continue
		}
		stmt, err := schemaFS.ReadFile(fmt.Sprintf("schema/%d.sql", n))
		if err != nil {
			return err
		}
		tx, err := d.db.Beginx()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(string(stmt)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("schema step %d: %w", n, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", n)); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the database.
func (d *DB) Close() error { return d.db.Close() }

// Store works directly on the database (each statement on its own).
func (d *DB) Store() Store { return Store{q: d.db} }

// InTx runs fn in one transaction, committing if it returns nil.
func (d *DB) InTx(ctx context.Context, fn func(s Store) error) error {
	tx, err := d.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(Store{q: tx}); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

type LoopCandidate struct {
	ID           int       `db:"id"`
	SceneID      int       `db:"scene_id"`
	FileOshash   *string   `db:"file_oshash"`
	FileMD5      *string   `db:"file_md5"`
	Source       string    `db:"source"`
	Status       string    `db:"status"`
	RejectReason *string   `db:"reject_reason"`
	Rank         *int      `db:"rank"`
	WindowStart  float64   `db:"window_start"`
	WindowEnd    float64   `db:"window_end"`
	StartSeconds *float64  `db:"start_seconds"`
	EndSeconds   *float64  `db:"end_seconds"`
	ClipPath     *string   `db:"clip_path"`
	Features     string    `db:"features"`
	CreatedAt    time.Time `db:"created_at"`
	// the detector version that measured and chose this candidate (detector_versions)
	DetectorVersionID *int `db:"detector_version_id"`
}

// LoopComparison is one pick. The table is append-only: never update or dedupe rows.
type LoopComparison struct {
	ID           int       `db:"id"`
	SceneID      int       `db:"scene_id"`
	FileOshash   *string   `db:"file_oshash"`
	FileMD5      *string   `db:"file_md5"`
	PairType     string    `db:"pair_type"`   // same_scene or cross_scene
	Question     *string   `db:"question"`    // the question's version id; nil before there was one
	DecisionMs   *int      `db:"decision_ms"` // time to answer, visible time only; nil if not recorded
	SceneBID     *int      `db:"scene_b_id"`
	FileBOshash  *string   `db:"file_b_oshash"`
	FileBMD5     *string   `db:"file_b_md5"`
	LoopAID      int       `db:"loop_a_id"`
	LoopBID      int       `db:"loop_b_id"`
	FirstShownID int       `db:"first_shown_id"`
	Answer       string    `db:"answer"`
	Note         *string   `db:"note"`
	Flips        int       `db:"flips"`
	IsRepeat     bool      `db:"is_repeat"`
	SessionID    string    `db:"session_id"`
	Device       string    `db:"device"`
	CreatedAt    time.Time `db:"created_at"`
	// how many earlier picks had shown each clip when this pick was made (exposure);
	// nil only if the column wasn't filled
	ASeenBefore *int `db:"a_seen_before"`
	BSeenBefore *int `db:"b_seen_before"`
}

type LoopModelFit struct {
	ID               int       `db:"id"`
	SessionID        *string   `db:"session_id"`
	Picks            int       `db:"picks"`
	Accuracy         float64   `db:"accuracy"`
	BaselineAccuracy *float64  `db:"baseline_accuracy"`
	Model            string    `db:"model"`
	CreatedAt        time.Time `db:"created_at"`
}

// UpsertCandidate inserts a candidate, or updates the one with the same scene, source
// and window start (so re-importing a folder is safe and keeps ids, and the picks on them).
func (s Store) UpsertCandidate(ctx context.Context, c LoopCandidate) error {
	_, err := s.q.ExecContext(ctx, `INSERT INTO loop_candidates
		(scene_id, file_oshash, file_md5, source, status, reject_reason, rank, window_start,
		 window_end, start_seconds, end_seconds, clip_path, features, created_at, detector_version_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (scene_id, source, window_start) DO UPDATE SET
		 file_oshash = excluded.file_oshash, file_md5 = excluded.file_md5,
		 detector_version_id = excluded.detector_version_id, status = excluded.status, reject_reason = excluded.reject_reason, rank = excluded.rank,
		 window_end = excluded.window_end, start_seconds = excluded.start_seconds,
		 end_seconds = excluded.end_seconds, clip_path = excluded.clip_path,
		 features = excluded.features`,
		c.SceneID, c.FileOshash, c.FileMD5, c.Source, c.Status, c.RejectReason, c.Rank, c.WindowStart, c.WindowEnd,
		c.StartSeconds, c.EndSeconds, c.ClipPath, c.Features, sqliteTime(c.CreatedAt), c.DetectorVersionID)
	return err
}

// Candidates lists every candidate, ordered by scene and window.
func (s Store) Candidates(ctx context.Context) ([]LoopCandidate, error) {
	var ret []LoopCandidate
	err := s.q.SelectContext(ctx, &ret, "SELECT * FROM loop_candidates ORDER BY scene_id, window_start")
	return ret, err
}

// Candidate returns one candidate, or nil.
func (s Store) Candidate(ctx context.Context, id int) (*LoopCandidate, error) {
	var ret LoopCandidate
	err := s.q.GetContext(ctx, &ret, "SELECT * FROM loop_candidates WHERE id = ?", id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ret, nil
}

// AddComparison appends a pick. There is deliberately no update or delete.
func (s Store) AddComparison(ctx context.Context, c LoopComparison) (int, error) {
	if c.LoopAID >= c.LoopBID {
		return 0, fmt.Errorf("loop_a_id must be lower than loop_b_id")
	}
	if c.PairType == "" {
		c.PairType = "same_scene"
	}
	res, err := s.q.ExecContext(ctx, `INSERT INTO loop_comparisons
		(scene_id, file_oshash, file_md5, pair_type, scene_b_id, file_b_oshash, file_b_md5,
		 loop_a_id, loop_b_id, first_shown_id, answer, note, flips, is_repeat, session_id,
		 device, question, decision_ms, created_at, a_seen_before, b_seen_before)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,
		 (SELECT COUNT(*) FROM loop_comparisons WHERE loop_a_id = ? OR loop_b_id = ?),
		 (SELECT COUNT(*) FROM loop_comparisons WHERE loop_a_id = ? OR loop_b_id = ?))`,
		c.SceneID, c.FileOshash, c.FileMD5, c.PairType, c.SceneBID, c.FileBOshash, c.FileBMD5, c.LoopAID, c.LoopBID, c.FirstShownID, c.Answer, c.Note, c.Flips, c.IsRepeat,
		c.SessionID, c.Device, c.Question, c.DecisionMs, sqliteTime(c.CreatedAt),
		c.LoopAID, c.LoopAID, c.LoopBID, c.LoopBID)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

// Comparisons lists every pick, oldest first.
func (s Store) Comparisons(ctx context.Context) ([]LoopComparison, error) {
	var ret []LoopComparison
	err := s.q.SelectContext(ctx, &ret, "SELECT * FROM loop_comparisons ORDER BY id")
	return ret, err
}

// LoopNote is a note on a pick, aimed at one clip (target a / b) or the pair.
type LoopNote struct {
	ID           int       `db:"id"`
	ComparisonID int       `db:"comparison_id"`
	Target       string    `db:"target"`
	LoopID       *int      `db:"loop_id"`
	Note         string    `db:"note"`
	CreatedAt    time.Time `db:"created_at"`
}

// AddNote appends a note. Like picks, notes are never updated or deleted.
func (s Store) AddNote(ctx context.Context, n LoopNote) error {
	_, err := s.q.ExecContext(ctx, `INSERT INTO loop_notes
		(comparison_id, target, loop_id, note, created_at) VALUES (?, ?, ?, ?, ?)`,
		n.ComparisonID, n.Target, n.LoopID, n.Note, sqliteTime(n.CreatedAt))
	return err
}

func (s Store) AddModelFit(ctx context.Context, f LoopModelFit) (int, error) {
	res, err := s.q.ExecContext(ctx, `INSERT INTO loop_model_fits
		(session_id, picks, accuracy, baseline_accuracy, model, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		f.SessionID, f.Picks, f.Accuracy, f.BaselineAccuracy, f.Model, sqliteTime(f.CreatedAt))
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

// LatestModelFits returns up to n fits, newest first.
func (s Store) LatestModelFits(ctx context.Context, n int) ([]LoopModelFit, error) {
	var ret []LoopModelFit
	err := s.q.SelectContext(ctx, &ret, "SELECT * FROM loop_model_fits ORDER BY id DESC LIMIT ?", n)
	return ret, err
}

// sqliteTime writes times as RFC 3339, like Stash's tables, with sub-second precision
// so picks made in quick succession keep their order.
func sqliteTime(t time.Time) string {
	return t.Format(time.RFC3339Nano)
}

// DetectorVersion is one version of the loop detector: its code and full settings.
type DetectorVersion struct {
	ID          int       `db:"id"`
	Fingerprint string    `db:"fingerprint"`
	Name        *string   `db:"name"`
	Settings    string    `db:"settings"`
	CodeVersion *string   `db:"code_version"`
	CodeHash    *string   `db:"code_hash"`
	Diff        *string   `db:"diff"`
	Note        *string   `db:"note"`
	CreatedAt   time.Time `db:"created_at"`
}

// PrototypeDetectorFingerprint labels the prototype's out2 loops (schema/3.sql).
const PrototypeDetectorFingerprint = "v2-prototype"

// DetectorVersionByFingerprint returns the version with this fingerprint, or nil.
func (s Store) DetectorVersionByFingerprint(ctx context.Context, fp string) (*DetectorVersion, error) {
	var ret DetectorVersion
	err := s.q.GetContext(ctx, &ret, "SELECT * FROM detector_versions WHERE fingerprint = ?", fp)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ret, nil
}

// RegisterDetectorVersion returns the version with v's fingerprint, inserting it first if
// it is new, with the settings diff against the latest version. isNew says which.
func (s Store) RegisterDetectorVersion(ctx context.Context, v DetectorVersion) (ret *DetectorVersion, isNew bool, err error) {
	if ret, err = s.DetectorVersionByFingerprint(ctx, v.Fingerprint); err != nil || ret != nil {
		return ret, false, err
	}
	var prev []DetectorVersion
	if err := s.q.SelectContext(ctx, &prev, "SELECT * FROM detector_versions ORDER BY id DESC LIMIT 1"); err != nil {
		return nil, false, err
	}
	var lines []string
	if len(prev) == 1 {
		lines = SettingsDiff(prev[0].Settings, v.Settings)
		if prev[0].CodeHash != nil && v.CodeHash != nil && *prev[0].CodeHash != *v.CodeHash {
			lines = append(lines, "code changed")
		}
	} else {
		lines = []string{"first version"}
	}
	diff, err := json.Marshal(lines)
	if err != nil {
		return nil, false, err
	}
	d := string(diff)
	v.Diff = &d
	if _, err := s.q.ExecContext(ctx, `INSERT INTO detector_versions
		(fingerprint, name, settings, code_version, code_hash, diff, note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		v.Fingerprint, v.Name, v.Settings, v.CodeVersion, v.CodeHash, v.Diff, v.Note, sqliteTime(v.CreatedAt)); err != nil {
		return nil, false, err
	}
	ret, err = s.DetectorVersionByFingerprint(ctx, v.Fingerprint)
	return ret, true, err
}

// jsonText renders a value that came out of json.Unmarshal, which always marshals.
func jsonText(v any) string {
	b, err := json.Marshal(v) //nolint:errchkjson // values decoded from JSON
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// SettingsDiff lists the settings that differ between two settings JSON objects, as
// "KEY: old -> new" lines, sorted by key.
func SettingsDiff(oldJSON, newJSON string) []string {
	var a, b map[string]any
	_ = json.Unmarshal([]byte(oldJSON), &a)
	_ = json.Unmarshal([]byte(newJSON), &b)
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	var names []string
	for k := range keys {
		names = append(names, k)
	}
	sort.Strings(names)
	ret := []string{}
	for _, k := range names {
		ov, oOK := a[k]
		nv, nOK := b[k]
		oj, nj := jsonText(ov), jsonText(nv)
		switch {
		case !oOK:
			ret = append(ret, fmt.Sprintf("%s: added %s", k, nj))
		case !nOK:
			ret = append(ret, fmt.Sprintf("%s: removed (was %s)", k, oj))
		case string(oj) != string(nj):
			ret = append(ret, fmt.Sprintf("%s: %s -> %s", k, oj, nj))
		}
	}
	return ret
}
