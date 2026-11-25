package manager

// fork: connects Falcon (internal/falcon) to Stash: its scan, its library
// paths, its ffmpeg. Copies run on Falcon's own runner, not as Stash jobs.
// Falcon's database, falcon.sqlite, sits beside Stash's.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sync"

	"github.com/stashapp/stash/internal/falcon"
	"github.com/stashapp/stash/internal/manager/config"
	"github.com/stashapp/stash/pkg/logger"
)

var (
	falconMu      sync.Mutex
	falconService *falcon.Service
	falconRouter  http.Handler
)

// Falcon returns the one Falcon service, started on first use. Until Stash has a
// database (first-run setup) it returns an error and tries again next time.
func (s *Manager) Falcon() (*falcon.Service, error) {
	falconMu.Lock()
	defer falconMu.Unlock()
	if falconService != nil {
		return falconService, nil
	}
	dbPath := config.GetInstance().GetDatabasePath()
	if dbPath == "" {
		return nil, errors.New("stash has no database yet")
	}
	store, err := falcon.OpenStore(filepath.Dir(dbPath))
	if err != nil {
		return nil, err
	}
	falconService = falcon.NewService(store, falconBridge{manager: s})
	falconRouter = falconService.Routes()
	falconService.Start(context.Background())
	return falconService, nil
}

// FalconRoutes is Falcon's REST API, for /falcon/api.
func (s *Manager) FalconRoutes() http.Handler {
	if _, err := s.Falcon(); err != nil {
		logger.Warnf("falcon: not started yet: %v", err)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := s.Falcon()
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = fmt.Fprintf(w, "{\"error\": %q}", "Falcon isn't running: "+err.Error())
			return
		}
		falconRouter.ServeHTTP(w, r)
	})
}

type falconBridge struct {
	manager *Manager
}

func (b falconBridge) FFmpegPaths() (string, string) {
	var ffmpegPath, ffprobePath string
	if b.manager.FFMpeg != nil {
		ffmpegPath = b.manager.FFMpeg.Path()
	}
	if b.manager.FFProbe != nil {
		ffprobePath = b.manager.FFProbe.Path()
	}
	return ffmpegPath, ffprobePath
}

func (b falconBridge) Scan(ctx context.Context, paths []string) error {
	input := ScanMetadataInput{Paths: paths}
	if defaults := config.GetInstance().GetDefaultScanSettings(); defaults != nil {
		input.ScanMetadataOptions = *defaults
	}
	_, err := b.manager.Scan(ctx, input)
	return err
}

func (b falconBridge) LibraryPaths() []string {
	var paths []string
	for _, p := range config.GetInstance().GetStashPaths() {
		paths = append(paths, p.Path)
	}
	return paths
}
