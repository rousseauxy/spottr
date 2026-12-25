package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode"
)

// The states of a download.
const (
	DownloadSent   = "sent"
	DownloadDone   = "done"
	DownloadFailed = "failed"
	DownloadGone   = "gone" // removed in SABnzbd before it finished
)

// AddDownload records a SABnzbd job for a spot, or updates the state of a known one.
func (db *DB) AddDownload(ctx context.Context, nzoID, messageID, state string, byName bool) error {
	_, err := db.ExecContext(ctx, `
		INSERT INTO downloads (nzo_id, message_id, state, by_name) VALUES (?, ?, ?, ?)
		ON CONFLICT(nzo_id) DO UPDATE SET state = excluded.state`,
		nzoID, messageID, state, boolInt(byName))
	return err
}

// SetDownloadState changes the state of a known job.
func (db *DB) SetDownloadState(ctx context.Context, nzoID, state string) error {
	_, err := db.ExecContext(ctx, `UPDATE downloads SET state = ? WHERE nzo_id = ?`, state, nzoID)
	return err
}

// Download is one recorded SABnzbd job. SpotID is 0 when the spot is no longer there.
type Download struct {
	State   string
	Created int64
	SpotID  int64
	IsAdult bool
}

// Downloads returns every recorded job by SABnzbd's id.
func (db *DB) Downloads(ctx context.Context) (map[string]Download, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT d.nzo_id, d.state, d.created_at, COALESCE(s.id, 0), COALESCE(s.is_adult, 0)
		  FROM downloads d LEFT JOIN spots s ON s.message_id = d.message_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Download{}
	for rows.Next() {
		var id string
		var d Download
		if err := rows.Scan(&id, &d.State, &d.Created, &d.SpotID, &d.IsAdult); err != nil {
			return nil, err
		}
		out[id] = d
	}
	return out, rows.Err()
}

// MarkDownloads fills in Download. A spot sent more than once shows its best outcome.
func (db *DB) MarkDownloads(ctx context.Context, spots []Spot) error {
	if len(spots) == 0 {
		return nil
	}
	args := make([]any, len(spots))
	for i, s := range spots {
		args[i] = s.MessageID
	}
	rows, err := db.QueryContext(ctx, `SELECT message_id, state FROM downloads WHERE `+
		inOrEqual("message_id", len(args)), args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	rank := map[string]int{DownloadFailed: 1, DownloadSent: 2, DownloadDone: 3}
	best := map[string]string{}
	for rows.Next() {
		var id, state string
		if err := rows.Scan(&id, &state); err != nil {
			return err
		}
		if rank[state] > rank[best[id]] {
			best[id] = state
		}
	}
	for i := range spots {
		spots[i].Download = best[spots[i].MessageID]
	}
	return rows.Err()
}

// FindByName returns the message id of the spot whose title is this SABnzbd job name, or "" when
// there is none. Spots posted again under the same title are told apart by size. cut says the
// name may have lost its end.
func (db *DB) FindByName(ctx context.Context, name string, size int64, cut bool) (string, error) {
	want := letters(name)
	phrase := strings.Join(strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
	if len(want) < 4 {
		return "", nil
	}
	match := `{title}: "` + phrase + `"`
	if cut {
		match += " *"
	}
	rows, err := db.QueryContext(ctx, `
		SELECT message_id, title FROM spots
		 WHERE id IN (SELECT rowid FROM spots_fts WHERE spots_fts MATCH ?) AND moderated = 0
		 ORDER BY ABS(size - ?) LIMIT 100`, match, size)
	if err != nil {
		return "", fmt.Errorf("find %q: %w", name, err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var title sql.NullString
		if err := rows.Scan(&id, &title); err != nil {
			return "", err
		}
		if got := letters(title.String); got == want || cut && strings.HasPrefix(got, want) {
			return id, nil
		}
	}
	return "", rows.Err()
}

// letters reduces a name to its letters and digits: SABnzbd replaces some of the rest.
func letters(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}
