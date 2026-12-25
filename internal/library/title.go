// Package library tells whether a spot is probably already in the Radarr or Sonarr library.
//
// The rules were measured on 2026-12-25 against 4,096 film spots and a library of 134 films: a
// title counts only when the spot starts with it and the right year follows directly. Finding the
// title anywhere in the name matched three times as many, nearly all wrong ("5.1" and "II" are
// alternative titles of films).
package library

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

var accents = strings.NewReplacer(
	"à", "a", "á", "a", "â", "a", "ã", "a", "ä", "a", "å", "a", "ç", "c", "è", "e", "é", "e", "ê", "e", "ë", "e",
	"ì", "i", "í", "i", "î", "i", "ï", "i", "ñ", "n", "ò", "o", "ó", "o", "ô", "o", "õ", "o", "ö", "o", "ø", "o",
	"ù", "u", "ú", "u", "û", "u", "ü", "u", "ý", "y", "ÿ", "y")

var roman = map[string]string{"ii": "2", "iii": "3", "iv": "4", "vi": "6", "vii": "7", "viii": "8"}

// words splits a title or release name into comparable words: lower case, no accents or
// punctuation, sequel numbers in digits.
func words(s string) []string {
	var b strings.Builder
	for _, r := range accents.Replace(strings.ToLower(s)) {
		switch {
		case r == '\'' || r == '’':
		case r == '&':
			b.WriteString(" and ")
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	out := strings.Fields(b.String())
	for i, w := range out {
		if d, ok := roman[w]; ok {
			out[i] = d
		}
	}
	return out
}

func key(w []string) string { return strings.Join(w, " ") }

func year(w string) int {
	if n, err := strconv.Atoi(w); err == nil && len(w) == 4 && n >= 1900 && n < 2100 {
		return n
	}
	return 0
}

var (
	yearSuffix  = regexp.MustCompile(`\s*\((\d{4}|[A-Z]{2})\)$`)
	seasonOnly  = regexp.MustCompile(`^s(\d{1,2})$`)
	episodeCode = regexp.MustCompile(`^s(\d{1,2})((?:e\d{1,3})+)$`)
	episodeNum  = regexp.MustCompile(`e(\d{1,3})`)
	number      = regexp.MustCompile(`^\d{1,2}$`)
)

// episodes is what a release name says it contains: whole seasons, or episodes of one season.
type episodes struct {
	seasons  []int
	season   int
	episodes []int
}

// parseEpisodes reads the part of a release name after the series title. ok is false when it does
// not clearly say which episodes it holds: then nothing is claimed.
func parseEpisodes(w []string) (e episodes, ok bool) {
	if len(w) > 0 && year(w[0]) != 0 {
		w = w[1:]
	}
	if len(w) == 0 {
		return e, false
	}
	if m := episodeCode.FindStringSubmatch(w[0]); m != nil {
		e.season, _ = strconv.Atoi(m[1])
		for _, n := range episodeNum.FindAllStringSubmatch(m[2], -1) {
			e.add(n[1])
		}
		// "S03E01 ... tm ... S03E07" and "S01E01 E08": a range, up to the last code in the name.
		for i, next := range w[1:] {
			m := episodeCode.FindStringSubmatch(next)
			if m == nil && i == 0 && episodeNum.MatchString(next) && len(next) <= 4 {
				m = []string{"", strconv.Itoa(e.season), next}
			}
			if m == nil {
				continue
			}
			if s, _ := strconv.Atoi(m[1]); s != e.season {
				return e, false
			}
			last := episodeNum.FindAllStringSubmatch(m[2], -1)
			e.through(last[len(last)-1][1])
		}
		return e, true
	}

	var rest []string
	if m := seasonOnly.FindStringSubmatch(w[0]); m != nil {
		e.season, _ = strconv.Atoi(m[1])
		rest = w[1:]
	} else if (w[0] == "season" || w[0] == "seizoen") && len(w) > 1 && number.MatchString(w[1]) {
		e.season, _ = strconv.Atoi(w[1])
		rest = w[2:]
	} else {
		return e, false
	}
	if len(rest) == 0 {
		e.seasons = []int{e.season}
		return e, true
	}
	// "S01-S03"
	if m := seasonOnly.FindStringSubmatch(rest[0]); m != nil {
		last, _ := strconv.Atoi(m[1])
		for s := e.season; s <= last; s++ {
			e.seasons = append(e.seasons, s)
		}
		return e, len(e.seasons) > 0
	}
	// "Season 1 E04", "Season 1 E01-E08"
	if m := episodeNum.FindStringSubmatch(rest[0]); m != nil && m[0] == rest[0] {
		e.add(m[1])
		if len(rest) > 1 {
			if m := episodeNum.FindStringSubmatch(rest[1]); m != nil && m[0] == rest[1] {
				e.through(m[1])
			}
		}
		return e, true
	}
	// "Seizoen 3 Aflevering 1", "S2 Afl 3-4-5"
	switch rest[0] {
	case "afl", "aflevering", "afleveringen", "episode", "ep":
		for _, n := range rest[1:] {
			if !number.MatchString(n) {
				break
			}
			e.add(n)
		}
		return e, len(e.episodes) > 0
	}
	e.seasons = []int{e.season}
	return e, true
}

func (e *episodes) add(s string) {
	n, _ := strconv.Atoi(s)
	e.episodes = append(e.episodes, n)
}

func (e *episodes) through(s string) {
	last, _ := strconv.Atoi(s)
	for n := e.episodes[len(e.episodes)-1] + 1; n <= last; n++ {
		e.episodes = append(e.episodes, n)
	}
}
