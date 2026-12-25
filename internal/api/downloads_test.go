package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/spottr/spottr/internal/auth"
	"github.com/spottr/spottr/internal/config"
	"github.com/spottr/spottr/internal/db"
	"github.com/spottr/spottr/internal/sabnzbd"
)

// fakeSAB answers the queue and history calls as SABnzbd 5.2.0 does: numbers of a queue item as text.
type fakeSAB struct{ queue, history, archive string }

func (f *fakeSAB) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	switch {
	case q.Get("mode") == "queue":
		_, _ = io.WriteString(w, `{"queue":{"status":"Downloading","paused":false,"noofslots":1,"slots":[`+f.queue+`]}}`)
	case q.Get("archive") == "1":
		_, _ = io.WriteString(w, `{"history":{"slots":[`+f.archive+`]}}`)
	default:
		_, _ = io.WriteString(w, `{"history":{"slots":[`+f.history+`]}}`)
	}
}

func downloadsHandler(t *testing.T, f *fakeSAB, spots ...db.Spot) *Handler {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	cfg := &config.Config{AuthMode: config.AuthModeProxy, SABHost: u.Hostname(), SABPort: port, MaxPageSize: 200, MaxOffset: 1000}
	database, err := db.Open(filepath.Join(t.TempDir(), "spottr.db"), 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := database.InsertSpots(context.Background(), spots); err != nil {
		t.Fatal(err)
	}
	return &Handler{cfg: cfg, db: database, sab: sabnzbd.New(cfg), log: slog.New(slog.DiscardHandler)}
}

func marks(t *testing.T, h *Handler) map[string]string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.listSpots(rec, httptest.NewRequest(http.MethodGet, "/v1/spots", nil))
	var res struct{ Spots []db.Spot }
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, s := range res.Spots {
		out[s.MessageID] = s.Download
	}
	return out
}

func TestDownloadStates(t *testing.T) {
	ctx := context.Background()
	long := "A very long title that goes on - and on - until it has more than eighty bytes in it (2026) 1080p"
	f := &fakeSAB{
		queue: `{"nzo_id":"q","filename":"Sent","status":"Downloading","mb":"1277.65","mbleft":"638.82","percentage":"50","timeleft":"0:01:00","cat":"*"}`,
		history: `{"nzo_id":"d","name":"Done","status":"Completed","bytes":100},
			{"nzo_id":"x","name":"Bad","status":"Failed","fail_message":"Repair failed"},
			{"nzo_id":"u","name":"Unpacking","status":"Extracting"},
			{"nzo_id":"s","name":"By: Sonarr S01E01","status":"Completed","bytes":2000},
			{"nzo_id":"l","name":"` + sanitizeFilename(long) + `","status":"Completed","bytes":5},
			{"nzo_id":"o","name":"Not a spot at all","status":"Completed","bytes":5}`,
	}
	now := time.Now()
	spot := func(id, title string, size int64) db.Spot {
		return db.Spot{MessageID: id, Title: title, Size: size, PostedAt: now}
	}
	h := downloadsHandler(t, f, spot("sent", "Sent", 1), spot("done", "Done", 1), spot("bad", "Bad", 1), spot("unpack", "Unpacking", 1),
		spot("small", "By Sonarr S01E01", 100), spot("big", "By Sonarr S01E01", 1900), spot("more", "By Sonarr S01E01 extra", 2000),
		spot("long", long, 5), spot("removed", "Removed", 1), spot("just", "Just sent", 1))
	for nzo, msg := range map[string]string{"q": "sent", "d": "done", "x": "bad", "u": "unpack", "r": "removed", "j": "just"} {
		if err := h.db.AddDownload(ctx, nzo, msg, db.DownloadSent, false); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.db.Exec(`UPDATE downloads SET created_at = created_at - 3600 WHERE nzo_id <> 'j'`); err != nil {
		t.Fatal(err)
	}
	if err := h.followDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"sent": "sent", "done": "done", "bad": "failed", "unpack": "sent", "small": "", "big": "done", "more": "",
		"long": "done", "removed": "gone", "just": "sent"}
	want["removed"] = "" // no longer marked
	for id, got := range marks(t, h) {
		if got != want[id] {
			t.Errorf("%s: %q, want %q", id, got, want[id])
		}
	}

	// A failed job that SABnzbd retries under the same id and finishes.
	f.history = `{"nzo_id":"x","name":"Bad","status":"Completed"}`
	if err := h.followDownloads(ctx); err != nil {
		t.Fatal(err)
	}
	if got := marks(t, h)["bad"]; got != "done" {
		t.Errorf("after a retry: %q", got)
	}
}

func TestListDownloads(t *testing.T) {
	f := &fakeSAB{
		queue:   `{"nzo_id":"q","filename":"Busy","status":"Downloading","mb":"1277.65","mbleft":"638.82","percentage":"50","timeleft":"0:01:00","cat":"*"}`,
		history: `{"nzo_id":"x","name":"Secret","status":"Failed","fail_message":"Repair failed","completed":9}`,
	}
	h := downloadsHandler(t, f, db.Spot{MessageID: "a", Title: "Busy", PostedAt: time.Now()},
		db.Spot{MessageID: "b", Title: "Secret", PostedAt: time.Now(), IsAdult: true})
	_ = h.db.AddDownload(context.Background(), "q", "a", db.DownloadSent, false)
	_ = h.db.AddDownload(context.Background(), "x", "b", db.DownloadSent, false)
	rec := httptest.NewRecorder()
	h.listDownloads(rec, httptest.NewRequest(http.MethodGet, "/v1/downloads", nil))
	var res struct{ Items []downloadItem }
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || len(res.Items) != 2 {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	if q := res.Items[0]; q.State != "queued" || q.Percent != 50 || q.SpotID != 1 || q.TimeLeft != "0:01:00" {
		t.Errorf("queued: %+v", q)
	}
	if x := res.Items[1]; x.State != "failed" || x.Detail != "Repair failed" || x.Name != "18+ spot" || x.SpotID != 0 {
		t.Errorf("failed: %+v", x)
	}
	if strings.Contains(rec.Body.String(), "Secret") {
		t.Error("an 18+ title is shown")
	}
}

// Browsing is open to anyone in AUTH_MODE=password; what was downloaded is not.
func TestMarksNeedSignIn(t *testing.T) {
	h := downloadsHandler(t, &fakeSAB{}, db.Spot{MessageID: "a", Title: "Busy", PostedAt: time.Now()})
	h.cfg.AuthMode = config.AuthModePassword
	h.sessions = auth.New(time.Hour)
	_ = h.db.AddDownload(context.Background(), "q", "a", db.DownloadDone, false)
	if got := marks(t, h)["a"]; got != "" {
		t.Errorf("signed out: %q", got)
	}
}
