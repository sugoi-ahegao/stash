package match

import (
	"math"
	"net/url"
	"strings"
)

type performerKey struct {
	id    int
	alias bool
	name  string // as the library spells it
	words int
}

// Index is a Library prepared for searching.
type Index struct {
	lib *Library

	studios    map[int]*Studio
	studioKeys map[string][]int // joined name words → studios
	children   map[int][]int

	performers    map[int]*Performer
	performerKeys map[string][]performerKey
	firstNames    map[string][]int

	titles []map[string]bool // content words, by scene
	phrase [][]string        // title words in order, by scene
	files  []map[string]bool
	idf    map[string]float64
	rare   float64 // a word no scene has
}

// NewIndex prepares lib.
func NewIndex(lib *Library) *Index {
	x := &Index{
		lib: lib, studios: map[int]*Studio{}, studioKeys: map[string][]int{}, children: map[int][]int{},
		performers: map[int]*Performer{}, performerKeys: map[string][]performerKey{},
		firstNames: map[string][]int{}, idf: map[string]float64{},
	}
	for i := range lib.Studios {
		s := &lib.Studios[i]
		x.studios[s.ID] = s
		if s.ParentID != 0 {
			x.children[s.ParentID] = append(x.children[s.ParentID], s.ID)
		}
		seen := map[string]bool{}
		for _, n := range append([]string{s.Name}, s.Aliases...) {
			key := strings.Join(nameWords(n), "")
			if len(key) > 1 && !seen[key] {
				seen[key] = true
				x.studioKeys[key] = append(x.studioKeys[key], s.ID)
			}
		}
	}
	for i := range lib.Performers {
		p := &lib.Performers[i]
		x.performers[p.ID] = p
		seen := map[string]bool{}
		for j, n := range append([]string{p.Name}, p.Aliases...) {
			ws := nameWords(n)
			key := strings.Join(ws, "")
			if len(key) < 3 || seen[key] {
				continue
			}
			seen[key] = true
			x.performerKeys[key] = append(x.performerKeys[key], performerKey{p.ID, j > 0, n, len(ws)})
			if j == 0 && len(ws) > 1 && len(ws[0]) >= 3 {
				x.firstNames[ws[0]] = append(x.firstNames[ws[0]], p.ID)
			}
		}
	}
	df := map[string]int{}
	for _, s := range lib.Scenes {
		ws := words(s.Title)
		title := toSet(stems(ws))
		file := map[string]bool{}
		for _, f := range s.Files {
			name := f.Basename
			if i := strings.LastIndexByte(name, '.'); i > 0 {
				name = name[:i]
			}
			for _, w := range stems(words(name)) {
				file[w] = true
			}
		}
		x.titles = append(x.titles, title)
		x.phrase = append(x.phrase, ws)
		x.files = append(x.files, file)
		for w := range title {
			df[w]++
		}
		for w := range file {
			if !title[w] {
				df[w]++
			}
		}
	}
	n := float64(len(lib.Scenes) + 1)
	x.rare = math.Log(n)
	for w, c := range df {
		x.idf[w] = math.Log(n / float64(c))
	}
	return x
}

func toSet(ws []string) map[string]bool {
	m := map[string]bool{}
	for _, w := range ws {
		m[w] = true
	}
	return m
}

func (x *Index) weight(w string) float64 {
	if v, ok := x.idf[w]; ok {
		return v
	}
	return x.rare
}

// HomeDomain is a studio URL's domain name without its ending, when the URL is
// the studio's own front page ("https://www.name.com/" → "name"), else "".
func HomeDomain(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), ".")
	if len(parts) != 2 {
		return ""
	}
	return parts[0]
}
