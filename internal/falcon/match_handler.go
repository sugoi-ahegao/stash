package falcon

// The extension's search bar: "do I already have this?". The ranking is in
// internal/falcon/match; the tuned weights are in falcon.sqlite (match_tuning).

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/stashapp/stash/internal/falcon/match"
)

const (
	matchLimit    = 25
	matchMaxQuery = 2000
)

// MatchInput is a search. Exclude leaves scenes out, so the hit-rate test can
// ask what a missing scene's name turns up.
type MatchInput struct {
	Query   string `json:"query"`
	Exclude []int  `json:"exclude,omitempty"`
}

// MatchKnob is a ranking weight and its value in use.
type MatchKnob struct {
	match.Knob
	Value float64 `json:"value"`
}

// MatchTuning returns the weights tuned in the extension (empty when none).
func (s *Store) MatchTuning(ctx context.Context) (match.Tuning, error) {
	var value string
	err := s.db.GetContext(ctx, &value, "SELECT value FROM match_tuning WHERE id = 1")
	if errors.Is(err, sql.ErrNoRows) {
		return match.Tuning{}, nil
	}
	if err != nil {
		return nil, err
	}
	t := match.Tuning{}
	if err := json.Unmarshal([]byte(value), &t); err != nil {
		return nil, err
	}
	return t.Clean(), nil
}

func (s *Store) SaveMatchTuning(ctx context.Context, t match.Tuning) error {
	value, err := json.Marshal(t.Clean())
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO match_tuning (id, value) VALUES (1, ?)
		ON CONFLICT (id) DO UPDATE SET value = excluded.value`, string(value))
	return err
}

func (s *Service) handleMatch(w http.ResponseWriter, r *http.Request) {
	var in MatchInput
	if err := readJSON(r, &in); err != nil {
		badRequest(w, err)
		return
	}
	in.Query = strings.TrimSpace(in.Query)
	if in.Query == "" || len(in.Query) > matchMaxQuery {
		badRequest(w, errors.New("type or paste a name (up to 2000 characters)"))
		return
	}
	tuning, err := s.store.MatchTuning(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	lib, err := s.stash.MatchLibrary(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	exclude := map[int]bool{}
	for _, id := range in.Exclude {
		exclude[id] = true
	}
	writeJSON(w, http.StatusOK, match.NewIndex(lib).Search(in.Query, tuning, matchLimit, exclude))
}

func (s *Service) writeMatchTuning(w http.ResponseWriter, r *http.Request) {
	tuning, err := s.store.MatchTuning(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	knobs := make([]MatchKnob, len(match.Knobs))
	for i, k := range match.Knobs {
		knobs[i] = MatchKnob{Knob: k, Value: tuning.Get(k.Key)}
	}
	writeJSON(w, http.StatusOK, map[string]any{"knobs": knobs})
}

func (s *Service) handleGetMatchTuning(w http.ResponseWriter, r *http.Request) {
	s.writeMatchTuning(w, r)
}

// handlePutMatchTuning replaces the tuned weights; {"values": {}} is back to the
// defaults. Values equal to a default aren't stored, so a changed default shows.
func (s *Service) handlePutMatchTuning(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Values match.Tuning `json:"values"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, err)
		return
	}
	changed := in.Values.Clean()
	for _, k := range match.Knobs {
		if v, ok := changed[k.Key]; ok && v == k.Default {
			delete(changed, k.Key)
		}
	}
	if err := s.store.SaveMatchTuning(r.Context(), changed); err != nil {
		writeError(w, err)
		return
	}
	s.writeMatchTuning(w, r)
}
