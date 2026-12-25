package api

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/spottr/spottr/internal/auth"
	"github.com/spottr/spottr/internal/db"
	"github.com/spottr/spottr/internal/sabnzbd"
)

const (
	trackEvery   = time.Minute
	historyItems = 100
	// A job that SABnzbd has only just accepted can be missing from both its lists.
	goneAfter = 10 * time.Minute
)

// downloadTracker remembers in which state a finished job was looked at, so that a job that is no spot
// (a comic from elsewhere) is searched for once and not every minute.
type downloadTracker struct {
	mu     sync.Mutex
	looked map[string]string
}

// StartBackground follows the downloads and the libraries until ctx is cancelled.
func (h *Handler) StartBackground(ctx context.Context) {
	go h.library.Start(ctx)
	if h.sab == nil {
		return
	}
	go func() {
		// Once: what SABnzbd has archived. Its normal history follows every minute.
		if items, err := h.sab.History(1000, true); err == nil {
			h.track(ctx, items)
		}
		failing := false
		for {
			err := h.followDownloads(ctx)
			if err != nil && !failing && ctx.Err() == nil {
				h.log.Warn("downloads not followed", "err", err)
			}
			failing = err != nil
			select {
			case <-ctx.Done():
				return
			case <-time.After(trackEvery):
			}
		}
	}()
}

func (h *Handler) followDownloads(ctx context.Context) error {
	// The queue first: a job that finishes between the two calls is then in both, not in neither.
	queue, err := h.sab.GetQueue(0, 0)
	if err != nil {
		return err
	}
	history, err := h.sab.History(historyItems, false)
	if err != nil {
		return err
	}
	h.track(ctx, history)
	return h.dropGone(ctx, queue.Queue.Items, history)
}

// track updates the state of the jobs in items, and records a job that was not sent from here
// (Sonarr, Radarr, or before 0.9.0) when a spot has its name.
func (h *Handler) track(ctx context.Context, items []sabnzbd.HistoryItem) {
	h.downloads.mu.Lock()
	defer h.downloads.mu.Unlock()
	if h.downloads.looked == nil {
		h.downloads.looked = map[string]string{}
	}
	known, err := h.db.Downloads(ctx)
	if err != nil {
		h.log.Warn("downloads not read", "err", err)
		return
	}
	for _, it := range items {
		state := finished(it.Status)
		if state == "" || h.downloads.looked[it.ID] == state {
			continue
		}
		if d, ok := known[it.ID]; ok {
			if d.State != state {
				err = h.db.SetDownloadState(ctx, it.ID, state)
			}
		} else {
			var id string
			// sanitizeFilename cuts a name at 80 bytes.
			id, err = h.db.FindByName(ctx, it.Name, it.Bytes, len(it.Name) >= 78)
			if err == nil && id != "" {
				err = h.db.AddDownload(ctx, it.ID, id, state, true)
			}
		}
		if err != nil {
			h.log.Warn("download not tracked", "err", err)
			continue
		}
		h.downloads.looked[it.ID] = state
	}
}

func finished(status string) string {
	switch status {
	case "Completed":
		return db.DownloadDone
	case "Failed":
		return db.DownloadFailed
	}
	return ""
}

// dropGone clears the mark of jobs that were removed in SABnzbd before they finished.
func (h *Handler) dropGone(ctx context.Context, queue []sabnzbd.QueueItem, history []sabnzbd.HistoryItem) error {
	known, err := h.db.Downloads(ctx)
	if err != nil {
		return err
	}
	there := map[string]bool{}
	for _, q := range queue {
		there[q.ID] = true
	}
	for _, it := range history {
		there[it.ID] = true
	}
	for id, d := range known {
		if d.State == db.DownloadSent && !there[id] && time.Since(time.Unix(d.Created, 0)) > goneAfter {
			if err := h.db.SetDownloadState(ctx, id, db.DownloadGone); err != nil {
				return err
			}
		}
	}
	return nil
}

// mark says of each spot whether it was downloaded, and whether the library probably has it. Only
// for who may also see the downloads: browsing is open to anyone in AUTH_MODE=password.
func (h *Handler) mark(r *http.Request, spots []db.Spot) {
	if h.cfg.AuthEnforced() && !h.sessions.Valid(auth.TokenFromRequest(r)) {
		return
	}
	if err := h.db.MarkDownloads(r.Context(), spots); err != nil {
		h.log.Warn("downloads not marked", "err", err)
	}
	for i := range spots {
		if k := spots[i].Kind; k == db.KindMovie || k == db.KindSeries {
			spots[i].InLibrary = h.library.Has(spots[i].Title)
		}
	}
}

type downloadItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Status   string `json:"status"`           // as SABnzbd says it
	State    string `json:"state"`            // queued, busy, done or failed
	Percent  int    `json:"percent"`          // while queued
	TimeLeft string `json:"time_left"`        // while queued
	Detail   string `json:"detail,omitempty"` // why it failed
	Size     int64  `json:"size"`
	Finished int64  `json:"finished,omitempty"`
	SpotID   int64  `json:"spot_id,omitempty"`
}

// listDownloads is the Downloads page: SABnzbd's queue and newest history, with the spot of each
// job where it is known.
func (h *Handler) listDownloads(w http.ResponseWriter, r *http.Request) {
	if h.sab == nil {
		jsonError(w, "SABnzbd not configured", http.StatusServiceUnavailable)
		return
	}
	queue, err := h.sab.GetQueue(0, 0)
	if err == nil {
		var history []sabnzbd.HistoryItem
		if history, err = h.sab.History(historyItems, false); err == nil {
			h.writeDownloads(w, r, queue, history)
			return
		}
	}
	jsonError(w, fmt.Sprintf("SABnzbd error: %s", err), http.StatusBadGateway)
}

func (h *Handler) writeDownloads(w http.ResponseWriter, r *http.Request, queue *sabnzbd.QueueResponse, history []sabnzbd.HistoryItem) {
	h.track(r.Context(), history)
	known, err := h.db.Downloads(r.Context())
	if err != nil {
		jsonError(w, "downloads not read", http.StatusInternalServerError)
		return
	}
	link := func(it downloadItem) downloadItem {
		d := known[it.ID]
		it.SpotID = d.SpotID
		// 18+ titles show only on their own tab.
		if d.IsAdult {
			it.Name = "18+ spot"
			if !h.cfg.AllowAdult {
				it.SpotID = 0
			}
		}
		return it
	}
	items := make([]downloadItem, 0, len(queue.Queue.Items)+len(history))
	for _, q := range queue.Queue.Items {
		items = append(items, link(downloadItem{
			ID: q.ID, Name: q.Filename, Category: q.Category, Status: q.Status, State: "queued",
			Percent: q.Percent, TimeLeft: q.TimeLeft, Size: int64(q.SizeMB * (1 << 20)),
		}))
	}
	for _, it := range history {
		state := finished(it.Status)
		if state == "" {
			state = "busy"
		}
		items = append(items, link(downloadItem{
			ID: it.ID, Name: it.Name, Category: it.Category, Status: it.Status, State: state,
			Detail: it.FailMessage, Size: it.Bytes, Finished: it.Completed,
		}))
	}
	jsonOK(w, map[string]any{"paused": queue.Queue.Paused, "items": items})
}
