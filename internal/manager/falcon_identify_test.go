package manager

import (
	"testing"

	"github.com/stashapp/stash/internal/identify"
	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/scraper"
)

func TestFalconIdentifyOptions(t *testing.T) {
	boxes := []*models.StashBox{{Endpoint: "https://stashdb.org/graphql", Name: "StashDB"},
		{Endpoint: "https://other/graphql"}}

	// nothing to identify with: skipped, with a reason
	if opts, why := falconIdentifyOptions(nil, nil); opts != nil || why == "" {
		t.Fatalf("no defaults, no boxes: %+v %q", opts, why)
	}
	// saved defaults without sources don't count
	if opts, _ := falconIdentifyOptions(&identify.Options{}, nil); opts != nil {
		t.Fatalf("empty defaults: %+v", opts)
	}

	// no saved defaults: every stash-box, the dialog's default options
	opts, _ := falconIdentifyOptions(nil, boxes)
	if opts == nil || len(opts.Sources) != 2 || *opts.Sources[0].Source.StashBoxEndpoint != boxes[0].Endpoint ||
		*opts.Sources[1].Source.StashBoxEndpoint != boxes[1].Endpoint {
		t.Fatalf("fallback sources: %+v", opts)
	}
	o := opts.Options
	if o == nil || len(o.FieldOptions) != 4 || !*o.SetCoverImage || *o.SetOrganized || !*o.SkipMultipleMatches ||
		!*o.SkipSingleNamePerformers {
		t.Fatalf("fallback options: %+v", o)
	}
	if len(opts.SceneIDs) != 0 || len(opts.Paths) != 0 {
		t.Fatal("options come without a scope; the job sets the scene IDs")
	}

	// saved defaults win, and are copied, not shared
	id := "builtin_autotag"
	saved := &identify.Options{Sources: []*identify.Source{{Source: &scraper.Source{ScraperID: &id}}},
		Paths: []string{"/whole/library"}}
	opts, _ = falconIdentifyOptions(saved, boxes)
	if opts == nil || len(opts.Sources) != 1 || *opts.Sources[0].Source.ScraperID != id || opts == saved {
		t.Fatalf("saved defaults: %+v", opts)
	}
}
