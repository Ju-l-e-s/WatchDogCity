package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/watchdog/dispatcher"
	"github.com/watchdog/shared"
)

// Synthetic council, fake clock, no sockets, secrets or municipal material.
type world struct {
	mu                                                   sync.Mutex
	t                                                    *testing.T
	d                                                    *notifierDeps
	http                                                 *fakeHTTP
	p                                                    dispatcher.Policy
	c                                                    councilRec
	now                                                  time.Time
	row                                                  map[string]types.AttributeValue
	html, original, pdf, site, scheduled, fail, manifest string
	list, status, writes, alerts                         int
	marks                                                map[string]bool
	sessions, campaigns                                  map[string]bool
}

func scenario(t *testing.T) *world {
	t.Helper()
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	w := &world{t: t, now: now, pdf: "%PDF-synthetic", list: 2, status: 204, marks: map[string]bool{}, sessions: map[string]bool{}, campaigns: map[string]bool{}}
	w.p = dispatcher.Policy{Mode: dispatcher.Manual, List: 2, ID: "policy", Version: "v1", From: now.Add(-7 * 24 * time.Hour), Until: now.Add(7 * 24 * time.Hour)}
	const id = "D01-2026_001.pdf"
	const url = "https://www.mairie-begles.fr/" + id
	w.manifest = `<div class="telecharger-item"><span class="telecharger-item__title">D01</span><a class="telecharger-item__link" href="` + url + `">test</a></div>`
	p := NewsletterParams{FactCheckVersion: 2, EmailSubject: "Digest", CouncilDate: "20 novembre 2026", WebsiteURL: website, TotalDelibsInCouncil: 1, Briefs: []shared.BriefItem{{SourceID: id, Tag: "Sport", Summary: "A & B <test>"}}}
	raw, _ := json.Marshal(p)
	html, err := render(p)
	if err != nil {
		t.Fatal(err)
	}
	w.html, w.original = html, html
	w.c = councilRec{Date: "2026-11-20", Session: "2026-11-20", Created: "2026-11-21T11:00:00Z", Policy: "v1", Checks: true, CouncilID: "https://www.mairie-begles.fr/synthetic/", Category: "Conseil municipal", QCStatus: "APPROVED", Total: 1, Processed: 1, Manifest: []string{id}, CompletenessVersion: 3, NewsletterCampaignID: 42, NewsletterParamsJSON: string(raw)}
	w.row, err = attributevalue.MarshalMap(map[string]any{"council_id": w.c.CouncilID, "id": id, "pdf_url": url, "source_facts": shared.SourceFacts{Version: 2, ProofStatus: shared.ProofModelReviewed, Facts: []shared.SourceFact{{}}, PDFSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(w.pdf))), ReviewedPayloadSHA256: strings.Repeat("a", 64)}})
	if err != nil {
		t.Fatal(err)
	}
	w.c.Site = &shared.SiteApproval{Status: "APPROVED", Complete: true, Seen: 1, Manifest: w.c.Manifest, Files: map[string]string{id: shared.SiteFingerprint(w.row)}}
	w.c.Proof = shared.NewsletterProof(w.c.CouncilID, w.c.Date, w.c.Site, string(raw))
	w.site = fmt.Sprintf(`{"councils":[{"id":%q,"date":%q,"revision":%q,"expected_pdfs":1,"available_pdfs":1,"deliberations":[{"id":%q}]}]}`, w.c.CouncilID, w.c.Date, w.c.Site.Revision(), id)
	w.http = &fakeHTTP{route: w.route}
	w.d = &notifierDeps{ddb: w, controls: w, httpClient: w.http, now: func() time.Time { return w.now }, senderEmail: "sender@example.invalid", councilsTable: "c", deliberationsTable: "d", releasesTable: "r", brevoListID: 2, autoEnabled: true}
	return w
}
func (w *world) route(req *http.Request) fakeResp {
	w.mu.Lock()
	defer w.mu.Unlock()
	if req.Method == http.MethodGet {
		switch req.URL.Path {
		case "/synthetic/":
			return fakeResp{200, w.manifest}
		case "/D01-2026_001.pdf":
			return fakeResp{200, w.pdf}
		case "/", "/app.js":
			return fakeResp{200, "app.js"}
		case "/data.json":
			return fakeResp{200, w.site}
		case "/v3/emailCampaigns/42":
			if w.fail == "sent" {
				return fakeResp{200, `{"id":42,"status":"sent","sentDate":"2026-11-22T12:00:00Z","recipients":{"lists":[2]}}`}
			}
			return fakeResp{200, fmt.Sprintf(`{"id":42,"type":"classic","sender":{"name":"L'Observatoire de Bègles","email":"sender@example.invalid"},"status":"draft","modifiedAt":"2026-11-22T11:00:00Z","subject":"Digest","htmlContent":%q,"recipients":{"lists":[%d]}}`, w.html, w.list)}
		}
		w.t.Errorf("unexpected GET %s", req.URL)
	}
	if req.Header.Get("Idempotency-Key") != "" || len(w.marks) != 2 {
		w.t.Error("unprotected request")
	}
	if req.Method == http.MethodPut {
		var body map[string]string
		if req.URL.Path != "/v3/emailCampaigns/42" || json.NewDecoder(req.Body).Decode(&body) != nil {
			w.t.Error("schedule")
		}
		w.scheduled = body["scheduledAt"]
	} else if !isSendNowPOST(req) || req.URL.Path != "/v3/emailCampaigns/42/sendNow" {
		w.t.Error("unexpected mutation")
	}
	return fakeResp{w.status, ""}
}
func (w *world) Policy(context.Context) (dispatcher.Policy, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.fail == "config" {
		return dispatcher.Policy{}, errors.New("unavailable")
	}
	return w.p, nil
}
func (w *world) Alert(context.Context, string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.alerts++
	return nil
}
func (w *world) Mark(_ context.Context, key string, _ []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.marks[key] {
		return errors.New("412")
	}
	w.marks[key] = true
	if w.fail == fmt.Sprintf("mark%d", len(w.marks)) {
		return errors.New("uncertain write")
	}
	if w.fail == "off" {
		w.p.Mode = dispatcher.Manual
	}
	if w.fail == "edit" {
		w.html += "!"
	}
	return nil
}
func (w *world) GetItem(_ context.Context, in *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if *in.TableName == "r" {
		return &dynamodb.GetItemOutput{}, nil
	}
	if *in.TableName == "d" {
		return &dynamodb.GetItemOutput{Item: w.row}, nil
	}
	if id, ok := in.Key["council_id"].(*types.AttributeValueMemberS); ok && id.Value == dispatcher.Queue {
		return &dynamodb.GetItemOutput{Item: map[string]types.AttributeValue{"pending_ids": idSet(w.c.CouncilID)[":id"]}}, nil
	}
	row, e := attributevalue.MarshalMap(w.c)
	return &dynamodb.GetItemOutput{Item: row}, e
}
func (w *world) UpdateItem(_ context.Context, in *dynamodb.UpdateItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	v := in.ExpressionAttributeValues
	if s, ok := v[":s"].(*types.AttributeValueMemberS); ok {
		if s.Value == "READY" && w.c.Reserved != "" {
			return nil, errors.New("lost reservation race")
		}
		if w.fail == "ack" && s.Value == "ACCEPTED" {
			return nil, errors.New("lost ack")
		}
		w.c.State = s.Value
		if v[":yes"] != nil {
			w.c.Done = true
		}
		if v[":time"] != nil {
			w.c.Observed = v[":time"].(*types.AttributeValueMemberS).Value
			w.c.ObservedRevision = v[":revision"].(*types.AttributeValueMemberS).Value
		}
	}
	if v[":ts"] != nil {
		w.c.NewsletterSentAt = v[":ts"].(*types.AttributeValueMemberS).Value
	}
	return &dynamodb.UpdateItemOutput{}, nil
}
func (w *world) TransactWriteItems(_ context.Context, in *dynamodb.TransactWriteItemsInput, _ ...func(*dynamodb.Options)) (*dynamodb.TransactWriteItemsOutput, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	items := in.TransactItems
	if len(items) != 4 || aws.ToString(items[0].Put.ConditionExpression) != "attribute_not_exists(campaign_id)" || aws.ToString(items[1].Put.ConditionExpression) != "attribute_not_exists(council_id)" || !strings.Contains(*items[2].Update.ConditionExpression, "attribute_not_exists(newsletter_reserved)") || items[3].Update == nil {
		w.t.Fatal("missing transaction guards")
	}
	session := items[1].Put.Item["council_id"].(*types.AttributeValueMemberS).Value
	campaign := items[0].Put.Item["campaign_id"].(*types.AttributeValueMemberN).Value
	if w.fail == "before" || w.sessions[session] || w.campaigns[campaign] || w.c.Reserved != "" {
		return nil, errors.New("conflict")
	}
	w.writes++
	w.sessions[session], w.campaigns[campaign] = true, true
	w.c.Reserved = w.now.Format(time.RFC3339)
	w.c.State = "RESERVED"
	if w.fail == "after" {
		return nil, errors.New("lost response")
	}
	return &dynamodb.TransactWriteItemsOutput{}, nil
}
func (w *world) run(t *testing.T) {
	t.Helper()
	if err := w.d.tick(t.Context()); err != nil {
		t.Fatal(err)
	}
}
func (w *world) sends() int { return w.http.count(isSendNowPOST) }

