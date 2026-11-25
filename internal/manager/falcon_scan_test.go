package manager

import (
	"testing"

	"github.com/stashapp/stash/internal/falcon"
	"github.com/stashapp/stash/internal/manager/config"
)

func TestFalconScanOptions(t *testing.T) {
	ui := map[string]interface{}{"taskDefaults": map[string]interface{}{"scan": map[string]interface{}{
		"scanGenerateCovers":       true,
		"scanGeneratePreviews":     true, // overridden by Falcon's own setting
		"scanGenerateImagePhashes": true,
		"scanGenerateThumbnails":   "yes",               // malformed: skipped
		"paths":                    []interface{}{"/x"}, // unknown: ignored
		"rescan":                   false,
	}}}
	fallback := &config.ScanMetadataOptions{ScanGenerateClipPreviews: true}
	gen := falcon.Generate{Covers: false, Phashes: true, Previews: false, Sprites: true}

	got := falconScanOptions(ui, fallback, gen)
	want := config.ScanMetadataOptions{ScanGeneratePhashes: true, ScanGenerateSprites: true,
		ScanGenerateImagePhashes: true}
	if got != want {
		t.Errorf("from taskDefaults.scan: got %+v, want %+v", got, want)
	}

	// the four always come from Falcon, the rest from the Tasks page
	all := falcon.Generate{Covers: true, Phashes: true, Previews: true, Sprites: true}
	none := map[string]interface{}{"taskDefaults": map[string]interface{}{"scan": map[string]interface{}{
		"scanGenerateCovers": false, "scanGeneratePreviews": false}}}
	got = falconScanOptions(none, nil, all)
	if !got.ScanGenerateCovers || !got.ScanGeneratePhashes || !got.ScanGeneratePreviews || !got.ScanGenerateSprites {
		t.Errorf("Falcon's generate options lost: %+v", got)
	}

	// no taskDefaults.scan (or not an object): defaults.scan_task, then nothing
	for _, ui := range []map[string]interface{}{
		nil,
		{"taskDefaults": map[string]interface{}{"generate": map[string]interface{}{}}},
		{"taskDefaults": map[string]interface{}{"scan": "broken"}},
		{"taskDefaults": "broken"},
	} {
		if got := tasksScanOptions(ui, fallback); got != *fallback {
			t.Errorf("fallback for %v: got %+v", ui, got)
		}
		if got := tasksScanOptions(ui, nil); got != (config.ScanMetadataOptions{}) {
			t.Errorf("none for %v: got %+v", ui, got)
		}
	}
}
