package api

// fork: serves loop rating clips (/loop/{id}/clip) from the loops folder setting, in
// place: nothing is copied into generated/. Serving a clip is not a view or a play.

import (
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
)

// loopRoutes reads loops.sqlite only, so it needs no Stash transaction.
type loopRoutes struct{}

func (s *Server) getLoopRoutes() chi.Router {
	return loopRoutes{}.Routes()
}

func (rs loopRoutes) Routes() chi.Router {
	r := chi.NewRouter()
	r.Get("/{loopId}/clip", rs.clip)
	return r
}

func (rs loopRoutes) clip(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "loopId"))
	if err != nil {
		http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
		return
	}
	ls, err := loopStore()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	c, err := ls.Candidate(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	folder := loopsFolder()
	if c == nil || c.ClipPath == nil || folder == "" {
		http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
		return
	}
	rel := filepath.FromSlash(*c.ClipPath)
	if filepath.IsAbs(rel) || strings.HasPrefix(filepath.Clean(rel), "..") {
		http.Error(w, http.StatusText(http.StatusNotFound), http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=604800")
	http.ServeFile(w, r, filepath.Join(folder, rel))
}
