package match

// Knob is one tunable number of the ranking. They're guesses: the extension's
// tuning sliders change them without a build, and Default changes only when Pranav says
// to adopt his values.
type Knob struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Step    float64 `json:"step"`
	Default float64 `json:"default"`
}

// Knobs, in the order the panel shows them.
var Knobs = []Knob{
	{"veryLikely", "“Very likely” needs this many points", 30, 150, 1, 70},
	{"maybe", "“Maybe” needs this many points", 10, 100, 1, 40},
	{"showFloor", "Hide results under", 0, 60, 1, 20},
	{"studio", "Studio matches", 0, 60, 1, 25},
	{"studioFamily", "Parent or sub-studio matches", 0, 60, 1, 18},
	{"studioSister", "Sister studio (same parent)", 0, 40, 1, 6},
	{"studioPartial", "Partial studio name is worth (share of a full one)", 0, 1, 0.05, 0.7},
	{"studioFirst", "Bonus when the studio comes first", 0, 20, 1, 4},
	{"performer", "Performer matches by name", 0, 60, 1, 30},
	{"alias", "Performer matches by alias", 0, 60, 1, 26},
	{"singleWord", "One-word name or alias is worth (share)", 0, 1, 0.05, 0.55},
	{"firstName", "First name only", 0, 40, 1, 12},
	{"extraPerformer", "Each further performer is worth (share)", 0, 1, 0.05, 0.6},
	{"date", "Same date", 0, 60, 1, 30},
	{"dateNear", "Date a few days off", 0, 60, 1, 18},
	{"dateMonth", "Date within a month", 0, 40, 1, 6},
	{"nearDays", "“A few days” means up to", 0, 14, 1, 3},
	{"title", "Title words (all of them)", 0, 80, 1, 45},
	{"fileName", "File-name words are worth (share of title words)", 0, 1, 0.05, 0.8},
	{"rareWords", "Word rarity needed for full title points", 1, 30, 1, 10},
	{"code", "Studio code matches", 0, 120, 1, 75},
}

// Tuning is knob values by key. Missing keys are the defaults.
type Tuning map[string]float64

// Get is a knob's value: the tuned one, else its default.
func (t Tuning) Get(key string) float64 {
	if v, ok := t[key]; ok {
		return v
	}
	for _, k := range Knobs {
		if k.Key == key {
			return k.Default
		}
	}
	panic("match: no knob " + key)
}

// Clean keeps the values that name a knob, clamped to its range.
func (t Tuning) Clean() Tuning {
	out := Tuning{}
	for _, k := range Knobs {
		if v, ok := t[k.Key]; ok {
			out[k.Key] = min(max(v, k.Min), k.Max)
		}
	}
	return out
}
