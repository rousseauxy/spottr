package library

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
)

func testLibrary(t *testing.T) *Library {
	t.Helper()
	answers := map[string]string{
		"/api/v3/movie": `[
			{"title":"Dolittle","year":2020,"hasFile":true},
			{"title":"The Creator","year":2023,"hasFile":true},
			{"title":"Resident Evil","year":2026,"hasFile":true},
			{"title":"Toy Story 5","year":2026,"hasFile":false},
			{"title":"Runner","year":2026,"hasFile":true},
			{"title":"Minions & Monsters","year":2026,"hasFile":true,"alternateTitles":[{"title":"5.1"},{"title":"II"}]},
			{"title":"Dune: Part Two","year":2024,"hasFile":true,"alternateTitles":[{"title":"Dune: Part II"}]},
			{"title":"2012","year":2009,"hasFile":true}]`,
		"/api/v3/series": `[
			{"id":1,"title":"Nonkels","statistics":{"episodeFileCount":4}},
			{"id":2,"title":"The Magicians (2015)","statistics":{"episodeFileCount":1}},
			{"id":3,"title":"Dexter","statistics":{"episodeFileCount":1}},
			{"id":4,"title":"Dexter: Resurrection","statistics":{"episodeFileCount":1}},
			{"id":5,"title":"Ted Lasso","statistics":{"episodeFileCount":0}}]`,
		"1": `[{"seasonNumber":1,"episodeNumber":1,"airDateUtc":"2022-01-01T00:00:00Z","hasFile":true},
			{"seasonNumber":1,"episodeNumber":2,"airDateUtc":"2022-01-08T00:00:00Z","hasFile":true},
			{"seasonNumber":1,"episodeNumber":3,"airDateUtc":"2099-01-08T00:00:00Z","hasFile":false},
			{"seasonNumber":2,"episodeNumber":1,"airDateUtc":"2023-01-01T00:00:00Z","hasFile":true},
			{"seasonNumber":2,"episodeNumber":2,"airDateUtc":"2023-01-08T00:00:00Z","hasFile":true},
			{"seasonNumber":2,"episodeNumber":3,"airDateUtc":"2023-01-15T00:00:00Z","hasFile":false}]`,
		"2": `[{"seasonNumber":1,"episodeNumber":1,"airDateUtc":"2015-01-01T00:00:00Z","hasFile":true}]`,
		"3": `[{"seasonNumber":1,"episodeNumber":1,"airDateUtc":"2006-01-01T00:00:00Z","hasFile":true}]`,
		"4": `[{"seasonNumber":2,"episodeNumber":1,"airDateUtc":"2026-01-01T00:00:00Z","hasFile":true}]`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "k" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		name := r.URL.Path
		if id := r.URL.Query().Get("seriesId"); id != "" {
			name = id
		}
		_, _ = io.WriteString(w, answers[name])
	}))
	t.Cleanup(srv.Close)
	l := New(srv.URL+"/", "k", srv.URL, "k", slog.New(slog.DiscardHandler))
	if err := l.loadFilms(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := l.loadSeries(context.Background()); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestHas(t *testing.T) {
	l := testLibrary(t)
	for release, want := range map[string]string{
		// Films: the title first, its year right after it.
		"Dolittle 2020 1080p WEB-DL H264 AC3-EVO NL":              "Dolittle (2020)",
		"The.Creator.2023.2160p.UHD.BluRay.DD5.1.x265-THXSTRiKES": "The Creator (2023)",
		"Minions and Monsters 2026 DUTCH 2160p WEB h265-TRIPEL":   "Minions & Monsters (2026)",
		"Dune - Part 2 - 2024 - 1080p - x265 - NL + EN":           "Dune: Part Two (2024)",
		"2012 (2009) 1080p": "2012 (2009)",
		"Resident.Evil.2002.iNTERNAL.1080p.BluRay.x264-EwDp":  "", // another film
		"The.Runner.2026.2160p.AMZN.WEB-DL":                   "", // not "Runner"
		"Toy Story 5 (2026) BluRay 1080p":                     "", // in Radarr, without a file
		"Killing.Castro.2026.1080p.WEB-DL.HEVC.x265.5.1-BONE": "", // "5.1" is not a title
		"Practical.Magic.II.2026.2160p.AMZN.WEB-DL":           "",
		"Dolittle 1080p": "", // no year
		// Series: only when every episode named is there.
		"Nonkels S02E01 FLEMISH 1080p WEBRip H.264-NLSubs":     "Nonkels",
		"Nonkels S02E03 FLEMISH 1080p WEBRip H.264-NLSubs":     "",
		"Nonkels - Seizoen 1 - 1080p - Vlaams - NL Subs":       "Nonkels", // the third is not out yet
		"Nonkels.S02.FLEMISH.1080p.WEB.h264":                   "",
		"Nonkels S01-S02 1080p":                                "",
		"Nonkels.S02E01.FLEMISH.x tm Nonkels.S02E02.FLEMISH.x": "Nonkels",
		"Nonkels.S02E01.FLEMISH.x tm Nonkels.S02E03.FLEMISH.x": "",
		"Nonkels - Seizoen 2 Aflevering 1":                     "Nonkels",
		"Nonkels S2 ( Afl 1-2 )":                               "Nonkels",
		"Nonkels S2 ( Afl 2-3 )":                               "",
		"Nonkels (2022) Season 2 E01-E02 2160p":                "Nonkels",
		"Nonkels (2022) Season 2 E01-E03 2160p":                "",
		"Nonkels 1080p":                                        "", // does not say which
		"The Magicians S01E01 720p":                            "The Magicians (2015)",
		"Dexter.Resurrection.S01E01.1080p":                     "", // not Dexter S01E01
		"Dexter.Resurrection.S02E01.1080p":                     "Dexter: Resurrection",
		"Ted Lasso S04E08":                                     "",
		"Beestenbos is boos (1993-1997) TV-Rip 720p":           "",
	} {
		if got := l.Has(release); got != want {
			t.Errorf("Has(%q) = %q, want %q", release, got, want)
		}
	}
	if (*Library)(nil).Has("Dolittle 2020") != "" {
		t.Error("a nil library has something")
	}
}
