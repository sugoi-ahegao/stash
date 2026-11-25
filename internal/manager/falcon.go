package manager

// fork: connects Falcon (internal/falcon) to Stash: its scan, its library
// paths, its ffmpeg. Copies run on Falcon's own runner, not as Stash jobs.
// Falcon's database, falcon.sqlite, sits beside Stash's.

import (
	"context"
	"encoding/json"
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

// Scan scans the paths. Covers, phashes, previews and sprites come from Falcon's
// own settings (gen), so they're made for the imported files without turning
// them on in the Tasks page's options: Stash's scanner re-runs a handler for an
// unchanged file whose enabled output is missing, so previews on there would
// generate them across the whole library on the next scan. Everything else
// (image thumbnails and phashes, clip previews, rescan, ...) is the Tasks
// page's scan options.
func (b falconBridge) Scan(ctx context.Context, paths []string, gen falcon.Generate, identify bool) error {
	cfg := config.GetInstance()
	input := ScanMetadataInput{Paths: paths}
	input.ScanMetadataOptions = falconScanOptions(cfg.GetUIConfiguration(), cfg.GetDefaultScanSettings(), gen)
	if _, err := b.manager.Scan(ctx, input); err != nil {
		return err
	}
	// queued after the scan, so it runs once the scan is done (falcon_identify.go)
	if identify {
		b.queueFalconIdentify(ctx, paths)
	}
	return nil
}

// falconScanOptions are the Tasks page's scan options (the UI config's
// taskDefaults.scan, where LibraryTasks.tsx saves them, else the older
// defaults.scan_task, else none) with Falcon's covers, phashes, previews and
// sprites in place of the Tasks page's.
func falconScanOptions(ui map[string]interface{}, fallback *config.ScanMetadataOptions, gen falcon.Generate) config.ScanMetadataOptions {
	opts := tasksScanOptions(ui, fallback)
	opts.ScanGenerateCovers = gen.Covers
	opts.ScanGeneratePhashes = gen.Phashes
	opts.ScanGeneratePreviews = gen.Previews
	opts.ScanGenerateSprites = gen.Sprites
	return opts
}

// tasksScanOptions decodes the Tasks page's scan options. Each field is decoded
// on its own, so an unknown or malformed one is skipped without losing the rest.
func tasksScanOptions(ui map[string]interface{}, fallback *config.ScanMetadataOptions) config.ScanMetadataOptions {
	taskDefaults, _ := ui["taskDefaults"].(map[string]interface{})
	scan, ok := taskDefaults["scan"].(map[string]interface{})
	if !ok {
		if fallback != nil {
			return *fallback
		}
		return config.ScanMetadataOptions{}
	}
	var opts config.ScanMetadataOptions
	for key, value := range scan {
		field, err := json.Marshal(map[string]interface{}{key: value})
		if err != nil {
			continue
		}
		next := opts
		if err := json.Unmarshal(field, &next); err != nil {
			logger.Debugf("falcon: ignoring the Tasks page's scan option %s: %v", key, err)
			continue
		}
		opts = next
	}
	return opts
}

func (b falconBridge) LibraryPaths() []string {
	var paths []string
	for _, p := range config.GetInstance().GetStashPaths() {
		paths = append(paths, p.Path)
	}
	return paths
}
