package falcon

// falcon.sqlite: Falcon's own database, a file next to Stash's. Like loops.sqlite
// (docs/decisions/0009-loop-rating-storage.md) it stays out of Stash's schema, so
// Falcon is one file to back up or delete, and no migration touches Stash's DB.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/jmoiron/sqlx"
	_ "github.com/mattn/go-sqlite3" // registers the "sqlite3" driver
)

// FileName is the database file, created next to Stash's database.
const FileName = "falcon.sqlite"

// Each step runs once, in order; the database records how many have run in
// user_version. Add steps, never edit one that has shipped.
var schema = []string{
	`CREATE TABLE settings (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		value TEXT NOT NULL
	);
	CREATE TABLE copies (
		hash TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		destination TEXT NOT NULL,
		remote_path TEXT NOT NULL,
		staging_path TEXT NOT NULL,
		final_path TEXT NOT NULL,
		status TEXT NOT NULL,
		bytes_done INTEGER NOT NULL DEFAULT 0,
		bytes_total INTEGER NOT NULL DEFAULT 0,
		error TEXT NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL,
		updated_at DATETIME NOT NULL
	);`,
	`CREATE TABLE plans (
		hash TEXT PRIMARY KEY,
		name TEXT NOT NULL,
		destination TEXT NOT NULL,
		note TEXT NOT NULL DEFAULT '',
		created_at DATETIME NOT NULL
	);`,
	`ALTER TABLE copies ADD COLUMN verified INTEGER NOT NULL DEFAULT 0;
	CREATE TABLE file_hashes (
		hash TEXT NOT NULL,
		rel_path TEXT NOT NULL,
		size INTEGER NOT NULL,
		sha256 TEXT NOT NULL,
		verified_at DATETIME NOT NULL,
		PRIMARY KEY (hash, rel_path)
	);`,
	`CREATE TABLE video_checks (
		hash TEXT NOT NULL,
		rel_path TEXT NOT NULL,
		mode TEXT NOT NULL,
		status TEXT NOT NULL,
		errors INTEGER NOT NULL,
		lines TEXT NOT NULL,
		decoded REAL NOT NULL,
		expected REAL NOT NULL,
		seconds REAL NOT NULL,
		checked_at DATETIME NOT NULL,
		PRIMARY KEY (hash, rel_path)
	);`,
	`ALTER TABLE plans ADD COLUMN source TEXT NOT NULL DEFAULT 'picked';`,
	`ALTER TABLE copies ADD COLUMN video_check TEXT NOT NULL DEFAULT '';`,
	`CREATE TABLE match_tuning (
		id INTEGER PRIMARY KEY CHECK (id = 1),
		value TEXT NOT NULL
	);`,
	`CREATE TABLE match_cases (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		query TEXT NOT NULL,
		scene_id INTEGER NOT NULL,
		source TEXT NOT NULL,
		shape TEXT NOT NULL DEFAULT '',
		exclude TEXT NOT NULL DEFAULT '[]',
		created_at DATETIME NOT NULL
	);
	CREATE UNIQUE INDEX match_cases_mine ON match_cases (source, query) WHERE source = 'mine';`,
}

// Copy statuses.
const (
	StatusQueued  = "queued"
	StatusCopying = "copying"
	// StatusVerifying: comparing the staged files with the Pi's (size, SHA-256).
	StatusVerifying = "verifying"
	// StatusVerifyFailed: a staged file isn't the Pi's; Error names it. The bad
	// file was deleted, so a resume copies it again.
	StatusVerifyFailed = "verify_failed"
	// StatusChecking: ffmpeg decoding the staged videos (Settings.VideoCheck).
	StatusChecking = "checking"
	// StatusCheckFailed: a video didn't decode cleanly; Error says which and
	// how. It stays in staging until Move anyway or Delete staged copy.
	StatusCheckFailed = "check_failed"
	StatusPaused      = "paused"
	StatusFailed      = "failed"
	StatusDone        = "done"
)

