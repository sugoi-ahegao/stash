package match

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// Verdicts.
const (
	VeryLikely = "very_likely"
	Maybe      = "maybe"
	Weak       = "weak"
	None       = "none"
)

// Chip tones: how a chip reads.
const (
	Good    = "good"    // matches
	Partial = "partial" // matches loosely
	Miss    = "miss"    // the input said otherwise
)

// Chip is one reason a scene was listed, or one thing that didn't match.
type Chip struct {
	Kind string `json:"kind"` // studio, performer, date, title, file, code
	Tone string `json:"tone"`
	Text string `json:"text"`
}

// Match is one scene that might be the input.
type Match struct {
	SceneID    int      `json:"sceneId"`
	Title      string   `json:"title"`
	Date       string   `json:"date"`
	Studio     string   `json:"studio"`
	Performers []string `json:"performers"`
	File       string   `json:"file"`
	Size       int64    `json:"size"`
	Height     int      `json:"height"`
	Score      float64  `json:"score"`
	Verdict    string   `json:"verdict"`
	Chips      []Chip   `json:"chips"`
	Percent    int      `json:"percent"` // Score on a 0–100 scale, for showing
	Hits       Hits     `json:"hits"`

	dateOff int
}

// Hits are the parts of a match the input named, for highlighting. None of it
// affects the ranking.
type Hits struct {
	Studio     string   `json:"studio"`     // the studio chip's tone, "" when it didn't match
	Performers []string `json:"performers"` // names
	Words      []string `json:"words"`      // folded words of the title (the file name without one)
}

// percent puts points on a 0–100 scale: "maybe" starts at 40, "very likely" at
// 75, and twice that many points is 100. It isn't a probability.
func percent(points float64, t Tuning) int {
	maybe, sure := t.Get("maybe"), max(t.Get("veryLikely"), t.Get("maybe")+1)
	var p float64
	switch {
	case points < maybe:
		p = 40 * points / maybe
	case points < sure:
		p = 40 + 35*(points-maybe)/(sure-maybe)
	default:
		p = 75 + 25*(points-sure)/sure
	}
	return int(math.Round(min(100, max(0, p))))
}

func (x *Index) hits(q *query, s *Scene, m *Match) Hits {
	h := Hits{Performers: []string{}, Words: []string{}}
	for _, c := range m.Chips {
		if c.Kind == "studio" && c.Tone != Miss {
			h.Studio = c.Tone
		}
	}
	for _, id := range s.PerformerIDs {
		if _, ok := q.perfs[id]; ok && x.performers[id] != nil {
			h.Performers = append(h.Performers, x.performers[id].Name)
		}
	}
	said := map[string]bool{}
	for _, w := range stems(q.words) {
		said[w] = true
	}
	for _, others := range q.typos {
		for _, w := range others {
			said[w] = true
		}
	}
	title := m.Title
	if title == "" {
		title = m.File
	}
	for _, w := range contentWords(words(title)) {
		if said[stem(w)] && !slices.Contains(h.Words, w) {
			h.Words = append(h.Words, w)
		}
	}
	return h
}

// Understood is how the input was read.
type Understood struct {
	Studios    []string `json:"studios"`
	Performers []string `json:"performers"`
	Dates      []string `json:"dates"`
	Words      []string `json:"words"`
}

// Result is a search's answer.
type Result struct {
	Verdict    string     `json:"verdict"` // the best match's, or none
	Understood Understood `json:"understood"`
	Matches    []Match    `json:"matches"`
}

// Search ranks the scenes that might be input, best first, at most limit.
// Scenes in exclude are left out (the hit-rate test asks about missing ones).
func (x *Index) Search(input string, t Tuning, limit int, exclude map[int]bool) Result {
	q := x.parse(input)
	var matches []Match
	for i := range x.lib.Scenes {
		if exclude[x.lib.Scenes[i].ID] {
			continue
		}
		if m, ok := x.score(q, i, t); ok {
			matches = append(matches, m)
		}
	}
	slices.SortFunc(matches, func(a, b Match) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.dateOff, b.dateOff), cmp.Compare(b.SceneID, a.SceneID))
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	res := Result{Verdict: None, Understood: x.understood(q), Matches: matches}
	if res.Matches == nil {
		res.Matches = []Match{}
	}
	if len(matches) > 0 && matches[0].Verdict != Weak {
		res.Verdict = matches[0].Verdict
	}
	return res
}

