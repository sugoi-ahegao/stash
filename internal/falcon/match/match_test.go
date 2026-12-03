package match

import "testing"

func testIndex() *Index {
	return NewIndex(&Library{
		Studios: []Studio{
			{ID: 1, Name: "Big Network"},
			{ID: 2, ParentID: 1, Name: "Small Place"},
			{ID: 3, Name: "Unrelated House"},
		},
		Performers: []Performer{
			{ID: 1, Name: "Jane Example", Aliases: []string{"Janie Sample"}},
			{ID: 2, Name: "Mary Placeholder"},
		},
		Scenes: []Scene{
			{ID: 1, Title: "The Quiet Lighthouse", Date: "2024-03-15", StudioID: 2, PerformerIDs: []int{1},
				Files: []File{{Basename: "a.mp4"}}},
			{ID: 2, Title: "Orange Bicycle Afternoon", Date: "2023-07-02", StudioID: 2, PerformerIDs: []int{1}},
			{ID: 3, Title: "Quiet Evening", Date: "2024-03-15", StudioID: 3, PerformerIDs: []int{2},
				Code: "ABC-1234", Files: []File{{Basename: "velvet_tangerine_cut.mp4"}}},
		},
	})
}

func TestSearchShapes(t *testing.T) {
	x := testIndex()
	for _, c := range []struct {
		input   string
		scene   int
		verdict string
	}{
		{"[Small Place] Jane Example - The Quiet Lighthouse (2024.03.15)", 1, VeryLikely},
		{"[SmallPlace.com] Janie Sample - lighthouses at night", 1, Maybe},
		{"[Big Network] 24.03.15 Jane Example [4k]", 1, VeryLikely},
		{"smallplace.24.03.15.jane.example.the.quiet.lighthouse.XXX.1080p.MP4-GRP", 1, VeryLikely},
		{"small.place.jane.exmaple.240315.2160p", 1, VeryLikely},
		{"[Small] Jane - [1080p] (24.03.15)", 1, Maybe},
		{"orange bicycle afternoon", 2, Maybe},
		{"afternoons on an orange bicylce", 2, Maybe},
		// studio family, performer and date, with a completely different title
		{"[Big Network] Jane Example - totally unrelated words (2024.03.15)", 1, VeryLikely},
		{"abc1234 whatever", 3, VeryLikely},
		// studio first: partial, joined, domain style
		{"smallpla.jane.example.24.03.15", 1, VeryLikely},
		{"bignetwork.com.24.03.15.jane.example", 1, VeryLikely},
		{"velvet tangerine", 3, Weak},
		{"Jane Example 15 March 2024 Small Place", 1, VeryLikely},
	} {
		r := x.Search(c.input, Tuning{"showFloor": 1, "rareWords": 2}, 5, nil)
		if len(r.Matches) == 0 {
			t.Errorf("%q: no matches", c.input)
			continue
		}
		got := r.Matches[0]
		ok := got.Verdict == c.verdict || (c.verdict == Weak) || (c.verdict == Maybe && got.Verdict == VeryLikely)
		if got.SceneID != c.scene || !ok {
			t.Errorf("%q: scene %d %s (%.0f %v), want %d %s", c.input, got.SceneID, got.Verdict, got.Score, got.Chips, c.scene, c.verdict)
		}
	}
	if r := x.Search("orange bicycle afternoon", Tuning{"rareWords": 1, "title": 80}, 5, nil); r.Verdict != Maybe {
		t.Errorf("title alone: %s", r.Verdict)
	}
	if r := x.Search("nothing here matches zzz", nil, 5, nil); r.Verdict != None {
		t.Errorf("unrelated input: %s", r.Verdict)
	}
}

func TestDates(t *testing.T) {
	for input, want := range map[string]string{
		"x 2024.03.15": "2024-03-15", "x.24.03.15.y": "2024-03-15", "x 20240315": "2024-03-15",
		"x 240315": "2024-03-15", "x 15.03.2024": "2024-03-15", "x March 15, 2024": "2024-03-15",
	} {
		_, d, _ := tokenize(input)
		if len(d) == 0 || d[0].Format("2006-01-02") != want {
			t.Errorf("%q: %v, want %s", input, d, want)
		}
	}
}

func TestOneEdit(t *testing.T) {
	for _, c := range [][2]string{{"abcdef", "abcdfe"}, {"abcdef", "abcde"}, {"abcdef", "abxdef"}} {
		if !oneEdit(c[0], c[1]) {
			t.Errorf("%v", c)
		}
	}
	if oneEdit("abcdef", "abcdef") || oneEdit("abcdef", "abxxef") {
		t.Error("too loose")
	}
}
