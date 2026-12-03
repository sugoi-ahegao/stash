package falcon

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// Routes is Falcon's REST API, mounted at /falcon/api. The contract is in
// falcon/README.md. Stash's own middleware has already authenticated the request.
func (s *Service) Routes() chi.Router {
	r := chi.NewRouter()
	r.Get("/defaults", s.handleDefaults)
	r.Post("/add", s.handleAdd)
	r.Get("/torrents", s.handleTorrents)
	r.Post("/poll", s.handlePoll)
	r.Post("/torrents/{hash}/copy", s.handleCopy)
	r.Delete("/torrents/{hash}/copy", s.handleForget)
	r.Post("/torrents/{hash}/pause", s.handlePause)
	r.Put("/torrents/{hash}/plan", s.handleSetPlan)
	r.Post("/torrents/{hash}/move-anyway", s.handleMoveAnyway)
	r.Post("/torrents/{hash}/discard", s.handleDiscard)
	r.Get("/torrents/{hash}/report", s.handleReport)
	r.Delete("/torrents/{hash}/plan", s.handleClearPlan)
	r.Get("/settings", s.handleGetSettings)
	r.Put("/settings", s.handlePutSettings)
	r.Post("/test", s.handleTest)
	r.Post("/match", s.handleMatch)
	r.Get("/match/tuning", s.handleGetMatchTuning)
	r.Put("/match/tuning", s.handlePutMatchTuning)
	r.Post("/match/bench", s.handleBench)
	r.Post("/match/cases", s.handleSaveCase)
	r.Post("/match/cases/generate", s.handleGenerateCases)
	r.Delete("/match/cases/{id}", s.handleDeleteCase)
	return r
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusBadGateway
	if errors.Is(err, errNotFound) {
		status = http.StatusNotFound
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func badRequest(w http.ResponseWriter, err error) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
}

func readJSON(r *http.Request, v any) error {
	if r.ContentLength == 0 {
		return nil
	}
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 32<<20))
	if err := dec.Decode(v); err != nil {
		return errors.New("couldn't read the request: " + err.Error())
	}
	return nil
}

func (s *Service) handleDefaults(w http.ResponseWriter, r *http.Request) {
	settings, err := s.settings(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"startStopped": settings.StartStopped})
}

func (s *Service) handleAdd(w http.ResponseWriter, r *http.Request) {
	var in AddInput
	if err := readJSON(r, &in); err != nil {
		badRequest(w, err)
		return
	}
	if in.Magnet == "" && len(in.Torrent) == 0 {
		badRequest(w, errors.New("send a magnet link or a .torrent file"))
		return
	}
	result, err := s.Add(r.Context(), in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Service) handleTorrents(w http.ResponseWriter, r *http.Request) {
	list, err := s.Torrents(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Service) handlePoll(w http.ResponseWriter, r *http.Request) {
	// a failed poll is reported in pollError, like a background one
	_ = s.Poll(r.Context())
	s.handleTorrents(w, r)
}

func (s *Service) handleCopy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Destination string `json:"destination"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, err)
		return
	}
	c, err := s.StartCopy(r.Context(), chi.URLParam(r, "hash"), in.Destination)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Service) handlePause(w http.ResponseWriter, r *http.Request) {
	c, err := s.PauseCopy(r.Context(), chi.URLParam(r, "hash"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Service) handleForget(w http.ResponseWriter, r *http.Request) {
	if err := s.ForgetCopy(r.Context(), chi.URLParam(r, "hash")); err != nil {
		badRequest(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := s.SettingsView(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Service) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in Settings
	if err := readJSON(r, &in); err != nil {
		badRequest(w, err)
		return
	}
	settings, err := s.SaveSettings(r.Context(), in)
	if err != nil {
		badRequest(w, err)
		return
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Service) handleTest(w http.ResponseWriter, r *http.Request) {
	result, err := s.Test(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Service) handleSetPlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Destination string `json:"destination"`
		Name        string `json:"name"`
	}
	if err := readJSON(r, &in); err != nil {
		badRequest(w, err)
		return
	}
	result, err := s.SetPlan(r.Context(), chi.URLParam(r, "hash"), in.Name, in.Destination)
	if err != nil {
		badRequest(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Service) handleClearPlan(w http.ResponseWriter, r *http.Request) {
	if err := s.ClearPlan(r.Context(), chi.URLParam(r, "hash")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleMoveAnyway(w http.ResponseWriter, r *http.Request) {
	c, err := s.MoveAnyway(r.Context(), chi.URLParam(r, "hash"))
	if err != nil {
		badRequest(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Service) handleDiscard(w http.ResponseWriter, r *http.Request) {
	if err := s.DiscardStaged(r.Context(), chi.URLParam(r, "hash")); err != nil {
		badRequest(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) handleReport(w http.ResponseWriter, r *http.Request) {
	report, err := s.Report(r.Context(), chi.URLParam(r, "hash"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}
