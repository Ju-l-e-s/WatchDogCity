package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

// All judgments here are synthetic. Never upgrade a legacy receipt into a v3 proof.
func simulatedReport(t *testing.T, r *GeminiResult, report factCheckResult) documentReport {
	t.Helper()
	report.CheckedFields = documentFields(factCheckFields)
	if report.Financial == nil {
		report.Financial = []financialCheck{}
	}
	d := documentReport{factCheckResult: report}
	for _, axis := range axisIDs {
		a := documentAxis{ID: axis, Status: "OK", Reason: "Verdict synthétique", Pages: []int{}, Facts: []string{}}
		for _, f := range r.CriticalFacts {
			a.Pages = append(a.Pages, f.Evidence.Page)
			a.Facts = append(a.Facts, f.ID)
		}
		d.Axes = append(d.Axes, a)
	}
	return d
}

func documentFixture(t *testing.T) (*GeminiResult, []byte, documentReport) {
	t.Helper()
	data := syntheticTextPDF("Le conseil approuve la décision.")
	raw := `{"title":"Approbation","summary":"Le conseil approuve la décision.","topic_tag":"Administration","analysis_data":{"decision":"Le conseil approuve la décision.","impacts":null},"budget_type":"AUCUN","budget_impact":0,"budget_note":"","budget_changes":[],"vote":{"has_vote":false},"key_points":[],"critical_facts":[{"id":"decision","kind":"DECISION","status":"ADOPTE","audience":"BRIEF","label":"Approbation de la décision","evidence":{"page":1,"excerpt":"Le conseil approuve la décision."}}]}`
	s := pdfSession{document: true}
	r, err := s.prepare(t.Context(), factCheckResponse(raw), data)
	require.NoError(t, err)
	require.Equal(t, "Néant", *r.AnalysisData.Impacts)
	var report factCheckResult
	require.NoError(t, json.Unmarshal([]byte(fundingFixtureResponse(t, r.CriticalFacts, false, []fundingCoverageCheck{})), &report))
	return r, data, simulatedReport(t, r, report)
}

func exerciseDocument(t *testing.T, model string, r *GeminiResult, data []byte, d documentReport, alter func(*documentReply)) error {
	t.Helper()
	calls := 0
	s := pdfSession{document: true}
	err := s.verifyWith(t.Context(), nil, data, r, model, func(ctx context.Context, q documentRequest) (documentReply, error) {
		calls++
		require.Equal(t, model, q.Model)
		require.Equal(t, data, q.PDF)
		require.Contains(t, q.Prompt, `"brief":`)
		require.NotContains(t, q.Prompt, `"climate_impact":`)
		b, e := json.Marshal(d)
		require.NoError(t, e)
		reply := documentReply{Model: q.Model, Revision: q.Revision, Complete: true, JSON: string(b)}
		if alter != nil {
			alter(&reply)
		}
		return reply, nil
	})
	require.Equal(t, 1, calls)
	return err
}

func TestDocumentReview(t *testing.T) {
	t.Setenv("DOCUMENT_REVIEW_CONTRACT", "v3")
	for _, model := range []string{"fixture-a", "fixture-b"} {
		r, data, d := documentFixture(t)
		require.NoError(t, exerciseDocument(t, model, r, data, d, nil))
		require.True(t, r.SourceFacts.Reviewed())
		r.FactCheckedAt = "2030-01-01T00:00:00Z"
		db := &mockDDB{}
		h := WorkerHandler{ddb: db}
		msg := SQSPayload{CouncilID: "offline", PDFURL: "https://example.invalid/test.pdf"}
		require.NoError(t, h.handleRecord(t.Context(), msg, r, "local"))
		require.NotNil(t, db.putItemInput)
		require.NotContains(t, db.putItemInput.Item, "is_substantial")
		require.NotContains(t, db.putItemInput.Item, "climate_impact")
		var stored struct {
			shared.PDFResult
			Source *shared.SourceFacts `dynamodbav:"source_facts"`
			Model  string              `dynamodbav:"fact_check_model"`
		}
		require.NoError(t, attributevalue.UnmarshalMap(db.putItemInput.Item, &stored))
		stored.SourceFacts, stored.CriticalFacts, stored.FactCheckModel = stored.Source, stored.Source.Facts, stored.Model
		replayed, err := stored.ReviewDigest()
		require.NoError(t, err)
		require.Equal(t, r.SourceFacts.ReviewedPayloadSHA256, replayed)
		db.putItemInput = nil
		unbound := *r
		unbound.SourceFacts = nil
		require.ErrorIs(t, h.handleRecord(t.Context(), msg, &unbound, "local"), errFactCheckReview)
		require.Nil(t, db.putItemInput)
		r.Summary += " La commune a payé."
		require.ErrorIs(t, h.handleRecord(t.Context(), msg, r, "local"), errFactCheckReview)
		require.Nil(t, db.putItemInput)
	}
	require.NotContains(t, documentExtractionPrompt(), "is_substantial")
	require.NotContains(t, documentExtractionSchema().Properties, "climate_impact")
	require.Contains(t, deliberationSchema.Properties, "climate_impact")
	require.NotContains(t, documentSchema().Properties["checked_fields"].Items.Enum, "is_substantial")
}

