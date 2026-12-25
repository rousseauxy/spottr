package library

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

const refreshEvery = 15 * time.Minute

// Library answers "do we have this?" from a copy of the Radarr and Sonarr libraries, fetched in
// the background, so a page never waits for them.
type Library struct {
	radarr, sonarr source
	log            *slog.Logger
	films          atomic.Pointer[map[string]string] // "title|year" -> the film as Radarr names it
	series         atomic.Pointer[map[string]*show]
}

type source struct{ url, key string }

type show struct {
	title string
	have  map[[2]int]bool // season, episode -> has a file; only episodes that have aired
}

// New returns nil when neither Radarr nor Sonarr is configured; a nil Library has nothing.
func New(radarrURL, radarrKey, sonarrURL, sonarrKey string, log *slog.Logger) *Library {
	if radarrURL == "" && sonarrURL == "" {
		return nil
	}
	return &Library{
		radarr: source{strings.TrimRight(radarrURL, "/"), radarrKey},
		sonarr: source{strings.TrimRight(sonarrURL, "/"), sonarrKey},
		log:    log,
	}
}

// Start keeps the copy fresh until ctx is cancelled. When a fetch fails the last copy stays.
func (l *Library) Start(ctx context.Context) {
	if l == nil {
		return
	}
	for {
		if l.radarr.url != "" {
			if err := l.loadFilms(ctx); err != nil {
				l.log.Warn("Radarr library not read", "err", err)
			}
		}
		if l.sonarr.url != "" {
			if err := l.loadSeries(ctx); err != nil {
				l.log.Warn("Sonarr library not read", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(refreshEvery):
		}
	}
}

type title struct {
	Title string `json:"title"`
}

// names adds the names of an item to compare with. An alternative title of one or two characters
// says nothing about a release.
func names(main []string, alt []title) [][]string {
	var out [][]string
	for _, m := range main {
		if w := words(m); len(w) > 0 {
			out = append(out, w)
		}
	}
	for _, a := range alt {
		if w := words(a.Title); len(key(w)) > 2 {
			out = append(out, w)
		}
	}
	return out
}

func (l *Library) loadFilms(ctx context.Context) error {
	var movies []struct {
		Title           string  `json:"title"`
		OriginalTitle   string  `json:"originalTitle"`
		Year            int     `json:"year"`
		HasFile         bool    `json:"hasFile"`
		AlternateTitles []title `json:"alternateTitles"`
	}
	if err := l.radarr.get(ctx, "/api/v3/movie", &movies); err != nil {
		return err
	}
	films := map[string]string{}
	for _, m := range movies {
		if !m.HasFile {
			continue
		}
		for _, n := range names([]string{m.Title, m.OriginalTitle}, m.AlternateTitles) {
			films[fmt.Sprintf("%s|%d", key(n), m.Year)] = fmt.Sprintf("%s (%d)", m.Title, m.Year)
		}
	}
	l.films.Store(&films)
	return nil
}

func (l *Library) loadSeries(ctx context.Context) error {
	var list []struct {
		ID              int     `json:"id"`
		Title           string  `json:"title"`
		AlternateTitles []title `json:"alternateTitles"`
		Statistics      struct {
			EpisodeFileCount int `json:"episodeFileCount"`
		} `json:"statistics"`
	}
	if err := l.sonarr.get(ctx, "/api/v3/series", &list); err != nil {
		return err
	}
	shows := map[string]*show{}
	for _, s := range list {
		if s.Statistics.EpisodeFileCount == 0 {
			continue
		}
		var eps []struct {
			Season  int       `json:"seasonNumber"`
			Episode int       `json:"episodeNumber"`
			Aired   time.Time `json:"airDateUtc"`
			HasFile bool      `json:"hasFile"`
		}
		if err := l.sonarr.get(ctx, fmt.Sprintf("/api/v3/episode?seriesId=%d", s.ID), &eps); err != nil {
			return err
		}
		sh := &show{title: s.Title, have: map[[2]int]bool{}}
		for _, e := range eps {
			if e.HasFile || !e.Aired.IsZero() && e.Aired.Before(time.Now()) {
				sh.have[[2]int{e.Season, e.Episode}] = e.HasFile
			}
		}
		for _, n := range names([]string{s.Title, yearSuffix.ReplaceAllString(s.Title, "")}, s.AlternateTitles) {
			shows[key(n)] = sh
		}
	}
	l.series.Store(&shows)
	return nil
}

func (s source) get(ctx context.Context, path string, into any) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Api-Key", s.key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: status %d", path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(into)
}

// Has returns the library's name for what a release holds, or "" when it is not there or the
// release name does not say clearly enough.
func (l *Library) Has(release string) string {
	if l == nil {
		return ""
	}
	w := words(release)
	if films := l.films.Load(); films != nil {
		for i := 1; i < len(w); i++ {
			if year(w[i]) == 0 {
				continue
			}
			if name := (*films)[key(w[:i])+"|"+w[i]]; name != "" {
				return name
			}
		}
	}
	if series := l.series.Load(); series != nil {
		// The longest title wins: "Dexter: Resurrection" is not "Dexter".
		for i := len(w) - 1; i > 0; i-- {
			if sh := (*series)[key(w[:i])]; sh != nil {
				if e, ok := parseEpisodes(w[i:]); ok && sh.holds(e) {
					return sh.title
				}
				return ""
			}
		}
	}
	return ""
}

func (s *show) holds(e episodes) bool {
	for _, n := range e.episodes {
		if !s.have[[2]int{e.season, n}] {
			return false
		}
	}
	for _, season := range e.seasons {
		found := false
		for k, has := range s.have {
			if k[0] != season {
				continue
			}
			if !has {
				return false
			}
			found = true
		}
		if !found {
			return false
		}
	}
	return len(e.episodes)+len(e.seasons) > 0
}
