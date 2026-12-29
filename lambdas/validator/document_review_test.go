package main

import (
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/watchdog/shared"
)

func TestDocumentReviewBinding(t *testing.T) {
	item := reviewedRow(t, "draft.pdf")
	read := func() deliberationRec {
		var d deliberationRec
		if err := attributevalue.UnmarshalMap(item, &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	if reviewedFingerprint(item, read()) == "" {
		t.Fatal("legacy approval lost")
	}
	delete(item, "climate_impact")
	delete(item, "is_substantial")
	d := read()
	s := d.SourceFacts
	s.Version = shared.DocumentReviewVersion
	s.ResponseSHA256 = strings.Repeat("b", 64)
	s.Facts[0].Audience = "BRIEF"
	s.Facts[0].Status = "ADOPTE"
	s.Facts[0].Evidence = shared.PDFPassage{Page: 1, Excerpt: "Projet approuvé"}
	var r shared.PDFResult
	if err := attributevalue.UnmarshalMap(item, &r); err != nil {
		t.Fatal(err)
	}
	r.FactCheckModel = d.FactCheckModel
	r.SourceFacts = s
	r.CriticalFacts = s.Facts
	r.Vote.HasVote, r.Vote.Pour, r.Vote.Contre, r.Vote.Abstention = d.HasVote, d.VotePour, d.VoteContre, d.VoteAbst
	hash, err := r.ReviewDigest()
	if err != nil {
		t.Fatal(err)
	}
	s.ReviewedPayloadSHA256 = hash
	store := func() {
		v, err := attributevalue.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		item["source_facts"] = v
	}
	store()
	if reviewedFingerprint(item, read()) == "" {
		t.Fatal("v3 lost in storage")
	}
	view := toDeliberationViews([]deliberationRec{read()})
	for _, issue := range shared.ValidateDeterministic(shared.CouncilView{RequireFactCheck: true}, view) {
		if issue.Rule == "D1_ENUM_CLIMATE_IMPACT" {
			t.Fatal(issue)
		}
	}
	view[0].BudgetImpact = 10000
	if toColdDelibs(view)[0].IsSubstantial {
		t.Fatal("importance inferred")
	}
	for _, key := range []string{"title", "summary", "fact_check_model", "climate_impact", "is_substantial"} {
		before := item[key]
		item[key] = &types.AttributeValueMemberS{Value: "changed"}
		if key == "is_substantial" {
			item[key] = &types.AttributeValueMemberBOOL{Value: false}
		}
		if reviewedFingerprint(item, read()) != "" {
			t.Fatal("accepted changed " + key)
		}
		if before == nil {
			delete(item, key)
		} else {
			item[key] = before
		}
	}
	for _, field := range []*string{&s.PDFSHA256, &s.ResponseSHA256, &s.Facts[0].Label, &s.Facts[0].Audience, &s.Facts[0].Evidence.Excerpt} {
		old := *field
		*field = strings.Repeat("c", 64)
		store()
		if reviewedFingerprint(item, read()) != "" {
			t.Fatal("accepted altered receipt")
		}
		*field = old
	}
	s.Version = shared.SourceFactsVersion
	store()
	if reviewedFingerprint(item, read()) != "" {
		t.Fatal("downgrade")
	}
}

func TestMixedSessionApproval(t *testing.T) {
	ids := []string{"D01-2026_001.pdf", "MOTION-2026_002.pdf", "MOTION-2026_003.pdf", "D02-2026_004.pdf"}
	c := &councilRec{CouncilID: "offline", ExpectedPDFIDs: ids, TotalPdfs: 4, ProcessedPdfs: 4}
	view := shared.CouncilView{CouncilID: c.CouncilID, ExpectedPDFIDs: ids, TotalPdfs: 4, ProcessedPdfs: 4}
	var rows []deliberationRec
	for i, id := range ids {
		d := okDelibRec(id)
		d.CouncilID, d.PDFURL, d.Counted, d.fingerprint = c.CouncilID, "https://example.invalid/"+id, true, strings.Repeat("a", 64)
		d.HasVote, d.VotePour, d.VoteContre, d.VoteAbst = true, new(39), nil, nil
		d.BudgetType, d.BudgetImpact, d.BudgetNote = "AUCUN", 0, ""
		d.AnalysisData.Impacts = new("Néant")
		if i == 0 {
			d.AnalysisData.Impacts = new("Ouverture de deux salles.")
		}
		if i == 1 {
			d.AnalysisData.Decision = new("Le conseil demande une modification du projet de loi.")
		}
		if i == 2 {
			d.AnalysisData.Decision = new("Le conseil rejette la motion fiscale.")
			d.VotePour, d.VoteContre = new(9), new(30)
		}
		rows = append(rows, d)
	}
	check := func() shared.Verdict {
		v := toDeliberationViews(rows)
		return shared.Decide(append(shared.ValidateDeterministic(view, v), shared.ValidateStatistical(view, v, shared.Baseline{}, shared.DefaultQcConfig())...))
	}
	expect := func(rule string) {
		t.Helper()
		for _, v := range check().Violations {
			if v.Rule == rule {
				return
			}
		}
		t.Fatalf("missing %s", rule)
	}
	expect("S2_NEANT_CEILING")
	// No impact needs to be invented to clear a statistical warning.
	verdict := check()
	a, err := siteApproval(c, rows, verdict)
	if err != nil || !a.Complete || len(a.Files) != 4 {
		t.Fatal(err, verdict)
	}
	cold := toColdDelibs(toDeliberationViews(rows))
	if len(cold) != 4 || *cold[2].Contre != 30 || cold[2].Abstention != nil || *cold[2].Pour != 9 || cold[2].BudgetImpact != 0 {
		t.Fatal("motion lost in newsletter input")
	}
	rows[2].VoteContre = new(61)
	expect("S6_VOTE_IMPLAUSIBLE")
	rows[2].VoteContre = new(30)
	rows[2].BudgetImpact = 100
	expect("D2_BUDGET_AUCUN_NONZERO")
	rows[2].BudgetImpact = 0
	rows[2].AnalysisData.Impacts = nil
	expect("D9_IMPACTS_ABSENT")
	rows = append(rows[:2], rows[3])
	expect("S7_INCOMPLETE_COUNCIL")
	expect("S8_PDF_MANIFEST_MISMATCH")
}

func TestApprovalBindsIntakeDocument(t *testing.T) {
	id := "A.pdf"
	d := okDelibRec(id)
	d.PDFURL = "https://example.invalid/" + id
	d.fingerprint = strings.Repeat("a", 64)
	d.SourceFacts = &shared.SourceFacts{PDFSHA256: strings.Repeat("b", 64)}
	c := &councilRec{CouncilID: d.CouncilID, TotalPdfs: 1, ProcessedPdfs: 1, ExpectedPDFIDs: []string{id}, ApprovedPDF: map[string]string{d.PDFURL: d.SourceFacts.PDFSHA256}}
	for _, match := range []bool{true, false} {
		if !match {
			c.ApprovedPDF[d.PDFURL] = strings.Repeat("c", 64)
		}
		a, err := siteApproval(c, []deliberationRec{d}, okVerdictApproved())
		if err != nil || a.Complete != match || (a.Files[id] != "") != match {
			t.Fatal("incorrect PDF binding", err)
		}
	}
}
