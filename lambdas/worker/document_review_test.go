package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

// All judgments here are synthetic. Never upgrade a legacy receipt into a v3 proof.
func simulatedReport(r *GeminiResult, pages int) documentReport {
	d := documentReport{Verdict: "PASS", Findings: []objection{}}
	for i := range pages {
		d.Pages = append(d.Pages, i+1)
	}
	for _, f := range r.CriticalFacts {
		d.Coverage = append(d.Coverage, factCoverage{f.ID, "CONFIRMED", f.Evidence.Page})
	}
	return d
}

const fixtureText = "Le conseil approuve la décision."

func documentFixture(t *testing.T) (*GeminiResult, []byte, documentReport) {
	t.Helper()
	data := syntheticTextPDF(fixtureText)
	r := &GeminiResult{Title: "Approbation", Summary: fixtureText, TopicTag: "Administration", BudgetType: "AUCUN", KeyPoints: []string{}, Acronyms: map[string]string{}, BudgetBreakdown: []BudgetBreakdownItem{}, BudgetChanges: []BudgetChangeItem{}}
	r.AnalysisData.Decision = new(fixtureText)
	r.AnalysisData.Impacts = new("Néant")
	r.CriticalFacts = []shared.SourceFact{{ID: "decision", Kind: "DECISION", Status: "ADOPTE", Audience: "BRIEF", Label: "Approbation de la décision", Evidence: shared.PDFPassage{Page: 1, Excerpt: fixtureText}}}
	r.SourceFacts = &shared.SourceFacts{Version: shared.DocumentReviewVersion, ProofStatus: shared.ProofStructural, PDFSHA256: digest(data), Facts: r.CriticalFacts}
	return r, data, simulatedReport(r, 1)
}

func exerciseDocument(t *testing.T, model string, r *GeminiResult, data []byte, d documentReport, alter func(*documentReply)) error {
	t.Helper()
	calls := 0
	s := pdfSession{document: true, inventory: []sourcePage{{text: fixtureText}}, PDFSHA256: digest(data)}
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
	require.NotContains(t, documentSchema([]shared.SourceFact{{ID: "a"}}).Properties, "axes")
	require.NotContains(t, documentSchema([]shared.SourceFact{{ID: "a"}}).Properties, "checked_fields")
}

func TestDocumentReviewHolds(t *testing.T) {
	for name, change := range map[string]func(*documentReport){
		"missing page":    func(d *documentReport) { d.Pages = nil },
		"wrong page":      func(d *documentReport) { d.Pages = []int{2} },
		"duplicated page": func(d *documentReport) { d.Pages = []int{1, 1} },
		"uncertain": func(d *documentReport) {
			d.Verdict = "FAIL"
			d.Findings = []objection{{Kind: "UNCERTAIN", Reason: "Table illisible"}}
		},
		"missing verdict":        func(d *documentReport) { d.Verdict = "" },
		"lost coverage":          func(d *documentReport) { d.Coverage = nil },
		"wrong fact page":        func(d *documentReport) { d.Coverage[0].Page = 3 },
		"issue":                  func(d *documentReport) { d.Coverage[0].Status = "ISSUE" },
		"missing findings":       func(d *documentReport) { d.Findings = nil },
		"objection despite PASS": func(d *documentReport) { d.Findings = []objection{{Kind: "ERROR", Reason: "Paiement non établi"}} },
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
			a.JSON = strings.Replace(a.JSON, `"verdict":"PASS"`, `"Verdict":"FAIL","verdict":"PASS"`, 1)
		},
	} {
		r, data, d := documentFixture(t)
		require.Error(t, exerciseDocument(t, "fixture", r, data, d, change))
		require.False(t, r.SourceFacts.Reviewed())
	}
}

func TestDocumentTransferProof(t *testing.T) {
	for _, excerpt := range []string{"Paiement effectué le 2 juin.", "Paiement effectué le 3 juin."} {
		r, pdf, _ := documentFixture(t)
		r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{ID: "paid", Kind: "EXECUTION", Audience: "ARTICLE", Label: "Paiement effectué le 2 juin.", Status: "PAYE", Evidence: shared.PDFPassage{Page: 1, Excerpt: excerpt}})
		called := false
		_, receipt, err := reviewDocument(t.Context(), solModel, pdf, r, []sourcePage{{text: fixtureText + " Paiement effectué le 2 juin."}}, func(_ context.Context, q documentRequest) (documentReply, error) {
			called = true
			b, _ := json.Marshal(simulatedReport(r, 1))
			return documentReply{Model: q.Model, Revision: q.Revision, Complete: true, JSON: string(b)}, nil
		})
		if strings.Contains(excerpt, "2 juin") {
			require.NoError(t, err)
			require.NotEmpty(t, receipt)
		} else {
			require.Error(t, err)
			require.False(t, called)
		}
	}
}

