package match

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var (
	domainSuffix = regexp.MustCompile(`\.(com|net|org|tv)\b`)
	resolution   = regexp.MustCompile(`^(\d{3,4}p|[2-8]k|\d{2,3}fps)$`)
)

var noiseWords = wordSet("xxx uhd fhd qhd hd sd x264 x265 h264 h265 hevc avc aac mp4 mkv avi wmv mov m4v " +
	"web dl webdl webrip rip bluray dvdrip hdr 10bit torrent www")

var stopWords = wordSet("a an the and or with of in on to for from at by is are be it its my me i " +
	"he she her his him they them you your we our some this that as so up out get gets got has have")

func wordSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// fold lower-cases and drops accents and apostrophes.
func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.Is(unicode.Mn, r) || r == '\'' || r == '’' {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// words splits a string into folded letter-and-digit runs.
func words(s string) []string {
	return strings.FieldsFunc(fold(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// nameWords are a studio's or performer's name as words, without a domain ending.
func nameWords(s string) []string {
	return words(domainSuffix.ReplaceAllString(strings.ToLower(s), " "))
}

func isNoise(w string) bool { return noiseWords[w] || resolution.MatchString(w) }

// stem is a word without its plural or verb ending, so "dancing", "dances" and
// "danced" are one word.
func stem(w string) string {
	cut := func(end string, keep int) bool {
		if len(w)-len(end) >= keep && strings.HasSuffix(w, end) {
			w = w[:len(w)-len(end)]
			return true
		}
		return false
	}
	switch {
	case cut("ies", 3):
		return w + "y"
	case cut("ing", 3), cut("ed", 3):
		// running → run
		if n := len(w); n > 3 && w[n-1] == w[n-2] && !strings.ContainsRune("aeiousl", rune(w[n-1])) {
			w = w[:n-1]
		}
	case !strings.HasSuffix(w, "ss"):
		cut("s", 3)
	}
	cut("e", 3)
	return w
}

// stems are the content words' stems.
func stems(ws []string) []string {
	out := contentWords(ws)
	for i := range out {
		out[i] = stem(out[i])
	}
	return out
}

// contentWords drops noise, stop words and single characters.
func contentWords(ws []string) []string {
	var out []string
	for _, w := range ws {
		if len(w) > 1 && !isNoise(w) && !stopWords[w] {
			out = append(out, w)
		}
	}
	return out
}

var months = map[string]int{
	"jan": 1, "january": 1, "feb": 2, "february": 2, "mar": 3, "march": 3, "apr": 4, "april": 4,
	"may": 5, "jun": 6, "june": 6, "jul": 7, "july": 7, "aug": 8, "august": 8, "sep": 9,
	"sept": 9, "september": 9, "oct": 10, "october": 10, "nov": 11, "november": 11,
	"dec": 12, "december": 12,
}

func number(w string, length ...int) (int, bool) {
	ok := false
	for _, l := range length {
		ok = ok || len(w) == l
	}
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(w)
	return n, err == nil && n >= 0
}

func date(y, m, d int) (time.Time, bool) {
	if y < 100 {
		y += 2000
	}
	if y < 1980 || y > time.Now().Year()+1 || m < 1 || m > 12 || d < 1 {
		return time.Time{}, false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return t, t.Day() == d
}

// readings are the valid dates among the given (y, m, d) orders.
func readings(orders ...[3]int) []time.Time {
	var out []time.Time
	for _, o := range orders {
		if t, ok := date(o[0], o[1], o[2]); ok && (len(out) == 0 || !out[0].Equal(t)) {
			out = append(out, t)
		}
	}
	return out
}

// dateAt reads a date starting at ws[i]: every plausible reading, and how many
// words it took.
func dateAt(ws []string, i int) ([]time.Time, int) {
	// compact: YYYYMMDD, DDMMYYYY, YYMMDD
	if n, ok := number(ws[i], 8); ok {
		if r := readings([3]int{n / 10000, n / 100 % 100, n % 100}); r != nil {
			return r, 1
		}
		if r := readings([3]int{n % 10000, n / 10000 % 100, n / 1000000}); r != nil {
			return r, 1
		}
	}
	if n, ok := number(ws[i], 6); ok {
		if r := readings([3]int{n / 10000, n / 100 % 100, n % 100}); r != nil {
			return r, 1
		}
	}
	if i+2 >= len(ws) {
		return nil, 0
	}
	a, b, c := ws[i], ws[i+1], ws[i+2]
	// YYYY MM DD
	if y, ok := number(a, 4); ok {
		m, ok1 := number(b, 1, 2)
		d, ok2 := number(c, 1, 2)
		if ok1 && ok2 {
			if r := readings([3]int{y, m, d}, [3]int{y, d, m}); r != nil {
				return r[:1], 3
			}
		}
	}
	// DD MM YYYY, MM DD YYYY
	if y, ok := number(c, 4); ok {
		x, ok1 := number(a, 1, 2)
		z, ok2 := number(b, 1, 2)
		if ok1 && ok2 {
			if r := readings([3]int{y, z, x}, [3]int{y, x, z}); r != nil {
				return r, 3
			}
		}
		if m := months[b]; m > 0 && ok1 {
			if r := readings([3]int{y, m, x}); r != nil {
				return r, 3
			}
		}
		if m := months[a]; m > 0 && ok2 {
			if r := readings([3]int{y, m, z}); r != nil {
				return r, 3
			}
		}
	}
	// YY MM DD; the other orders only when that isn't a date
	x, ok1 := number(a, 2)
	y, ok2 := number(b, 2)
	z, ok3 := number(c, 2)
	if ok1 && ok2 && ok3 {
		if r := readings([3]int{x, y, z}); r != nil {
			return r, 3
		}
		if r := readings([3]int{z, y, x}, [3]int{z, x, y}); r != nil {
			return r, 3
		}
	}
	return nil, 0
}

// oneEdit: a and b differ by one typo (a character added, dropped, changed, or
// two neighbours swapped).
func oneEdit(a, b string) bool {
	if a == b {
		return false
	}
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	i := 0
	for i < len(a) && a[i] == b[i] {
		i++
	}
	if len(a) < len(b) {
		return a[i:] == b[i+1:]
	}
	if a[i+1:] == b[i+1:] {
		return true
	}
	return i+1 < len(a) && a[i] == b[i+1] && a[i+1] == b[i] && a[i+2:] == b[i+2:]
}
