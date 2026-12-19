package main

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/watchdog/dispatcher"
)

// Historical dates and public counts only. Missing proofs are deliberately
// never reconstructed or treated as implicit approvals.
func TestHistoricalReplay(t *testing.T) {
	for _, tc := range []struct {
		date             string
		available, total int
		partial          bool
	}{
		{"2025-12-16", 20, 20, true}, {"2026-02-24", 18, 18, true}, {"2026-03-28", 5, 5, false},
		{"2026-04-21", 42, 42, false}, {"2026-06-05", 2, 2, false}, {"2026-06-22", 23, 23, false},
		{"2026-09-28", 28, 28, false}, {"2026-11-16", 12, 12, false}, {"2026-12-14", 22, 27, true},
	} {
		t.Run(tc.date, func(t *testing.T) {
			w := scenario(t)
			w.now = time.Date(2027, 1, 16, 16, 0, 0, 0, time.UTC)
			w.p.Mode = dispatcher.Auto
			w.p.From = w.now.Add(-24 * time.Hour)
			w.p.Until = w.now.Add(60 * 24 * time.Hour)
			w.c.Date = tc.date
			w.c.Session = tc.date
			w.c.Created = w.now.Format(time.RFC3339)
			w.c.Processed = tc.available
			w.c.Total = tc.total
			w.c.Site.Complete = !tc.partial
			if tc.date == "2026-11-16" {
				w.c.NewsletterCampaignID = 46
				w.c.NewsletterSentAt = "2026-11-24T14:38:03Z"
			}
			if tc.date == "2026-06-22" {
				raw, e := os.ReadFile("../../scripts/localtest/fixtures/approved_council_2026-06-22.json")
				if e != nil {
					t.Fatal(e)
				}
				var saved struct {
					Params json.RawMessage `json:"newsletter_params"`
					Date   string
				}
				if json.Unmarshal(raw, &saved) != nil || saved.Date != tc.date || len(saved.Params) == 0 {
					t.Fatal("wrong fixture")
				}
				w.c.NewsletterParamsJSON = string(saved.Params)
			}
			if tc.partial && w.c.ready() {
				t.Fatal("partial council accepted")
			}
			w.run(t)
			if w.writes != 0 || len(w.marks) != 0 || len(w.http.requests) != 0 || (w.c.State != "EXPIRED" && w.c.State != "SENT") {
				t.Fatal("historical campaign entered delivery path")
			}
		})
	}
}
