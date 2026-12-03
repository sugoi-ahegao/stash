package match

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Case is a made-up search for the test bench: Query should find SceneID. With
// SceneID 0 it should find nothing strongly, the scenes in Exclude being treated
// as missing.
type Case struct {
	Shape   string
	Query   string
	SceneID int
	Exclude []int
}

var (
	alnum      = regexp.MustCompile(`[\p{L}\p{N}]+`)
	plainAlias = regexp.MustCompile(`^[A-Za-z0-9 .'-]{4,}$`)
	filler     = strings.Fields("wild evening surprise lesson weekend special secret visit morning treat")
)

func squash(s string) string { return strings.Join(alnum.FindAllString(s, -1), "") }
func dotted(s string) string { return strings.Join(alnum.FindAllString(s, -1), ".") }

func partialName(s string) string {
	if w := strings.Fields(s); len(w) > 1 {
		return strings.Join(w[:len(w)-1], " ")
	}
	r := []rune(s)
	return string(r[:min(len(r), max(4, len(r)*65/100))])
}

type generator struct {
	x   *Index
	rng *rand.Rand
}

func (g generator) fill(n int) []string {
	out := slices.Clone(filler)
	g.rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out[:n]
}

func (g generator) reworded(title string) string {
	all := alnum.FindAllString(title, -1)
	var keep []string
	for _, w := range all {
		if g.rng.Float64() < 0.65 {
			if len(w) > 3 && g.rng.Float64() < 0.3 {
				w += "s"
			}
			keep = append(keep, w)
		}
	}
	if len(keep) == 0 {
		keep = all[:min(1, len(all))]
	}
	g.rng.Shuffle(len(keep), func(i, j int) { keep[i], keep[j] = keep[j], keep[i] })
	return strings.Join(append(keep, g.fill(2)...), " ")
}

func (g generator) typo(s string) string {
	r := []rune(s)
	if len(r) >= 8 {
		i := 2 + g.rng.IntN(len(r)-4)
		r[i], r[i+1] = r[i+1], r[i]
	}
	return string(r)
}

// Generate makes searches in the shapes names come in, for n scenes picked at
// random (by seed) among those with a title, date, studio and performer.
func (x *Index) Generate(n int, seed uint64) []Case {
	g := generator{x, rand.New(rand.NewPCG(seed, 1))} //nolint:gosec // test data
	var pool []*Scene
	// scenes the named facts can't tell apart: same studio, date and performers
	twins := map[string][]int{}
	key := func(s *Scene) string {
		ids := slices.Clone(s.PerformerIDs)
		slices.Sort(ids)
		return fmt.Sprint(s.StudioID, s.Date, ids)
	}
	for i := range x.lib.Scenes {
		s := &x.lib.Scenes[i]
		twins[key(s)] = append(twins[key(s)], s.ID)
		if s.Title != "" && s.Date != "" && x.studios[s.StudioID] != nil && len(s.PerformerIDs) > 0 {
			pool = append(pool, s)
		}
	}
	slices.SortFunc(pool, func(a, b *Scene) int { return cmp.Compare(a.ID, b.ID) })
	g.rng.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	var out []Case
	for _, s := range pool[:min(n, len(pool))] {
		out = append(out, g.cases(s, twins[key(s)])...)
	}
	return out
}