// Copy is one torrent's copy to this PC.
type Copy struct {
	Hash        string `json:"hash" db:"hash"`
	Name        string `json:"name" db:"name"`
	Destination string `json:"destination" db:"destination"`
	RemotePath  string `json:"-" db:"remote_path"`
	StagingPath string `json:"-" db:"staging_path"`
	FinalPath   string `json:"finalPath" db:"final_path"`
	Status      string `json:"status" db:"status"`
	BytesDone   int64  `json:"bytesDone" db:"bytes_done"`
	BytesTotal  int64  `json:"bytesTotal" db:"bytes_total"`
	Error       string `json:"error" db:"error"`
	// Verified: every file's size and SHA-256 matched the Pi's.
	Verified bool `json:"verified" db:"verified"`
	// VideoCheck is the video check's outcome once it has run or been skipped:
	// "3 videos ok", "skipped: no videos", "off"; "" before then.
	VideoCheck string `json:"videoCheck" db:"video_check"`
	// PhaseProgress is how far verifying or checking has got, 0 to 1, while a
	// job runs.
	PhaseProgress float64 `json:"phaseProgress" db:"-"`
	// While queued or running (not stored): running or waiting, the place in
	// the queue (1 is next), and bytes a second while copying.
	Active    bool      `json:"active" db:"-"`
	Position  int       `json:"position" db:"-"`
	Speed     float64   `json:"speed" db:"-"`
	CreatedAt time.Time `json:"-" db:"created_at"`
	UpdatedAt time.Time `json:"updatedAt" db:"updated_at"`
}

// Plan sources: picked by Pranav, the default destination (plans.go), or "No
// copy" picked while a default is set, which keeps the default off that torrent.
const (
	PlanPicked  = "picked"
	PlanDefault = "default"
	PlanNone    = "none"
)

// Plan is where a torrent will be copied when it finishes. Destination is ""
// once Falcon cleared the plan (its destination was removed), with Note saying
// why, so the page can show it, and for a PlanNone plan.
type Plan struct {
	Hash        string    `json:"-" db:"hash"`
	Name        string    `json:"-" db:"name"`
	Destination string    `json:"destination" db:"destination"`
	Note        string    `json:"note" db:"note"`
	Source      string    `json:"source" db:"source"`
	CreatedAt   time.Time `json:"-" db:"created_at"`
}

// Store is an open falcon.sqlite.
type Store struct {
	db *sqlx.DB
}

// OpenStore opens (creating if needed) falcon.sqlite in dir.
func OpenStore(dir string) (*Store, error) {
	return openStorePath(filepath.Join(dir, FileName))
}