func TestAutomatedDispatch(t *testing.T) {
	for _, fail := range []string{"", "before", "after", "mark1", "mark2", "off", "edit", "ack", "429", "500", "503", "same-url", "site", "missing", "different", "shadow", "expired", "pilot", "warnings", "v1", "policy", "old", "disabled", "deactivated", "timeout"} {
		t.Run(fail, func(t *testing.T) {
			w := scenario(t)
			w.p.Mode = dispatcher.Auto
			if fail == "shadow" {
				w.p.Mode = dispatcher.Shadow
				w.c.NewsletterCampaignID = 0
			}
			w.run(t)
			if w.sends() != 0 || w.c.State != "WAITING" {
				t.Fatal("first observation", w.c.State)
			}
			w.now = w.now.Add(23 * time.Hour)
			w.run(t)
			if w.sends() != 0 {
				t.Fatal("premature")
			}
			w.now = w.now.Add(time.Hour)
			w.fail = fail
			switch fail {
			case "same-url":
				w.pdf += "edited"
			case "site":
				w.site = strings.Replace(w.site, "1,", "0,", 1)
			case "missing":
				w.manifest = "<p>missing</p>"
			case "different":
				w.html += "<p>edit</p>"
			case "expired":
				w.p.Until = w.now
			case "old":
				w.c.Created = "2026-01-01T00:00:00Z"
			case "pilot":
				w.c.NewsletterDraftOnly = true
			case "warnings":
				w.c.Checks = false
			case "v1":
				w.c.CompletenessVersion = 1
			case "policy":
				w.p.Version = "v2"
			case "disabled":
				w.d.autoEnabled = false
			case "deactivated":
				w.p.Mode = dispatcher.Manual
			case "429":
				w.status = 429
			case "500":
				w.status = 500
			case "503":
				w.status = 503
			case "timeout":
				w.d.httpClient = lostResponse{w.http}
			}
			w.run(t)
			w.run(t)
			want := 0
			switch fail {
			case "", "ack", "429", "500", "503", "timeout":
				want = 1
			}
			if w.sends() != want {
				t.Fatalf("requests=%d state=%s", w.sends(), w.c.State)
			}
			if fail == "shadow" && (w.c.State != "SHADOW_READY" || w.writes != 0 || len(w.marks) != 0) {
				t.Fatal("shadow mutated ledger")
			}
			if want == 1 {
				w.p.Mode = dispatcher.Manual
				w.fail = "sent"
				w.run(t)
				if w.c.NewsletterSentAt == "" || w.c.State != "SENT" || w.sends() != 1 {
					t.Fatal("missing reconciliation")
				}
			}
		})
	}
}

