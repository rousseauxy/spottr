package api

import (
	"bufio"
	"bytes"
	"compress/flate"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spottr/spottr/internal/config"
	"github.com/spottr/spottr/internal/db"
	"github.com/spottr/spottr/internal/nntp"
)

// fakeNNTP answers HEAD and BODY from the given articles and returns the port it listens on.
func fakeNNTP(t *testing.T, heads, bodies map[string]string) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				fmt.Fprint(conn, "200 ready\r\n")
				sc := bufio.NewScanner(conn)
				for sc.Scan() {
					verb, id, _ := strings.Cut(sc.Text(), " ")
					articles, code := bodies, 222
					if verb == "HEAD" {
						articles, code = heads, 221
					}
					if text, ok := articles[id]; ok {
						fmt.Fprintf(conn, "%d 0 %s\r\n%s\r\n.\r\n", code, id, text)
					} else {
						fmt.Fprint(conn, "430 no such article\r\n")
					}
				}
			}()
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port
}

// An NZB split over several articles is joined before decoding, for a new spot and for one stored
// with only its first segment (what 0.7.4 and earlier did).
func TestResolveNZBWithSeveralSegments(t *testing.T) {
	var want strings.Builder
	want.WriteString("<nzb>")
	for i := range 500 {
		fmt.Fprintf(&want, "<segment>%d@example</segment>", i*7919)
	}
	want.WriteString("</nzb>")

	var deflated bytes.Buffer
	fw, _ := flate.NewWriter(&deflated, flate.BestCompression)
	_, _ = io.WriteString(fw, want.String())
	_ = fw.Close()
	escaped := strings.NewReplacer("=", "=D", "\n", "=C", "\r", "=B", "\x00", "=A").Replace(deflated.String())
	// Split in the middle of an escape pair when there is one: decoding per article would break it.
	cut := len(escaped) / 2
	if i := strings.IndexByte(escaped[cut:], '='); i >= 0 {
		cut += i + 1
	}

	heads := map[string]string{"<spot@example>": "X-XML: <Spotnet><Posting><Description>d</Description>" +
		"<NZB><Segment>one@example</Segment><Segment>two@example</Segment></NZB></Posting></Spotnet>"}
	bodies := map[string]string{"<one@example>": escaped[:cut], "<two@example>": escaped[cut:]}
	port := fakeNNTP(t, heads, bodies)

	for name, stored := range map[string]string{"new spot": "", "only the first segment stored": "one@example"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			database, err := db.Open(filepath.Join(t.TempDir(), "spottr.db"), 1)
			if err != nil {
				t.Fatal(err)
			}
			defer database.Close()
			spot := db.Spot{MessageID: "<spot@example>", Title: "t", PostedAt: time.Now(), NzbID: stored}
			if _, err := database.InsertSpots(ctx, []db.Spot{spot}); err != nil {
				t.Fatal(err)
			}
			h := &Handler{
				cfg:  &config.Config{MaxArticleBytes: 1 << 20, MaxNZBBytes: 1 << 20},
				db:   database,
				log:  slog.New(slog.NewTextHandler(io.Discard, nil)),
				pool: nntp.NewPool("127.0.0.1", port, false, "", "", 1),
			}
			defer h.pool.Close()

			_, got, err := h.resolveNZB(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != want.String() {
				t.Errorf("got %d bytes, want the whole NZB (%d bytes)", len(got), want.Len())
			}
			saved, err := database.GetSpotByID(ctx, 1)
			if err != nil || saved == nil {
				t.Fatalf("spot 1: %v, %v", saved, err)
			}
			if saved.NzbID != "one@example two@example" {
				t.Errorf("stored segments = %q", saved.NzbID)
			}
		})
	}
}
