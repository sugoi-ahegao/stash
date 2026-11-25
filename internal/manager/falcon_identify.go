package manager

// fork: Falcon's Identify of the scenes an import's scan made. Queued right
// after the scan job; Stash runs one job at a time, so it starts once the scan
// (and its synchronous cover generation) is done. It then looks up the scenes
// under the import's path and runs Stash's own IdentifyJob on just those IDs:
// with no IDs, IdentifyJob would identify the whole library, so none means
// nothing is run.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/stashapp/stash/internal/identify"
	"github.com/stashapp/stash/internal/manager/config"
	"github.com/stashapp/stash/pkg/job"
	"github.com/stashapp/stash/pkg/logger"
	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/scene"
	"github.com/stashapp/stash/pkg/scraper"
)

// falconIdentifyOptions are the Identify dialog's saved defaults (config
// defaults.identify_task, "Set as default"), else every configured stash-box
// with the dialog's default options (IdentifyDialog.tsx getDefaultOptions).
// Nil, with the reason, when there's nothing to identify with.
func falconIdentifyOptions(saved *identify.Options, boxes []*models.StashBox) (*identify.Options, string) {
	if saved != nil && len(saved.Sources) > 0 {
		opts := *saved
		return &opts, ""
	}
	if len(boxes) == 0 {
		return nil, "no Identify defaults saved and no stash-box configured"
	}
	opts := &identify.Options{Options: falconDefaultIdentifyOptions()}
	for _, b := range boxes {
		endpoint := b.Endpoint
		opts.Sources = append(opts.Sources, &identify.Source{Source: &scraper.Source{StashBoxEndpoint: &endpoint}})
	}
	return opts, ""
}

// falconDefaultIdentifyOptions mirror the Identify dialog's getDefaultOptions.
func falconDefaultIdentifyOptions() *identify.MetadataOptions {
	yes, no := true, false
	return &identify.MetadataOptions{
		FieldOptions: []*identify.FieldOptions{
			{Field: "title", Strategy: identify.FieldStrategyOverwrite},
			{Field: "studio", Strategy: identify.FieldStrategyMerge, CreateMissing: &yes},
			{Field: "performers", Strategy: identify.FieldStrategyMerge, CreateMissing: &yes},
			{Field: "tags", Strategy: identify.FieldStrategyMerge, CreateMissing: &yes},
		},
		SetCoverImage:            &yes,
		SetOrganized:             &no,
		SkipMultipleMatches:      &yes,
		SkipSingleNamePerformers: &yes,
	}
}

// queueFalconIdentify adds the Identify job for an import's paths.
func (b falconBridge) queueFalconIdentify(ctx context.Context, paths []string) {
	cfg := config.GetInstance()
	opts, why := falconIdentifyOptions(cfg.GetDefaultIdentifySettings(), cfg.GetStashBoxes())
	if opts == nil {
		logger.Infof("falcon: not identifying %v: %s", paths, why)
		return
	}
	desc := "Falcon: identifying " + filepath.Base(paths[0])
	b.manager.JobManager.Add(context.WithoutCancel(ctx), desc, &falconIdentifyJob{paths: paths, opts: *opts})
}

type falconIdentifyJob struct {
	paths []string
	opts  identify.Options
}

func (j *falconIdentifyJob) Execute(ctx context.Context, progress *job.Progress) error {
	ids, err := falconScenesUnder(ctx, j.paths)
	if err != nil {
		return fmt.Errorf("falcon: finding the imported scenes: %w", err)
	}
	if len(ids) == 0 {
		logger.Infof("falcon: no scenes under %v to identify", j.paths)
		return nil
	}
	opts := j.opts
	opts.Paths = nil
	opts.SceneIDs = make([]string, len(ids))
	for i, id := range ids {
		opts.SceneIDs[i] = strconv.Itoa(id)
	}
	logger.Infof("falcon: identifying %d scene(s) under %v", len(ids), j.paths)
	return CreateIdentifyJob(opts).Execute(ctx, progress)
}

// falconScenesUnder is the IDs of the scenes in each path: a folder's (anywhere
// under it) or a single file's.
func falconScenesUnder(ctx context.Context, paths []string) ([]int, error) {
	r := instance.Repository
	seen := map[int]bool{}
	var ids []int
	err := r.WithReadTxn(ctx, func(ctx context.Context) error {
		for _, p := range paths {
			var found []int
			if info, err := os.Stat(p); err == nil && info.IsDir() {
				all := -1
				result, err := r.Scene.Query(ctx, models.SceneQueryOptions{
					QueryOptions: models.QueryOptions{FindFilter: &models.FindFilterType{PerPage: &all}},
					SceneFilter:  scene.FilterFromPaths([]string{p}),
				})
				if err != nil {
					return err
				}
				found = result.IDs
			} else {
				scenes, err := r.Scene.FindByPath(ctx, p)
				if err != nil {
					return err
				}
				for _, s := range scenes {
					found = append(found, s.ID)
				}
			}
			for _, id := range found {
				if !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
		return nil
	})
	return ids, err
}
