package match

import (
	"regexp"
	"slices"
	"strings"
	"time"
)

// query is what was recognized in the input.
type query struct {
	words    []string // everything but dates and noise, in order
	dates    []time.Time
	studios  map[int]studioHit
	perfs    map[int]perfHit
	leftover []string            // content words no studio or full name used, stemmed
	spelled  map[string]string   // stem → as typed
	typos    map[string][]string // stem the library lacks → ones one typo away
}

type studioHit struct {
	quality float64 // 1: the whole name; less: found loosely or partly
	partial bool
	first   bool // the input starts with it
}

type perfKind int

const (
	byFirstName perfKind = iota
	byOneWord
	byName
)

type perfHit struct {
	kind  perfKind
	alias bool
	typo  bool
	as    string // the alias, or the first name, that matched
}

const maxRun = 4

var (
	// brackets and separators that set a studio apart, when there are any
	bracketed = regexp.MustCompile(`\[([^\]]*)\]|\(([^)]*)\)|\{([^}]*)\}`)
	listSplit = regexp.MustCompile(`[/|,+&]| and `)
)

// tokenize is the input's words without dates and noise, and the dates.
func tokenize(s string) ([]string, []time.Time, int) {
	all := words(domainSuffix.ReplaceAllString(strings.ToLower(s), " "))
	var out []string
	var dates []time.Time
	beforeDate := -1
	for i := 0; i < len(all); {
		if r, n := dateAt(all, i); n > 0 {
			if beforeDate < 0 {
				beforeDate = len(out)
			}
			dates = append(dates, r...)
			i += n
			continue
		}
		if !isNoise(all[i]) {
			out = append(out, all[i])
		}
		i++
	}
	return out, dates, beforeDate
}

func (x *Index) parse(input string) *query {
	q := &query{studios: map[int]studioHit{}, perfs: map[int]perfHit{}}
	var beforeDate int
	q.words, q.dates, beforeDate = tokenize(input)
	used := make([]bool, len(q.words))

	x.findStudios(q, input, beforeDate, used)
	x.findPerformers(q, used)

	for i, w := range q.words {
		if !used[i] {
			q.leftover = append(q.leftover, w)
		}
	}
	q.spelled, q.typos = map[string]string{}, map[string][]string{}
	typed := contentWords(q.leftover)
	q.leftover = nil
	for _, w := range typed {
		s := stem(w)
		if _, seen := q.spelled[s]; seen {
			continue
		}
		q.spelled[s] = w
		q.leftover = append(q.leftover, s)
		if _, known := x.idf[s]; !known && len(s) >= 5 {
			for other := range x.idf {
				if oneEdit(s, other) {
					q.typos[s] = append(q.typos[s], other)
				}
			}
		}
	}
	return q
}

// segments are the parts of the input likely to be a studio on their own: each
// bracketed part (split at "/" and the like), and a short run before the date.
func segments(input string, words []string, beforeDate int) [][]string {
	var out [][]string
	for _, m := range bracketed.FindAllStringSubmatch(input, -1) {
		inner := m[1] + m[2] + m[3]
		whole, _, _ := tokenize(inner)
		if len(whole) == 0 {
			continue
		}
		out = append(out, whole)
		if parts := listSplit.Split(inner, -1); len(parts) > 1 {
			for _, p := range parts {
				if ws, _, _ := tokenize(p); len(ws) > 0 {
					out = append(out, ws)
				}
			}
		}
	}
	for n := 1; n <= beforeDate && beforeDate <= maxRun; n++ {
		out = append(out, words[:n])
	}
	return out
}

func (x *Index) findStudios(q *query, input string, beforeDate int, used []bool) {
	add := func(ids []int, hit studioHit) {
		for _, id := range ids {
			old := q.studios[id]
			first := old.first || hit.first
			if hit.quality > old.quality {
				old = hit
			}
			old.first = first
			q.studios[id] = old
		}
	}
	// opens: these words are how the input starts
	opens := func(key string) bool { return key != "" && hasPrefixRun(q.words, key) }
	// whole segments, exactly, with a typo, or partly
	segmentKeys := map[string]bool{}
	for _, seg := range segments(input, q.words, beforeDate) {
		key := strings.Join(seg, "")
		segmentKeys[key] = true
		if ids := x.studioKeys[key]; ids != nil {
			add(ids, studioHit{quality: 1, first: opens(key)})
			continue
		}
		x.looseStudios(key, opens(key), add)
	}
	// runs of words anywhere that are a studio's name
	for n := maxRun; n >= 1; n-- {
		for i := 0; i+n <= len(q.words); i++ {
			key := strings.Join(q.words[i:i+n], "")
			ids := x.studioKeys[key]
			if ids == nil || slices.Contains(used[i:i+n], true) {
				continue
			}
			// a short single word in the middle of a name may just be a word
			sure := segmentKeys[key] || i == 0 || n > 1 || len(key) >= 8
			if !sure {
				if len(key) >= 5 {
					add(ids, studioHit{quality: 0.4})
				}
				continue
			}
			add(ids, studioHit{quality: 1, first: i == 0})
			for j := i; j < i+n; j++ {
				used[j] = true
			}
		}
	}
	x.tryOpening(q, add)
}

