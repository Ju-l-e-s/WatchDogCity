// Offline check of a structural draft. No provenance is fabricated.
package main

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/watchdog/shared"
)

func TestLocalGrantDraft(t *testing.T) {
	read := func(key string) []byte {
		b, err := os.ReadFile(os.Getenv(key))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var packet struct{ SHA256 string }
	var r shared.PDFResult
	if json.Unmarshal(read("BENCH_PACKET"), &packet) != nil || json.Unmarshal(read("BENCH_PAYLOAD"), &r) != nil {
		t.Fatal("invalid draft")
	}
	item, err := attributevalue.MarshalMap(r)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := attributevalue.MarshalMap(map[string]any{
		"id": "draft.pdf", "council_id": "offline", "counted": true, "pdf_url": "https://example.invalid/draft.pdf",
		"has_vote": r.Vote.HasVote, "vote_pour": r.Vote.Pour, "vote_contre": r.Vote.Contre, "vote_abstention": r.Vote.Abstention,
		"source_facts": shared.SourceFacts{Version: shared.SourceFactsVersion, ProofStatus: shared.ProofStructural, PDFSHA256: packet.SHA256, Facts: r.CriticalFacts},
	})
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range fields {
		item[k] = v
	}
	var d deliberationRec
	if err = attributevalue.UnmarshalMap(item, &d); err != nil {
		t.Fatal(err)
	}
	d.fingerprint = reviewedFingerprint(item, d)
	rows := []deliberationRec{d}
	views := toDeliberationViews(rows)
	cold := toColdDelibs(views)[0]
	if d.fingerprint != "" || cold.SourceFacts.Reviewed() || cold.Summary != r.Summary || cold.Decision != *r.AnalysisData.Decision ||
		r.AnalysisData.Impacts != nil || cold.Impacts != "" || cold.BudgetNote != r.BudgetNote || cold.Contre != nil || cold.Abstention != nil ||
		*cold.Pour != *r.Vote.Pour || !reflect.DeepEqual(cold.SourceFacts.Facts, r.CriticalFacts) {
		t.Fatal("unexpected proof or newsletter input")
	}
	c := &councilRec{CouncilID: d.CouncilID, ExpectedPDFIDs: []string{d.ID}, TotalPdfs: 1, ProcessedPdfs: 1}
	view := shared.CouncilView{CouncilID: c.CouncilID, ExpectedPDFIDs: c.ExpectedPDFIDs, TotalPdfs: 1, ProcessedPdfs: 1, RequireFactCheck: true}
	issues := shared.ValidateStatistical(view, views, shared.Baseline{}, shared.DefaultQcConfig())
	deterministic := shared.ValidateDeterministic(view, views)
	expected := map[string]bool{"D1_ENUM_CLIMATE_IMPACT": true, "D9_IMPACTS_ABSENT": true}
	for _, issue := range deterministic {
		delete(expected, issue.Rule)
	}
	if len(expected) != 0 || cold.IsSubstantial != (r.BudgetImpact >= 5000) {
		t.Fatal("native classification constraints changed")
	}
	// A legacy display sentinel satisfies D9, but also enters the Néant rate.
	// Never pass that test copy to approval or to the semantic review.
	compat := views[0]
	empty := "Néant"
	compat.AnalysisData.Impacts = &empty
	for _, issue := range shared.ValidateDeterministic(view, []shared.DeliberationView{compat}) {
		if issue.Rule == "D9_IMPACTS_ABSENT" {
			t.Fatal("legacy display sentinel no longer accepted")
		}
	}
	issues = append(issues, deterministic...)
	missing := false
	for _, v := range issues {
		if v.Rule == "S9_MISSING_FACT_CHECK" && v.DeliberationID == d.ID {
			missing = true
		}
	}
	a, err := siteApproval(c, rows, shared.Decide(issues))
	if err != nil || !missing || len(a.Files) > 0 || a.Complete {
		t.Fatal("unreviewed draft not held", err)
	}
}