type lostResponse struct{ *fakeHTTP }

func (h lostResponse) Do(r *http.Request) (*http.Response, error) {
	resp, err := h.fakeHTTP.Do(r)
	if isSendNowPOST(r) {
		resp.Body.Close()
		return nil, context.DeadlineExceeded
	}
	return resp, err
}

func TestRestoreBothTables(t *testing.T) {
	w := scenario(t)
	w.p.Mode = dispatcher.Auto
	w.run(t)
	w.now = w.now.Add(24 * time.Hour)
	old := w.c
	w.run(t)
	if w.sends() != 1 {
		t.Fatal("no send")
	}
	w.c = old
	w.sessions = map[string]bool{}
	w.campaigns = map[string]bool{}
	w.run(t)
	w.run(t)
	if w.sends() != 1 || w.c.State != "UNCERTAIN" {
		t.Fatal("restored database bypassed S3")
	}
}

func TestNoConfig(t *testing.T) {
	w := scenario(t)
	w.fail = "config"
	if w.d.tick(t.Context()) == nil || w.sends() != 0 || w.writes != 0 {
		t.Fatal("configuration failure")
	}
}

func TestFrozenContent(t *testing.T) {
	w := scenario(t)
	p, e := w.c.verified()
	if e != nil {
		t.Fatal(e)
	}
	body := map[string]any{"params": p, "templateId": 7}
	if e = w.d.freezeProduction(body, &p); e != nil || body["params"] != nil || body["templateId"] != nil || body["htmlContent"] != w.html ||
		!strings.Contains(w.html, "A &amp; B &lt;test&gt;") || strings.Count(w.html, "{{ unsubscribe }}") != 1 {
		t.Fatal("draft is not frozen", e)
	}
	p.Briefs[0].Summary = "{{ params.other }}"
	if _, e = render(p); e == nil {
		t.Fatal("template injection accepted")
	}
	w.c.NewsletterParamsJSON += " "
	if _, e = w.c.verified(); e == nil {
		t.Fatal("unapproved parameter revision accepted")
	}
}

