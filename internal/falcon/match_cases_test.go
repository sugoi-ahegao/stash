package falcon

import (
	"context"
	"testing"

	"github.com/stashapp/stash/internal/falcon/match"
)

func TestMatchCases(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	lib := &match.Library{
		Studios:    []match.Studio{{ID: 1, Name: "Big Network"}},
		Performers: []match.Performer{{ID: 1, Name: "Jane Example", Aliases: []string{"Janie Sample"}}},
		Scenes: []match.Scene{{ID: 7, Title: "The Quiet Lighthouse", Date: "2024-03-15", StudioID: 1,
			PerformerIDs: []int{1}}},
	}
	// the same search saved twice is one case, with the later answer
	for _, scene := range []int{0, 7} {
		if err := store.saveMatchCase(ctx, "big.network.jane.example.24.03.15", scene); err != nil {
			t.Fatal(err)
		}
	}
	generated := match.NewIndex(lib).Generate(5, 1)
	if len(generated) < 20 {
		t.Fatalf("generated %d", len(generated))
	}
	if err := store.replaceGeneratedCases(ctx, generated); err != nil {
		t.Fatal(err)
	}
	mine, err := store.matchCases(ctx, false)
	if err != nil || len(mine) != 1 {
		t.Fatalf("mine: %v %v", mine, err)
	}
	all, err := store.matchCases(ctx, true)
	if err != nil || len(all) != 1+len(generated) {
		t.Fatalf("all: %d %v", len(all), err)
	}
	got := bench(ctx, lib, all, nil)
	if got[0].Mark != markPass || got[0].Rank != 1 || got[0].Expected == "" {
		t.Errorf("mine: %+v", got[0])
	}
	for _, c := range got {
		// with the only scene excluded, a missing-scene case can't be found
		if c.SceneID == 0 && c.Mark != markPass {
			t.Errorf("missing: %+v", c)
		}
	}
	if err := store.deleteMatchCase(ctx, mine[0].ID); err != nil {
		t.Fatal(err)
	}
}
