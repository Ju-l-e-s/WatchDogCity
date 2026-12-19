package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestReleaseRequiresMatchingConfirmationAndBlocksReplay(t *testing.T) {
	for _, mode := range []string{"now", "schedule", "ambiguous"} {
		t.Run(mode, func(t *testing.T) {
			w := scenario(t)
			now, d, h, store := w.now, w.d, w.http, w
			request := releaseRequest{CouncilID: w.c.CouncilID, CampaignID: 42, Expires: now.Add(10 * time.Minute)}
			if mode == "schedule" {
				request.Schedule = now.Add(time.Hour)
			}
			if mode == "ambiguous" {
				w.status = 502
			}
			ctx := context.Background()
			_, confirm, err := d.releaseSnapshot(ctx, request)
			if err != nil {
				t.Fatal(err)
			}

			if err := d.release(ctx, store, request, ""); err == nil {
				t.Fatal("missing consent accepted")
			}
			w.html = "Edited content"
			if err := d.release(ctx, store, request, confirm); err == nil {
				t.Fatal("edited content accepted")
			}
			w.html = w.original
			w.list = 3
			if err := d.release(ctx, store, request, confirm); err == nil {
				t.Fatal("wrong recipients accepted")
			}
			w.list = 2
			changed := request
			changed.Schedule = now.Add(2 * time.Hour)
			if err := d.release(ctx, store, changed, confirm); err == nil {
				t.Fatal("different schedule accepted")
			}
			expired := request
			expired.Expires = now
			if err := d.release(ctx, store, expired, confirm); err == nil {
				t.Fatal("expired authorization accepted")
			}
			mutations := func() int { return h.count(func(req *http.Request) bool { return req.Method != http.MethodGet }) }
			if mutations() != 0 || store.writes != 0 {
				t.Fatal("rejected authorization produced a side effect")
			}

			if mode == "now" {
				results := make(chan error, 100)
				for range 100 {
					go func() { results <- d.release(ctx, store, request, confirm) }()
				}
				var successes int
				for range 100 {
					if <-results == nil {
						successes++
					}
				}
				if successes != 1 {
					t.Fatalf("concurrent winners: %d", successes)
				}
				if mutations() != 1 || store.writes != 1 {
					t.Fatalf("concurrent release produced %d mutations and %d authorization records", mutations(), store.writes)
				}
				return
			}
			err = d.release(ctx, store, request, confirm)
			if mode == "schedule" && w.scheduled != "2026-11-22T13:00:00.000Z" {
				t.Fatal(w.scheduled)
			}
			if mode == "ambiguous" {
				if err == nil || !strings.Contains(err.Error(), "requires reconciliation") {
					t.Fatalf("uncertain release did not require reconciliation: %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if err := d.release(ctx, store, request, confirm); err == nil || mutations() != 1 || store.writes != 1 {
				t.Fatalf("authorization replay was not blocked: mutations=%d records=%d err=%v", mutations(), store.writes, err)
			}
		})
	}
}

func TestPrepareDraftDoesNotRecreateAfterAmbiguousCreation(t *testing.T) {
	const draftName = "Newsletter-council-2026-11-22"
	visible := false
	h := &fakeHTTP{route: func(req *http.Request) fakeResp {
		switch {
		case isCreatePOST(req):
			return fakeResp{502, "uncertain"}
		case req.Method == http.MethodPut && req.URL.Path == "/v3/emailCampaigns/42":
			return fakeResp{204, ""}
		case req.URL.Query().Get("offset") == "0" && visible:
			return fakeResp{200, `{"campaigns":[{"id":42,"name":"Newsletter-council-2026-11-22","status":"draft"}]}`}
		default:
			return fakeResp{200, `{"campaigns":[]}`}
		}
	}}
	ddb := &fakeDDB{}
	d := &notifierDeps{ddb: ddb, httpClient: h, brevoListID: 2}
	ctx := context.Background()
	params := &NewsletterParams{EmailSubject: "Digest"}
	if _, err := d.prepareDraft(ctx, params, "council", "2026-11-22", 0, "", true); err == nil {
		t.Fatal("expected ambiguous creation")
	}
	if len(ddb.updateInputs) != 1 || *ddb.updateInputs[0].UpdateExpression != "SET newsletter_draft_request = :name" {
		t.Fatal("missing creation intent before calling Brevo")
	}
	if _, err := d.prepareDraft(ctx, params, "council", "2026-11-22", 0, draftName, true); err == nil {
		t.Fatal("retry accepted unresolved creation")
	}
	visible = true
	if id, err := d.prepareDraft(ctx, params, "council", "2026-11-23", 0, draftName, true); err != nil || id != 42 {
		t.Fatalf("could not recover existing draft: id=%d err=%v", id, err)
	}
	if h.count(isCreatePOST) != 1 || h.count(isSendNowPOST) != 0 {
		t.Fatal("ambiguous draft was recreated or sent")
	}
}