func (x *Index) score(q *query, i int, t Tuning) (Match, bool) {
	s := &x.lib.Scenes[i]
	var chips []Chip
	var total float64
	strong := map[string]bool{} // kinds of solid evidence
	add := func(points float64, c Chip) {
		total += points
		chips = append(chips, c)
	}

	if len(q.studios) > 0 {
		points, chip, solid := x.scoreStudio(q, s.StudioID, t)
		if chip.Text != "" {
			add(points, chip)
		}
		if solid {
			strong["studio"] = true
		}
	}

	// performers, best first; each further one is worth less
	type scored struct {
		points float64
		chip   Chip
		solid  bool
	}
	var perfs []scored
	for _, id := range s.PerformerIDs {
		h, ok := q.perfs[id]
		p := x.performers[id]
		if !ok || p == nil {
			continue
		}
		points, text, tone := t.Get("performer"), p.Name, Good
		if h.alias {
			points, text = t.Get("alias"), fmt.Sprintf("%s (alias %s)", p.Name, h.as)
		}
		switch h.kind {
		case byFirstName:
			points, text, tone = t.Get("firstName"), p.Name+" (first name only)", Partial
		case byOneWord:
			points *= t.Get("singleWord")
			tone = Partial
		}
		if h.typo {
			points *= 0.85
			text += " (spelling)"
			tone = Partial
		}
		perfs = append(perfs, scored{points, Chip{"performer", tone, text}, h.kind == byName})
	}
	slices.SortStableFunc(perfs, func(a, b scored) int { return cmp.Compare(b.points, a.points) })
	share, firstOnly := 1.0, false
	for _, p := range perfs {
		// one first name can fit several of a scene's performers: count it once
		if p.chip.Tone == Partial && strings.HasSuffix(p.chip.Text, "(first name only)") {
			if firstOnly {
				continue
			}
			firstOnly = true
		}
		add(p.points*share, p.chip)
		share *= t.Get("extraPerformer")
		if p.solid {
			strong["performer"] = true
		}
	}

	dateOff := math.MaxInt32
	if len(q.dates) > 0 {
		d, err := time.Parse("2006-01-02", s.Date)
		if err != nil {
			chips = append(chips, Chip{"date", Miss, "scene has no date"})
		} else {
			for _, want := range q.dates {
				dateOff = min(dateOff, int(math.Abs(d.Sub(want).Hours()/24)+0.5))
			}
			switch {
			case dateOff == 0:
				add(t.Get("date"), Chip{"date", Good, "same date"})
				strong["date"] = true
			case float64(dateOff) <= t.Get("nearDays"):
				add(t.Get("dateNear"), Chip{"date", Partial, "date " + days(dateOff) + " off"})
				strong["date"] = true
			case dateOff <= 31:
				add(t.Get("dateMonth"), Chip{"date", Partial, "date " + days(dateOff) + " off"})
			default:
				chips = append(chips, Chip{"date", Miss, "date " + days(dateOff) + " off"})
			}
		}
	}

	if s.Code != "" {
		ws := nameWords(s.Code)
		code := strings.Join(ws, "")
		if len(code) >= 5 && strings.ContainsAny(code, "0123456789") && hasRun(q.words, code) {
			add(t.Get("code"), Chip{"code", Good, "code " + s.Code})
			strong["code"], strong["studio"] = true, true
		}
	}

	title, titleWords := x.scoreTitle(q, i, t)
	file, fileWords := x.scoreFile(q, i, t)
	points, chip := title*t.Get("title"), Chip{Kind: "title", Text: "title: " + titleWords}
	if f := file * t.Get("fileName") * t.Get("title"); f > points {
		points, chip = f, Chip{Kind: "file", Text: "file name: " + fileWords}
	}
	if points >= 1 {
		chip.Tone = Partial
		if title >= 0.75 {
			chip.Tone = Good
			strong["title"] = true
		}
		add(points, chip)
	}

	if total <= 0 || total < t.Get("showFloor") {
		return Match{}, false
	}
	m := Match{
		SceneID: s.ID, Title: s.Title, Date: s.Date, Score: math.Round(total*10) / 10,
		Performers: []string{}, Chips: chips, dateOff: dateOff,
	}
	if st := x.studios[s.StudioID]; st != nil {
		m.Studio = st.Name
	}
	for _, id := range s.PerformerIDs {
		if p := x.performers[id]; p != nil {
			m.Performers = append(m.Performers, p.Name)
		}
	}
	if len(s.Files) > 0 {
		f := s.Files[0]
		m.File, m.Size, m.Height = f.Basename, f.Size, f.Height
	}
	switch {
	case total >= t.Get("veryLikely") && certain(strong, chips):
		m.Verdict = VeryLikely
	case total >= t.Get("maybe"):
		m.Verdict = Maybe
	default:
		m.Verdict = Weak
	}
	m.Percent, m.Hits = percent(total, t), x.hits(q, s, &m)
	return m, true
}