func TestDocumentReviewHolds(t *testing.T) {
	for name, change := range map[string]func(*documentReport){
		"axis missing": func(d *documentReport) { d.Axes = d.Axes[:5] },
		"duplicated":   func(d *documentReport) { d.Axes[2].ID = "A1" },
		"uncertain":    func(d *documentReport) { d.Axes[3].Status = "INCERTAIN" },
		"omission":     func(d *documentReport) { d.Axes[1].Status = "OMISSION" },
		"page":         func(d *documentReport) { d.Axes[0].Pages = []int{2} },
		"lost coverage": func(d *documentReport) {
			for i := range d.Axes {
				d.Axes[i].Facts = []string{}
			}
		},
		"wrong fact page":   func(d *documentReport) { d.Coverage[0].Page = 3 },
		"issue":             func(d *documentReport) { d.Coverage[0].Status = "ISSUE" },
		"field":             func(d *documentReport) { d.CheckedFields = d.CheckedFields[1:] },
		"funding":           func(d *documentReport) { d.Funding = nil },
		"missing financial": func(d *documentReport) { d.Financial = nil },
		"objection despite OK": func(d *documentReport) {
			d.Findings = []factCheckFinding{{Kind: "UNSUPPORTED", Resolution: "BLOCK", Claim: "Paiement", Reason: "Aucune preuve", Field: "summary"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, data, d := documentFixture(t)
			change(&d)
			require.Error(t, exerciseDocument(t, "fixture", r, data, d, nil))
			require.False(t, r.SourceFacts.Reviewed())
		})
	}
	for _, change := range []func(*documentReply){
		func(a *documentReply) { a.Complete = false }, func(a *documentReply) { a.Model = "other" }, func(a *documentReply) { a.Revision = "other" },
		func(a *documentReply) { a.JSON = `{"checks":[]}` }, func(a *documentReply) {
			a.JSON = strings.Replace(a.JSON, `"status":"OK"`, `"Status":"OMISSION","status":"OK"`, 1)
		},
	} {
		r, data, d := documentFixture(t)
		require.Error(t, exerciseDocument(t, "fixture", r, data, d, change))
		require.False(t, r.SourceFacts.Reviewed())
	}
}

func TestDocumentFunding(t *testing.T) {
	for _, name := range []string{"D02-sans-delai", "D23-complet", "D23-incorrect", "D23-incomplet"} {
		t.Run(name, func(t *testing.T) {
			r, pdf := fundingCandidate(t, name)
			report := simulatedReport(t, r, fundingReplay(t, name, r))
			r.IsSubstantial, r.ClimateImpact = false, ""
			r.SourceFacts.Version = shared.DocumentReviewVersion
			err := exerciseDocument(t, "fixture", r, pdf, report, nil)
			if name == "D23-incorrect" || name == "D23-incomplet" {
				require.Error(t, err)
				require.False(t, r.SourceFacts.Reviewed())
				return
			}
			require.NoError(t, err)
			require.True(t, r.SourceFacts.Reviewed())
			for _, bad := range []func(*documentReport){
				func(d *documentReport) { d.Financial = d.Financial[1:] },
				func(d *documentReport) { d.Financial[0].Evidence = nil },
				func(d *documentReport) { d.Funding.Checks = d.Funding.Checks[1:] },
				func(d *documentReport) {
					d.Funding.Checks[0] = fundingCoverageCheck{Category: "PAYMENT_MODE", Status: "NOT_ESTABLISHED", Reason: "Silence"}
				},
				func(d *documentReport) { d.Funding.ProseConsistent = ptrBool(false) },
			} {
				r, pdf = fundingCandidate(t, name)
				d := simulatedReport(t, r, fundingReplay(t, name, r))
				bad(&d)
				r.IsSubstantial, r.ClimateImpact = false, ""
				r.SourceFacts.Version = shared.DocumentReviewVersion
				require.Error(t, exerciseDocument(t, "fixture", r, pdf, d, nil))
				require.False(t, r.SourceFacts.Reviewed())
			}
		})
	}
}

func TestDocumentSession(t *testing.T) {
	t.Setenv("DOCUMENT_REVIEW_CONTRACT", "v3")
	t.Setenv("GOOGLE_GEMINI_BASE_URL", "https://fixture.invalid")
	t.Setenv("GEMINI_API_KEY", "fixture")
	r, pdf, d := documentFixture(t)
	candidate, err := r.FactCheckPayload()
	require.NoError(t, err)
	report, err := json.Marshal(d)
	require.NoError(t, err)
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	calls := 0
	http.DefaultTransport = workerMigrationTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "fixture.invalid", req.URL.Host)
		body := string(pdf)
		if req.Method != "GET" {
			calls++
			wire, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			require.Contains(t, string(wire), `"maxOutputTokens":8192`)
			require.NotContains(t, string(wire), "is_substantial")
			text := candidate
			if calls == 2 {
				require.Contains(t, string(wire), "Contrat v3")
				text = report
			}
			body = fmt.Sprintf(`{"responseId":"fixture","modelVersion":%q,"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":%q}]}}]}`, factCheckModel(), text)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	h := WorkerHandler{ddb: newConcurrentMock(1)}
	msg := SQSPayload{CouncilID: "C", PDFURL: "https://fixture.invalid/source.pdf"}
	msg.owner = "worker"
	require.NoError(t, h.claimReview(t.Context(), msg, msg.owner))
	for _, pin := range []string{"", digest(append([]byte("changed"), pdf...))} {
		t.Setenv("DOCUMENT_REDACTED_SHA256", pin)
		_, _, err = h.reviewPDF(t.Context(), msg)
		require.ErrorIs(t, err, errFactCheckReview)
		require.Zero(t, calls)
	}
	t.Setenv("DOCUMENT_REDACTED_SHA256", digest(pdf))
	first, _, err := h.reviewPDF(t.Context(), msg)
	require.NoError(t, err)
	require.True(t, first.SourceFacts.Reviewed())
	again, _, err := h.reviewPDF(t.Context(), msg)
	require.NoError(t, err)
	require.Equal(t, first.SourceFacts, again.SourceFacts)
	require.Equal(t, 2, calls)
	t.Setenv("DOCUMENT_REVIEW_CONTRACT", "v2")
	_, _, err = h.reviewPDF(t.Context(), msg)
	require.ErrorIs(t, err, errFactCheckReview)
	require.Equal(t, 2, calls)
}

func TestDocumentExtractionRequired(t *testing.T) {
	r, pdf, _ := documentFixture(t)
	candidate, err := r.FactCheckPayload()
	require.NoError(t, err)
	s := pdfSession{document: true}
	for _, key := range []string{"vote", "analysis_data", "key_points", "budget_changes", "budget_impact", "is_substantial", "Climate_Impact"} {
		var fields map[string]any
		require.NoError(t, json.Unmarshal(candidate, &fields))
		switch key {
		case "vote", "analysis_data":
			fields[key] = map[string]any{}
		case "is_substantial", "Climate_Impact":
			fields[key] = false
		default:
			delete(fields, key)
		}
		data, err := json.Marshal(fields)
		require.NoError(t, err)
		_, err = s.prepare(t.Context(), factCheckResponse(string(data)), pdf)
		require.Error(t, err, key)
	}
}