func TestCrossPathSessionAndCampaignUniqueness(t *testing.T) {
	for _, tc := range []struct {
		session    string
		campaign   int
		rolledBack bool
	}{
		{"2026-11-20", 99, false}, {"2026-11-21", 42, false}, {"2026-11-20", 99, true}, {"2026-11-21", 42, true},
	} {
		w := scenario(t)
		original := w.c
		request := releaseRequest{CouncilID: w.c.CouncilID, CampaignID: 42, Expires: w.now.Add(time.Minute)}
		_, confirm, e := w.d.releaseSnapshot(t.Context(), request)
		if e != nil {
			t.Fatal(e)
		}
		if e = w.d.release(t.Context(), w, request, confirm); e != nil {
			t.Fatal(e)
		}
		if tc.rolledBack {
			w.campaigns = map[string]bool{}
			w.sessions = map[string]bool{}
		}
		w.c = original
		w.c.CouncilID += "alias"
		w.c.Date = tc.session
		w.c.NewsletterCampaignID = tc.campaign
		other := releaseRequest{CouncilID: w.c.CouncilID, CampaignID: tc.campaign, AutoVersion: "epoch"}
		e = w.d.reserve(t.Context(), w, &w.c, other, "synthetic")
		if !tc.rolledBack && e == nil {
			t.Fatal("transaction did not reject duplicate")
		}
		if tc.rolledBack && (e != nil || w.d.mark(t.Context(), &w.c, other, "synthetic") == nil) {
			t.Fatal("S3 did not reject duplicate", e)
		}
		if w.sends() != 1 {
			t.Fatal("duplicate send")
		}
	}
}

func TestPublicSiteUnavailableOrStale(t *testing.T) {
	for _, issue := range []string{"stale", "missing", "partial", "pending", "invalid", "wrong-id"} {
		t.Run(issue, func(t *testing.T) {
			w := scenario(t)
			w.p.Mode = dispatcher.Auto
			w.run(t)
			w.now = w.now.Add(24 * time.Hour)
			old := w.site
			switch issue {
			case "stale":
				w.site = strings.Replace(w.site, w.c.Site.Revision(), "old", 1)
			case "missing":
				w.site = `{"councils":[]}`
			case "partial":
				w.site = strings.Replace(w.site, `"available_pdfs":1`, `"available_pdfs":1,"partial":true`, 1)
			case "pending":
				w.c.SitePending = true
			case "invalid":
				w.site = "<html>"
			case "wrong-id":
				w.site = strings.Replace(w.site, "D01", "D02", 1)
			}
			w.run(t)
			if w.sends() != 0 || w.writes != 0 {
				t.Fatal("reserved before publication")
			}
			w.c.SitePending = false
			w.site = old
			w.run(t)
			if w.sends() != 1 {
				t.Fatal("site recovery did not release")
			}
		})
	}
}