func TestOneObjectionAcrossChecks(t *testing.T) {
	findings := []factCheckFinding{{Kind: "OMISSION", Field: "critical_facts", Claim: "Justificatif avant règlement", Reason: "Clause absente", Resolution: "BLOCK", FinancialFactID: "amount", Evidence: &shared.PDFPassage{Page: 1, Excerpt: "Justificatif avant règlement"}}}
	for _, category := range []string{"PREREQUISITES", "DEADLINE"} {
		row := fundingCoverageCheck{Category: category, Status: "MISSING", FindingIndexes: []int{0}}
		require.NoError(t, validateFundingCheck(row, findings, nil))
	}
	require.Equal(t, "MULTIPLE", findings[0].fundingCategory)
	require.ErrorIs(t, acceptFactCheck(factCheckResult{Findings: findings}, nil), errFactCheckRejected)
}

func TestOnlyCompleteRevisionsCanProceed(t *testing.T) {
	r, _, _ := documentFixture(t)
	d := simulatedReport(r, 1)
	d.Verdict = "FAIL"
	d.Coverage[0].Status = "ISSUE"
	fix := objection{Kind: "ERROR", Reason: "Objet erroné", Proposal: &r.CriticalFacts[0]}
	extra := objection{Kind: "OMISSION", Reason: "Délai omis", Proposal: &shared.SourceFact{Label: "Délai"}}
	for _, tc := range []struct {
		findings []objection
		repair   bool
	}{
		{nil, false}, {[]objection{extra}, false}, {[]objection{fix, extra}, true},
		{[]objection{fix, fix}, false}, {[]objection{fix, {Kind: "UNCERTAIN", Reason: "Annexe illisible"}}, false},
		{[]objection{fix, {Kind: "OMISSION", Reason: "Justificatif absent"}}, false},
		{[]objection{fix, {Kind: "OMISSION", Reason: "Clause", Proposal: &shared.SourceFact{ID: "invented"}}}, false},
		{[]objection{fix, {Kind: "OMISSION", Reason: "Clause", Proposal: &shared.SourceFact{FinancialFactID: "added_2"}}}, false},
	} {
		d.Findings = tc.findings
		repair, err := d.check(r.CriticalFacts, 1)
		require.Error(t, err)
		require.Equal(t, tc.repair, repair)
	}
	d = simulatedReport(r, 1)
	d.Pages = []int{1, 1}
	_, err := d.check(r.CriticalFacts, 2)
	require.Error(t, err)
	d = simulatedReport(r, 1)
	d.Coverage = append(d.Coverage, d.Coverage[0])
	_, err = d.check(append(r.CriticalFacts, shared.SourceFact{ID: "extra", Evidence: r.CriticalFacts[0].Evidence}), 1)
	require.Error(t, err)
}

func TestMinimalWireAndMissingValues(t *testing.T) {
	text := "Le conseil approuve le projet. Accès gratuit. VOTANTS : 10 VOIX Pour 10 ADOPTÉE À L'UNANIMITÉ"
	pages := []sourcePage{{text: text, vote: &sourceVote{10, map[string]int{"Pour": 10}}}}
	s := pdfSession{document: true, inventory: pages}
	raw := `{"critical_facts":[{"id":"a","label":"Approbation du projet","evidence":{"page":1,"excerpt":"Le conseil approuve le projet."}},{"id":"b","label":"Accès gratuit","evidence":{"page":1,"excerpt":"Accès gratuit."}}]}`
	r, err := s.canonicalResult(raw)
	require.NoError(t, err)
	require.Equal(t, "Approbation du projet", r.Title)
	require.Empty(t, r.CriticalFacts[1].Status)
	require.Contains(t, r.KeyPoints, "Accès gratuit")
	require.Nil(t, r.Vote.Contre)
	require.Nil(t, r.Vote.Abstention)
	require.NotContains(t, draftSchema().Properties["critical_facts"].Items.Properties, "audience")
	for _, bad := range []string{
		strings.Replace(raw, `"id":"b"`, `"id":"a"`, 1),
		strings.Replace(raw, `"id":"b"`, `"id":"b","status":"INCERTAIN"`, 1),
		strings.Replace(raw, `"id":"b"`, `"id":"b","kind":"FINANCE","money":{"category":"DEPENSE","role":"TOTAL"}`, 1),
		strings.Replace(raw, `"excerpt":"Accès gratuit."`, `"excerpt":""`, 1),
	} {
		_, err = s.canonicalResult(bad)
		require.Error(t, err)
	}
}

func TestRejectedCorrectionsStayUnapproved(t *testing.T) {
	s := pdfSession{RevisionOf: "done", Corrected: json.RawMessage(`{}`)}
	require.ErrorIs(t, s.stageRevision(t.Context(), nil, nil), errFactCheckReview)
	r, _, _ := documentFixture(t)
	// No previous contract, even one containing no objections, is a v3 verdict.
	var d documentReport
	require.Error(t, decodePDFReview(`{"axes":[],"findings":[],"coverage":[],"checked_fields":[]}`, &d))
	require.False(t, r.SourceFacts.Reviewed())
}