// certain: points alone aren't enough for "very likely". It takes two solid
// kinds of evidence, one of them saying which scene (its date, title or code),
// since a studio and its performers fit many; and where the input's studio or
// date says otherwise, the title and two more must agree.
func certain(strong map[string]bool, chips []Chip) bool {
	if strong["code"] {
		return true
	}
	conflicts := 0
	for _, c := range chips {
		if c.Tone == Miss && (c.Kind == "date" || c.Kind == "studio") {
			conflicts++
		}
	}
	switch conflicts {
	case 0:
		return len(strong) >= 2 && (strong["date"] || strong["title"])
	case 1:
		return len(strong) >= 3 && strong["title"]
	}
	return false
}

func days(n int) string {
	switch {
	case n == 1:
		return "1 day"
	case n < 90:
		return fmt.Sprintf("%d days", n)
	case n < 730:
		return fmt.Sprintf("%d months", n/30)
	}
	return fmt.Sprintf("%d years", n/365)
}

// hasRun: some run of words, joined, is key.
func hasRun(ws []string, key string) bool {
	for i := range ws {
		joined := ""
		for j := i; j < len(ws) && len(joined) < len(key); j++ {
			joined += ws[j]
		}
		if joined == key {
			return true
		}
	}
	return false
}

func (x *Index) ancestors(id int) []int {
	var out []int
	for s := x.studios[id]; s != nil && s.ParentID != 0 && len(out) < 10; s = x.studios[s.ParentID] {
		out = append(out, s.ParentID)
	}
	return out
}

// scoreStudio is how the scene's studio relates to the ones in the input.
func (x *Index) scoreStudio(q *query, id int, t Tuning) (float64, Chip, bool) {
	st := x.studios[id]
	if st == nil {
		return 0, Chip{"studio", Miss, "scene has no studio"}, false
	}
	var best float64
	var chip Chip
	var solid bool
	try := func(hit studioHit, weight float64, text string, tone string) {
		share := hit.quality
		if hit.partial {
			share = t.Get("studioPartial")
			text += " (partial name)"
			tone = Partial
		} else if share < 1 {
			tone = Partial
		}
		p := share * weight
		if hit.first {
			p += t.Get("studioFirst")
		}
		if p > best {
			best, chip, solid = p, Chip{"studio", tone, text}, share >= 0.7 && weight > t.Get("studioSister")
		}
	}
	if h, ok := q.studios[id]; ok {
		try(h, t.Get("studio"), st.Name, Good)
	}
	// the input named a parent of the scene's studio
	for _, a := range x.ancestors(id) {
		if h, ok := q.studios[a]; ok {
			try(h, t.Get("studioFamily"), fmt.Sprintf("%s, a sub-studio of %s", st.Name, x.studios[a].Name), Good)
		}
	}
	for other, h := range q.studios {
		if slices.Contains(x.ancestors(other), id) {
			// the input named a sub-studio of the scene's studio
			try(h, t.Get("studioFamily"), fmt.Sprintf("%s, parent of %s", st.Name, x.studios[other].Name), Good)
		} else if o := x.studios[other]; o != nil && other != id && st.ParentID != 0 && o.ParentID == st.ParentID {
			try(h, t.Get("studioSister"), fmt.Sprintf("%s, sister of %s", st.Name, o.Name), Partial)
		}
	}
	if chip.Text == "" {
		for _, h := range q.studios {
			if h.quality >= 0.9 {
				return 0, Chip{"studio", Miss, "other studio: " + st.Name}, false
			}
		}
	}
	return best, chip, solid
}