func openStorePath(path string) (*Store, error) {
	x, err := sqlx.Open("sqlite3", "file:"+path+"?_busy_timeout=5000&_journal_mode=WAL")
	if err != nil {
		return nil, err
	}
	x.SetMaxOpenConns(1)
	s := &Store{db: x}
	if err := s.migrate(); err != nil {
		_ = x.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	var version int
	if err := s.db.Get(&version, "PRAGMA user_version"); err != nil {
		return err
	}
	if version > len(schema) {
		return fmt.Errorf("falcon database is at step %d, newer than this build (%d)", version, len(schema))
	}
	for i := version; i < len(schema); i++ {
		tx, err := s.db.Beginx()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(schema[i]); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("schema step %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Settings returns the stored settings, or the defaults if none are stored.
func (s *Store) Settings(ctx context.Context) (Settings, error) {
	settings := DefaultSettings()
	var value string
	err := s.db.GetContext(ctx, &value, "SELECT value FROM settings WHERE id = 1")
	if errors.Is(err, sql.ErrNoRows) {
		return settings, nil
	}
	if err != nil {
		return settings, err
	}
	if err := json.Unmarshal([]byte(value), &settings); err != nil {
		return settings, fmt.Errorf("reading settings: %w", err)
	}
	return settings, nil
}

func (s *Store) SaveSettings(ctx context.Context, settings Settings) error {
	value, err := json.Marshal(settings.stored())
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO settings (id, value) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET value = excluded.value`, string(value))
	return err
}

const copyColumns = `hash, name, destination, remote_path, staging_path, final_path, status,
	bytes_done, bytes_total, error, verified, video_check, created_at, updated_at`

func (s *Store) Copy(ctx context.Context, hash string) (*Copy, error) {
	var c Copy
	err := s.db.GetContext(ctx, &c, "SELECT "+copyColumns+" FROM copies WHERE hash = ?", hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Store) Copies(ctx context.Context) ([]Copy, error) {
	var copies []Copy
	err := s.db.SelectContext(ctx, &copies, "SELECT "+copyColumns+" FROM copies ORDER BY created_at DESC")
	return copies, err
}

// PutCopy inserts or replaces a copy, stamping updated_at.
func (s *Store) PutCopy(ctx context.Context, c *Copy) error {
	now := time.Now().UTC()
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	_, err := s.db.NamedExecContext(ctx, `INSERT INTO copies (`+copyColumns+`) VALUES
		(:hash, :name, :destination, :remote_path, :staging_path, :final_path, :status,
		 :bytes_done, :bytes_total, :error, :verified, :video_check, :created_at, :updated_at)
		ON CONFLICT (hash) DO UPDATE SET name = excluded.name, destination = excluded.destination,
		 remote_path = excluded.remote_path, staging_path = excluded.staging_path,
		 final_path = excluded.final_path, status = excluded.status, bytes_done = excluded.bytes_done,
		 bytes_total = excluded.bytes_total, error = excluded.error, verified = excluded.verified,
		 video_check = excluded.video_check, updated_at = excluded.updated_at`, c)
	return err
}

func (s *Store) DeleteCopy(ctx context.Context, hash string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM copies WHERE hash = ?", hash)
	return err
}

// PauseUnfinished marks copies left queued or copying (by a server that stopped) as
// paused, so they can be resumed.
func (s *Store) PauseUnfinished(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "UPDATE copies SET status = ? WHERE status IN (?, ?, ?, ?)",
		StatusPaused, StatusQueued, StatusCopying, StatusVerifying, StatusChecking)
	return err
}

func (s *Store) Plans(ctx context.Context) ([]Plan, error) {
	var plans []Plan
	err := s.db.SelectContext(ctx, &plans,
		"SELECT hash, name, destination, note, source, created_at FROM plans ORDER BY created_at DESC")
	return plans, err
}

func (s *Store) Plan(ctx context.Context, hash string) (*Plan, error) {
	var p Plan
	err := s.db.GetContext(ctx, &p, "SELECT hash, name, destination, note, source, created_at FROM plans WHERE hash = ?", hash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// PutPlan inserts or replaces a plan; a blank name keeps the stored one.
func (s *Store) PutPlan(ctx context.Context, p *Plan) error {
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now().UTC()
	}
	if p.Source == "" {
		p.Source = PlanPicked
	}
	_, err := s.db.NamedExecContext(ctx, `INSERT INTO plans (hash, name, destination, note, source, created_at)
		VALUES (:hash, :name, :destination, :note, :source, :created_at)
		ON CONFLICT (hash) DO UPDATE SET destination = excluded.destination, note = excluded.note,
		 source = excluded.source,
		 name = CASE WHEN excluded.name != '' THEN excluded.name ELSE plans.name END`, p)
	return err
}

func (s *Store) DeletePlan(ctx context.Context, hash string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM plans WHERE hash = ?", hash)
	return err
}

// SaveFileHashes records a copy's verified files, replacing any from before.
func (s *Store) SaveFileHashes(ctx context.Context, hash string, checks []fileCheck) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "DELETE FROM file_hashes WHERE hash = ?", hash); err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, c := range checks {
		if _, err := tx.ExecContext(ctx, `INSERT INTO file_hashes (hash, rel_path, size, sha256, verified_at)
			VALUES (?, ?, ?, ?, ?)`, hash, c.Rel, c.Size, c.SHA256, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) FileHashes(ctx context.Context, hash string) ([]fileCheck, error) {
	var checks []fileCheck
	err := s.db.SelectContext(ctx, &checks,
		"SELECT rel_path, size, sha256 FROM file_hashes WHERE hash = ? ORDER BY rel_path", hash)
	return checks, err
}

// SaveVideoChecks records a copy's video checks, replacing any from before.
func (s *Store) SaveVideoChecks(ctx context.Context, hash string, checks []VideoCheck) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "DELETE FROM video_checks WHERE hash = ?", hash); err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, v := range checks {
		v.encode()
		if _, err := tx.ExecContext(ctx, `INSERT INTO video_checks (hash, rel_path, mode, status, errors, lines,
			decoded, expected, seconds, checked_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			hash, v.Rel, v.Mode, v.Status, v.Errors, v.LinesRaw, v.Decoded, v.Expected, v.Seconds, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) VideoChecks(ctx context.Context, hash string) ([]VideoCheck, error) {
	checks := []VideoCheck{}
	err := s.db.SelectContext(ctx, &checks, `SELECT rel_path, mode, status, errors, lines, decoded, expected,
		seconds FROM video_checks WHERE hash = ? ORDER BY rel_path`, hash)
	for i := range checks {
		checks[i].decode()
	}
	return checks, err
}

// ForgetCopy deletes a copy with what was recorded about its files.
func (s *Store) ForgetCopy(ctx context.Context, hash string) error {
	for _, table := range []string{"copies", "file_hashes", "video_checks"} {
		if _, err := s.db.ExecContext(ctx, "DELETE FROM "+table+" WHERE hash = ?", hash); err != nil {
			return err
		}
	}
	return nil
}
