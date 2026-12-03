package falcon

// The search bar's test bench: cases (a search, and the scene it should find)
// kept in falcon.sqlite (match_cases), and how each ranks now. "mine" are the
// ones saved from real searches; "generated" are made from the library
// (internal/falcon/match/generate.go).

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/stashapp/stash/internal/falcon/match"
)

const (
	caseMine      = "mine"
	caseGenerated = "generated"
	// generatedScenes keeps a bench run to a couple of seconds (about 22 cases a scene)
	generatedScenes = 100
	generatedSeed   = 1
)

// Marks: how a case ranks.
const (
	markPass  = "pass"  // first; or, for a missing scene, nothing "very likely"
	markClose = "close" // second or third
	markMiss  = "miss"
)

type matchCase struct {
	ID      int64  `db:"id"`
	Query   string `db:"query"`
	SceneID int    `db:"scene_id"` // 0: not in the library
	Source  string `db:"source"`
	Shape   string `db:"shape"`
	Exclude string `db:"exclude"` // JSON scene IDs treated as missing
}

// BenchCase is a case and its result.
type BenchCase struct {
	ID      int64  `json:"id"`
	Query   string `json:"query"`
	Source  string `json:"source"`
	Shape   string `json:"shape"`
	SceneID int    `json:"sceneId"`
	// Expected describes the scene; "" when none is, or it's gone
	Expected string `json:"expected"`
	Mark     string `json:"mark"`
	Rank     int    `json:"rank"`    // 0: not listed
	Verdict  string `json:"verdict"` // the expected scene's; with none, the best
	// Top describes the first match, when it isn't the expected scene
	Top string `json:"top"`
}

func (s *Store) matchCases(ctx context.Context, generated bool) ([]matchCase, error) {
	cases := []matchCase{}
	query := "SELECT id, query, scene_id, source, shape, exclude FROM match_cases"
	if !generated {
		query += " WHERE source = 'mine'"
	}
	err := s.db.SelectContext(ctx, &cases, query+" ORDER BY source DESC, id DESC")
	return cases, err
}

// saveMatchCase saves one of Pranav's cases; the same search again replaces it.
func (s *Store) saveMatchCase(ctx context.Context, query string, sceneID int) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO match_cases (query, scene_id, source, created_at)
		VALUES (?, ?, 'mine', ?)
		ON CONFLICT (source, query) WHERE source = 'mine' DO UPDATE SET scene_id = excluded.scene_id`,
		query, sceneID, time.Now().UTC())
	return err
}

func (s *Store) deleteMatchCase(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM match_cases WHERE id = ?", id)
	return err
}

func (s *Store) replaceGeneratedCases(ctx context.Context, cases []match.Case) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, "DELETE FROM match_cases WHERE source = ?", caseGenerated); err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, c := range cases {
		exclude, err := json.Marshal(c.Exclude)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO match_cases (query, scene_id, source, shape, exclude, created_at)
			VALUES (?, ?, ?, ?, ?, ?)`, c.Query, c.SceneID, caseGenerated, c.Shape, string(exclude), now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func describe(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), " · ")
}

func runCase(x *match.Index, c matchCase, tuning match.Tuning, scenes map[int]string) BenchCase {
	out := BenchCase{
		ID: c.ID, Query: c.Query, Source: c.Source, Shape: c.Shape, SceneID: c.SceneID,
		Expected: scenes[c.SceneID], Mark: markMiss, Verdict: match.None,
	}
	var ids []int
	_ = json.Unmarshal([]byte(c.Exclude), &ids)
	exclude := map[int]bool{}
	for _, id := range ids {
		exclude[id] = true
	}
	r := x.Search(c.Query, tuning, matchLimit, exclude)
	if len(r.Matches) > 0 && r.Matches[0].SceneID != c.SceneID {
		m := r.Matches[0]
		out.Top = describe(m.Studio, m.Date, strings.Join(m.Performers, ", "), m.Title)
	}
	if c.SceneID == 0 {
		out.Verdict = r.Verdict
		if r.Verdict != match.VeryLikely {
			out.Mark = markPass
		}
		return out
	}
	for i, m := range r.Matches {
		if m.SceneID != c.SceneID {
			continue
		}
		out.Rank, out.Verdict = i+1, m.Verdict
		switch {
		case i == 0:
			out.Mark = markPass
		case i < 3:
			out.Mark = markClose
		}
	}
	return out
}

// bench runs every case against one snapshot of the library, a few at once.
func bench(ctx context.Context, lib *match.Library, cases []matchCase, tuning match.Tuning) []BenchCase {
	x := match.NewIndex(lib)
	studios, performers := map[int]string{}, map[int]string{}
	for _, s := range lib.Studios {
		studios[s.ID] = s.Name
	}
	for _, p := range lib.Performers {
		performers[p.ID] = p.Name
	}
	scenes := map[int]string{}
	for _, s := range lib.Scenes {
		var names []string
		for _, id := range s.PerformerIDs {
			names = append(names, performers[id])
		}
		title := s.Title
		if title == "" && len(s.Files) > 0 {
			title = s.Files[0].Basename
		}
		scenes[s.ID] = describe(studios[s.StudioID], s.Date, strings.Join(names, ", "), title)
	}
	out := make([]BenchCase, len(cases))
	next := make(chan int)
	var wg sync.WaitGroup
	for range max(1, runtime.GOMAXPROCS(0)-1) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				out[i] = runCase(x, cases[i], tuning, scenes)
			}
		}()
	}
	for i := 0; i < len(cases) && ctx.Err() == nil; i++ {
		next <- i
	}
	close(next)
	wg.Wait()
	return out
}

func (s *Service) handleBench(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Generated bool `json:"generated"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, err)
		return
	}
	tuning, err := s.store.MatchTuning(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	cases, err := s.store.matchCases(r.Context(), in.Generated)
	if err != nil {
		writeError(w, err)
		return
	}
	var generated int
	if err := s.store.db.GetContext(r.Context(), &generated,
		"SELECT COUNT(*) FROM match_cases WHERE source = ?", caseGenerated); err != nil {
		writeError(w, err)
		return
	}
	results := []BenchCase{}
	if len(cases) > 0 {
		lib, err := s.stash.MatchLibrary(r.Context())
		if err != nil {
			writeError(w, err)
			return
		}
		results = bench(r.Context(), lib, cases, tuning)
	}
	writeJSON(w, http.StatusOK, map[string]any{"cases": results, "generatedTotal": generated})
}

func (s *Service) handleSaveCase(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Query   string `json:"query"`
		SceneID int    `json:"sceneId"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, err)
		return
	}
	in.Query = strings.TrimSpace(in.Query)
	if in.Query == "" || len(in.Query) > matchMaxQuery || in.SceneID < 0 {
		badRequest(w, errors.New("a case needs a search and a scene (or 0 for none)"))
		return
	}
	if err := s.store.saveMatchCase(r.Context(), in.Query, in.SceneID); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleDeleteCase(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		badRequest(w, err)
		return
	}
	if err := s.store.deleteMatchCase(r.Context(), id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleGenerateCases replaces the generated cases. The seed is fixed, so the
// same library gives the same cases.
func (s *Service) handleGenerateCases(w http.ResponseWriter, r *http.Request) {
	lib, err := s.stash.MatchLibrary(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	cases := match.NewIndex(lib).Generate(generatedScenes, generatedSeed)
	if err := s.store.replaceGeneratedCases(r.Context(), cases); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