func (g generator) cases(s *Scene, twins []int) []Case {
	d, err := time.Parse("2006-01-02", s.Date)
	if err != nil {
		return nil
	}
	x := g.x
	studio := x.studios[s.StudioID]
	var perfs []*Performer
	for _, id := range s.PerformerIDs {
		if p := x.performers[id]; p != nil {
			perfs = append(perfs, p)
		}
	}
	if len(perfs) == 0 {
		return nil
	}
	sn, p1, title := studio.Name, perfs[0].Name, s.Title
	two := p1
	if len(perfs) > 1 {
		two += " and " + perfs[1].Name
	}
	var alias, family string
	for _, p := range perfs {
		var ok []string
		for _, a := range p.Aliases {
			if plainAlias.MatchString(a) {
				ok = append(ok, a)
			}
		}
		if len(ok) > 0 {
			alias = ok[g.rng.IntN(len(ok))]
			break
		}
	}
	if parent := x.studios[studio.ParentID]; parent != nil {
		family = parent.Name
	} else if kids := x.children[studio.ID]; len(kids) > 0 {
		kids = slices.Sorted(slices.Values(kids))
		family = x.studios[kids[g.rng.IntN(len(kids))]].Name
	}
	other := x.lib.Studios[g.rng.IntN(len(x.lib.Studios))].Name
	full, yy := d.Format("2006.01.02"), d.Format("06.01.02")
	off := 40 + g.rng.IntN(360)
	if g.rng.IntN(2) == 0 {
		off = -off
	}
	first, _, spaced := strings.Cut(p1, " ")
	words := strings.Fields(title)

	var out []Case
	add := func(shape string, ok bool, query string) {
		if ok {
			out = append(out, Case{Shape: shape, Query: query, SceneID: s.ID})
		}
	}
	add("[Studio] Performer - Title (date)", true, fmt.Sprintf("[%s] %s - %s (%s)", sn, p1, title, full))
	add("[Studio.com] Alias - reworded title", alias != "", fmt.Sprintf("[%s.com] %s - %s", squash(sn), alias, g.reworded(title)))
	add("[Studio.com / Other.com] A and B, other title", true, fmt.Sprintf("[%s.com / %s.com] %s have some fun", squash(sn), squash(other), two))
	add("[Partial studio] Performer - [1080p] (YY.MM.DD)", true, fmt.Sprintf("[%s] %s - [1080p] (%s)", partialName(sn), p1, yy))
	add("[Parent or sub-studio] YY.MM.DD Performer [4k]", family != "", fmt.Sprintf("[%s] %s %s [4k]", family, yy, p1))
	add("Right, but the date is wrong", true, fmt.Sprintf("[%s] %s - %s (%s)", sn, p1, title, d.AddDate(0, 0, off).Format("2006.01.02")))
	add("Date one day off", true, fmt.Sprintf("[%s] %s (%s)", sn, p1, d.AddDate(0, 0, 1).Format("06.01.02")))
	add("studio.yy.mm.dd.performer.title.XXX", true, strings.ToLower(fmt.Sprintf("%s.%s.%s.%s.XXX.1080p.MP4-GRP", squash(sn), yy, dotted(p1), dotted(title))))
	add("studio.performer.title, no date", true, strings.ToLower(fmt.Sprintf("%s.%s.%s", dotted(sn), dotted(p1), dotted(title))))
	add("studio.performer.other.title", true, strings.ToLower(fmt.Sprintf("%s.%s.%s", dotted(sn), dotted(p1), strings.Join(g.fill(3), "."))))
	add("partialstudio.performer.date", true, strings.ToLower(fmt.Sprintf("%s.%s.%s", dotted(partialName(sn)), dotted(p1), yy)))
	add("studio.com.date.performer", true, strings.ToLower(fmt.Sprintf("%s.com.%s.%s", squash(sn), yy, dotted(p1))))
	add("parent or sub-studio.performer.date, no title", family != "", strings.ToLower(fmt.Sprintf("%s.%s.%s.2160p", squash(family), dotted(p1), full)))
	add("Parent or sub-studio, performer, date, other title", family != "", fmt.Sprintf("[%s] %s - %s (%s)", family, p1, strings.Join(g.fill(4), " "), full))
	add("Performer Studio date, no brackets", true, fmt.Sprintf("%s %s %s", p1, sn, d.Format("2 January 2006")))
	add("Alias and date only", alias != "", alias+" "+yy)
	add("First name, studio, date", spaced, fmt.Sprintf("[%s] %s (%s)", sn, first, yy))
	add("Studio, performer, shortened title", true, fmt.Sprintf("%s - %s - %s", sn, p1, strings.Join(words[:min(2, len(words))], " ")))
	add("Studio, performer, unrelated title, no date", true, fmt.Sprintf("[%s] %s - %s", sn, p1, strings.Join(g.fill(4), " ")))
	add("Typos in studio and performer, date", true, fmt.Sprintf("%s %s %s", g.typo(sn), g.typo(p1), yy))
	add("Performer - Title, no studio or date", true, p1+" - "+title)
	add("Title only", true, title)

	// as if the scene weren't in the library
	missing := func(shape, query string) {
		out = append(out, Case{Shape: shape, Query: query, Exclude: twins})
	}
	missing("Missing scene: [Studio] Performer - Title (date)", fmt.Sprintf("[%s] %s - %s (%s)", sn, p1, title, full))
	missing("Missing scene: studio.performer.date", strings.ToLower(fmt.Sprintf("%s.%s.%s", squash(sn), dotted(p1), yy)))
	return out
}