func TestFebruary2027(t *testing.T) {
	w := scenario(t)
	w.now = time.Date(2027, 2, 10, 18, 0, 0, 0, time.UTC)
	w.p.Mode = dispatcher.Auto
	w.p.From = w.now.Add(-30 * 24 * time.Hour)
	w.p.Until = w.now.Add(30 * 24 * time.Hour)
	w.c.Date = "2027-02-08"
	w.c.Session = w.c.Date
	w.c.Created = "2027-02-10T16:00:00Z"
	w.site = strings.Replace(w.site, "2026-11-20", w.c.Date, 1)
	w.c.NewsletterParamsJSON = strings.Replace(w.c.NewsletterParamsJSON, "20 novembre 2026", "8 février 2027", 1)
	w.c.Proof = shared.NewsletterProof(w.c.CouncilID, w.c.Date, w.c.Site, w.c.NewsletterParamsJSON)
	p, e := w.c.verified()
	if e != nil {
		t.Fatal(e)
	}
	w.html, e = render(p)
	if e != nil {
		t.Fatal(e)
	}
	for range 4 {
		w.run(t)
		if w.sends() != 0 {
			t.Fatal("sent early")
		}
		w.now = w.now.Add(6 * time.Hour)
	}
	w.run(t)
	if w.sends() != 1 || w.c.State != "ACCEPTED" {
		t.Fatal(w.c.State)
	}
	w.now = w.now.Add(24 * time.Hour)
	w.run(t)
	w.run(t)
	if w.alerts != 1 || w.sends() != 1 {
		t.Fatal("missing or duplicate alert")
	}
	w.fail = "sent"
	w.run(t)
	if w.c.State != "SENT" || w.sends() != 1 {
		t.Fatal("webhook recovery")
	}
}

func TestNotifierModes(t *testing.T) {
	for _, mode := range []string{dispatcher.Shadow, dispatcher.Auto} {
		t.Run(mode, func(t *testing.T) {
			w := scenario(t)
			w.p.Mode = mode
			w.d.testEmail = "preview@example.invalid"
			h := &fakeHTTP{route: func(req *http.Request) fakeResp {
				if req.Method == http.MethodGet {
					return fakeResp{200, `{"id":42,"status":"draft","recipients":{"lists":[2]}}`}
				}
				if req.Method != http.MethodPut || req.URL.Path != "/v3/emailCampaigns/42" {
					t.Fatal("unexpected preview or send")
				}
				var body map[string]any
				if json.NewDecoder(req.Body).Decode(&body) != nil || body["htmlContent"] != w.original || body["params"] != nil {
					t.Fatal("draft not frozen")
				}
				return fakeResp{204, ""}
			}}
			w.d.httpClient = h
			if err := w.d.handle(t.Context(), NotifierEvent{CouncilID: w.c.CouncilID}); err != nil {
				t.Fatal(err)
			}
			if mode == dispatcher.Shadow && len(h.requests) > 0 {
				t.Fatal("SHADOW accessed Brevo")
			}
			if mode == dispatcher.Auto && h.count(func(r *http.Request) bool { return r.Method == http.MethodPut }) != 1 {
				t.Fatal("AUTO did not prepare draft")
			}
		})
	}
}

func TestAlreadyDeliveredAfterRollback(t *testing.T) {
	w := scenario(t)
	w.p.Mode = dispatcher.Auto
	w.fail = "sent"
	w.run(t)
	if w.c.State != "SENT" || w.sends() != 0 || w.writes != 0 {
		t.Fatal("did not recover existing campaign")
	}
}

func TestAutoRace(t *testing.T) {
	w := scenario(t)
	w.p.Mode = dispatcher.Auto
	w.run(t)
	w.now = w.now.Add(24 * time.Hour)
	var wg sync.WaitGroup
	ctx := t.Context()
	for range 100 {
		wg.Go(func() { _ = w.d.process(ctx, w.c.CouncilID) })
	}
	wg.Wait()
	if w.sends() != 1 || w.writes != 1 {
		t.Fatalf("sends=%d reservations=%d", w.sends(), w.writes)
	}
}