// overlap is the rarity-weighted share of the input's other words found in have,
// a typo counting for a little less, and the words found, rarest first.
func (x *Index) overlap(q *query, have map[string]bool) (matched, all float64, found []string) {
	weights := map[string]float64{}
	for _, w := range q.leftover {
		weight, hit := x.weight(w), have[w]
		for _, other := range q.typos[w] {
			if !hit && have[other] {
				weight, hit = 0.8*x.weight(other), true
			}
		}
		all += weight
		if hit {
			matched += weight
			found = append(found, q.spelled[w])
			weights[q.spelled[w]] = weight
		}
	}
	slices.SortStableFunc(found, func(a, b string) int { return cmp.Compare(weights[b], weights[a]) })
	return matched, all, found
}

func shown(found []string) string {
	if len(found) > 4 {
		return strings.Join(found[:4], ", ") + ", …"
	}
	return strings.Join(found, ", ")
}

// scoreTitle is 0 to 1: how much of the input's other words and of the scene's
// title they share, less when only common words do. The whole title appearing in
// the input is 1. Titles are often reworded, so this only ever adds: words that
// don't match cost a scene nothing but their share of these points.
func (x *Index) scoreTitle(q *query, i int, t Tuning) (float64, string) {
	title := x.titles[i]
	if len(title) == 0 {
		return 0, ""
	}
	if p := x.phrase[i]; len(title) >= 2 && containsSeq(q.words, p) {
		var sum float64
		for w := range title {
			sum += x.weight(w)
		}
		return min(1, sum/t.Get("rareWords")), "all of it"
	}
	matched, input, found := x.overlap(q, title)
	if matched == 0 {
		return 0, ""
	}
	// the scene's performers' names in its title aren't title words to find
	names := map[string]bool{}
	for _, id := range x.lib.Scenes[i].PerformerIDs {
		if p := x.performers[id]; p != nil {
			if h, ok := q.perfs[id]; ok && h.kind != byFirstName {
				for _, w := range stems(nameWords(p.Name)) {
					names[w] = true
				}
			}
		}
	}
	var whole float64
	for w := range title {
		if !names[w] {
			whole += x.weight(w)
		}
	}
	// whichever of the two is covered better counts more: a shortened title and
	// a padded one both still match
	a, b := matched/input, min(1, matched/max(whole, 0.001))
	share := 0.65*max(a, b) + 0.35*min(a, b)
	return share * min(1, matched/t.Get("rareWords")), shown(found)
}

func (x *Index) scoreFile(q *query, i int, t Tuning) (float64, string) {
	matched, input, found := x.overlap(q, x.files[i])
	if matched == 0 {
		return 0, ""
	}
	return matched / input * min(1, matched/t.Get("rareWords")), shown(found)
}

func containsSeq(ws, seq []string) bool {
	seq = slices.DeleteFunc(slices.Clone(seq), isNoise)
	if len(seq) == 0 {
		return false
	}
	for i := 0; i+len(seq) <= len(ws); i++ {
		if slices.Equal(ws[i:i+len(seq)], seq) {
			return true
		}
	}
	return false
}

func (x *Index) understood(q *query) Understood {
	u := Understood{Studios: []string{}, Performers: []string{}, Dates: []string{}, Words: []string{}}
	for _, s := range q.leftover {
		u.Words = append(u.Words, q.spelled[s])
	}
	for _, d := range q.dates {
		u.Dates = append(u.Dates, d.Format("2006-01-02"))
	}
	// only the surest readings: partial names can fit dozens of studios
	var best float64
	for _, h := range q.studios {
		best = max(best, h.quality)
	}
	for id, h := range q.studios {
		if h.quality >= min(best, 1) {
			u.Studios = append(u.Studios, x.studios[id].Name)
		}
	}
	for id, h := range q.perfs {
		if h.kind != byFirstName {
			name := x.performers[id].Name
			if h.alias {
				name += " (alias " + h.as + ")"
			}
			u.Performers = append(u.Performers, name)
		}
	}
	slices.Sort(u.Studios)
	slices.Sort(u.Performers)
	u.Studios = u.Studios[:min(len(u.Studios), 6)]
	u.Performers = u.Performers[:min(len(u.Performers), 8)]
	return u
}