// looseStudios adds the studios key is a typo or a part of.
func (x *Index) looseStudios(key string, first bool, add func([]int, studioHit)) (found bool) {
	if len(key) < 4 {
		return false
	}
	for name, ids := range x.studioKeys {
		switch {
		case len(key) >= 7 && len(name) >= 7 && oneEdit(key, name):
			add(ids, studioHit{quality: 0.9, first: first})
		case strings.HasPrefix(name, key), len(key) >= 6 && strings.Contains(name, key),
			len(name) >= 6 && strings.HasPrefix(key, name):
			add(ids, studioHit{quality: 0.7, partial: true, first: first})
		default:
			continue
		}
		found = true
	}
	return found
}

// tryOpening reads the first words as a studio, loosely, when nothing else
// explains them: studios usually come first.
func (x *Index) tryOpening(q *query, add func([]int, studioHit)) {
	for _, h := range q.studios {
		if h.first {
			return
		}
	}
	// a performer's name first isn't a studio
	for n := 1; n <= min(maxRun, len(q.words)); n++ {
		if x.performerKeys[strings.Join(q.words[:n], "")] != nil {
			return
		}
	}
	for n := min(3, len(q.words)); n >= 1; n-- {
		if x.looseStudios(strings.Join(q.words[:n], ""), true, add) {
			return
		}
	}
}

// hasPrefixRun: ws starts with words that join to key.
func hasPrefixRun(ws []string, key string) bool {
	joined := ""
	for _, w := range ws {
		if len(joined) >= len(key) {
			break
		}
		joined += w
	}
	return joined == key
}

func (x *Index) findPerformers(q *query, used []bool) {
	taken := slices.Clone(used)
	add := func(id int, h perfHit) {
		old, ok := q.perfs[id]
		if !ok || h.kind > old.kind || (h.kind == old.kind && old.alias && !h.alias) {
			q.perfs[id] = h
		}
	}
	mark := func(i, n int) {
		for j := i; j < i+n; j++ {
			taken[j], used[j] = true, true
		}
	}
	hit := func(k performerKey, typo bool) {
		h := perfHit{kind: byName, alias: k.alias, typo: typo}
		if k.words == 1 {
			h.kind = byOneWord
		}
		if k.alias {
			h.as = k.name
		}
		add(k.id, h)
	}
	// whole names, longest first
	for n := maxRun; n >= 1; n-- {
		var found [][2]int
		for i := 0; i+n <= len(q.words); i++ {
			if slices.Contains(taken[i:i+n], true) || (n == 1 && stopWords[q.words[i]]) {
				continue
			}
			key := strings.Join(q.words[i:i+n], "")
			for _, k := range x.performerKeys[key] {
				// a one-word name of three letters or fewer is too likely a word
				if k.words == 1 && len(key) < 4 {
					continue
				}
				hit(k, false)
				found = append(found, [2]int{i, n})
			}
		}
		for _, f := range found {
			mark(f[0], f[1])
		}
	}
	// full names with one typo, in the words nothing else explained
	for n := 3; n >= 2; n-- {
		for i := 0; i+n <= len(q.words); i++ {
			if slices.Contains(taken[i:i+n], true) {
				continue
			}
			key := strings.Join(q.words[i:i+n], "")
			if len(key) < 8 {
				continue
			}
			matched := false
			for name, keys := range x.performerKeys {
				if !oneEdit(key, name) {
					continue
				}
				for _, k := range keys {
					if k.words > 1 {
						hit(k, true)
						matched = true
					}
				}
			}
			if matched {
				mark(i, n)
			}
		}
	}
	for i, w := range q.words {
		if !taken[i] && !stopWords[w] {
			for _, id := range x.firstNames[w] {
				add(id, perfHit{kind: byFirstName, as: w})
			}
		}
	}
}
