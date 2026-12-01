package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

// Prototype for the experimental bench. The assessment represents a semantic
// comparison supplied by a reviewer. The source obligations are read first from
// the sealed PDF inventory, without the candidate. Keyword matching cannot
// establish whether a grant really is fixed, or whether it has been paid.
type grantClauseAssessment struct {
	FactID  string
	Verdict string // MATCH, OMITTED, CONTRADICTION or UNCERTAIN
}

type grantCandidateAssessment struct {
	Clauses          []grantClauseAssessment
	PaymentSourceIDs []string // One audited ID per completed payment claim, empty ID if unproven.
}

func checkGrantCoverage(pdfHash string, inventory verifiedInventory, assessment grantCandidateAssessment) error {
	source, err := inventory.open(pdfHash)
	if err != nil {
		return err
	}
	required, payments := grantSourceRequirements(source.Coverage)
	if assessment.Clauses == nil || assessment.PaymentSourceIDs == nil {
		return fmt.Errorf("%w: missing grant assessment fields", errFactCheckIncomplete)
	}
	seen := make(map[string]bool, len(required))
	var problems []string
	review := false
	for _, clause := range assessment.Clauses {
		if !required[clause.FactID] || seen[clause.FactID] {
			return fmt.Errorf("%w: unexpected or repeated grant clause", errFactCheckIncomplete)
		}
		seen[clause.FactID] = true
		switch clause.Verdict {
		case "MATCH":
		case "OMITTED", "CONTRADICTION":
			problems = append(problems, clause.Verdict+" "+clause.FactID)
		case "UNCERTAIN":
			review = true
		default:
			return fmt.Errorf("%w: invalid grant clause verdict", errFactCheckIncomplete)
		}
	}
	if len(seen) != len(required) {
		return fmt.Errorf("%w: incomplete coverage of PDF grant clauses", errFactCheckIncomplete)
	}
	for _, id := range assessment.PaymentSourceIDs {
		if !payments[id] {
			problems = append(problems, "UNSUPPORTED completed payment")
			break
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%w: %v", errFactCheckRejected, problems)
	}
	if review {
		return fmt.Errorf("%w: unresolved grant clause", errFactCheckReview)
	}
	return nil
}

func grantSourceRequirements(rows []inventoryCoverage) (required, payments map[string]bool) {
	required, payments = map[string]bool{}, map[string]bool{}
	for _, row := range rows {
		if row.State == "ETABLI" && containsValue([]string{"decision", "plafond", "assiette", "conditions", "justificatifs", "echeance", "encaissement"}, row.Slot) {
			for _, id := range row.FactIDs {
				required[id] = true
				if row.Slot == "encaissement" {
					payments[id] = true
				}
			}
		}
	}
	return
}

func TestInventoryGrantReplayD23(t *testing.T) {
	doc := inventoryDocument(t, "D23")
	replay, err := os.ReadFile("corpus/pilot_bc_d23_b.json")
	require.NoError(t, err)
	var historic struct {
		Case      string          `json:"case"`
		PDF       string          `json:"pdf_sha256"`
		Reference string          `json:"reference_sha256"`
		Candidate json.RawMessage `json:"candidate"`
		Review    json.RawMessage `json:"review"`
	}
	require.NoError(t, json.Unmarshal(replay, &historic))
	require.Equal(t, doc.ID, historic.Case)
	require.Equal(t, doc.SHA256, historic.PDF)
	require.Equal(t, frozenReferenceSHA, historic.Reference)
	var candidate GeminiResult
	require.NoError(t, json.Unmarshal(historic.Candidate, &candidate))
	require.Contains(t, candidate.BudgetNote, "forfaitaire")
	report, err := parseFactCheckResponse(string(historic.Review))
	require.NoError(t, err)
	require.Empty(t, report.Findings)
	require.NoError(t, acceptFactCheck(report, candidate.CriticalFacts))
	currentTargets := financialTargets(&candidate)
	// Replay the verdict using the paths the historical report actually
	// checked. The new structured target is evaluated separately below.
	historicalTargets := make(map[string]financialTarget)
	for _, finding := range report.Financial {
		target, found := currentTargets[finding.Field]
		require.True(t, found, finding.Field)
		historicalTargets[finding.Field] = target
	}
	require.NoError(t, completePDFReview(context.Background(), report, candidate.CriticalFacts, historicalTargets,
		func(context.Context, string, *genai.Schema) (string, error) {
			t.Fatal("the historical report never triggered independent omission confirmation")
			return "", nil
		}))
	calls := 0
	err = completePDFReview(context.Background(), report, candidate.CriticalFacts, currentTargets,
		func(_ context.Context, prompt string, _ *genai.Schema) (string, error) {
			calls++
			pending, err := pendingFinancialChecks(currentTargets, report.Financial)
			require.NoError(t, err)
			require.Len(t, pending, 1)
			for field := range pending {
				require.Regexp(t, `^critical_facts\[\d+\]$`, field)
				require.Contains(t, prompt, "forfaitaire")
				out, err := json.Marshal(map[string]any{"financial_checks": []financialCheck{{Field: field, Status: "UNSUPPORTED"}}})
				return string(out), err
			}
			return "", nil
		})
	require.Equal(t, 1, calls)
	require.ErrorIs(t, err, errFactCheckRejected)

	// The simulated semantic judgments below are based on independent
	// source annotations, not on the report that accepted this candidate.
	f := newInventoryFixture(t, doc)
	e := inventoryTestExperiment(inventorySimulation(t, f.stages()))
	sealed, err := e.verifyInventory(context.Background(), doc.pdf, doc.Pages)
	require.NoError(t, err)
	source, err := sealed.open(doc.SHA256)
	require.NoError(t, err)
	required, _ := grantSourceRequirements(source.Coverage)
	review := grantCandidateAssessment{PaymentSourceIDs: []string{}}
	for id := range required {
		verdict := "MATCH"
		switch id {
		case f.review.Primary.ID:
			verdict = "CONTRADICTION" // The proratable ceiling is described as forfaitaire.
		case "b_D23-ajustement", "b_D23-conditions", "b_D23-echeance", "a_D23-decision-acte":
			verdict = "OMITTED"
		}
		review.Clauses = append(review.Clauses, grantClauseAssessment{id, verdict})
	}
	err = checkGrantCoverage(doc.SHA256, sealed, review)
	require.ErrorIs(t, err, errFactCheckRejected)
	require.ErrorContains(t, err, "CONTRADICTION")
	require.ErrorContains(t, err, "OMITTED")
}

func TestInventoryGrantCoverage(t *testing.T) {
	doc := inventoryDocument(t, "D23")
	f := newInventoryFixture(t, doc)
	e := inventoryTestExperiment(inventorySimulation(t, f.stages()))
	sealed, err := e.verifyInventory(context.Background(), doc.pdf, doc.Pages)
	require.NoError(t, err)
	for _, tc := range []struct {
		name, scenario string
		want           error
	}{
		{"correct conditional grant", "", nil},
		{"justification missing despite supported candidate facts", "omission", errFactCheckRejected},
		{"unconditional grant assertion against ceiling", "wrong qualification", errFactCheckRejected},
		{"approved grant presented as paid", "payment", errFactCheckRejected},
		{"generic affirmative claim lacks documentary support", "no proof", errFactCheckRejected},
		{"uncertain source meaning requires review", "uncertain", errFactCheckReview},
		{"incomplete semantic verdict", "incomplete", errFactCheckIncomplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source, err := sealed.open(doc.SHA256)
			require.NoError(t, err)
			required, _ := grantSourceRequirements(source.Coverage)
			report := grantCandidateAssessment{PaymentSourceIDs: []string{}}
			for id := range required {
				verdict := "MATCH"
				switch {
				case (tc.scenario == "omission" || tc.scenario == "incomplete") && id == "b_D23-echeance":
					if tc.scenario == "incomplete" {
						continue
					}
					verdict = "OMITTED"
				case tc.scenario == "wrong qualification" && id == f.review.Primary.ID:
					verdict = "CONTRADICTION"
				case tc.scenario == "uncertain" && id == f.review.Primary.ID:
					verdict = "UNCERTAIN"
				}
				report.Clauses = append(report.Clauses, grantClauseAssessment{id, verdict})
			}
			if tc.scenario == "payment" {
				report.PaymentSourceIDs = []string{f.review.Primary.ID}
			} else if tc.scenario == "no proof" {
				report.PaymentSourceIDs = []string{""}
			}
			err = checkGrantCoverage(doc.SHA256, sealed, report)
			if tc.want == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.want)
			}
		})
	}
}

func TestInventoryGrantCoverageAllowsDocumentedFixedGrantAndTransfer(t *testing.T) {
	// Synthetic second convention. Its two source clauses are already audited.
	// It stipulates a fixed grant, acknowledges receipt and gives no deadline.
	proof := shared.PDFPassage{Page: 1, Excerpt: "La subvention forfaitaire de 2 000 € a été créditée le 2 juin."}
	fixed := shared.SourceFact{ID: "forfait", Kind: "FINANCE", Evidence: proof, Status: "RECU",
		Money: &shared.SourceMoney{Cents: new(int64(200000)), Category: "SUBVENTION", Role: "MONTANT"}}
	pdfHash := digest([]byte("synthetic convention"))
	payload := inventoryPayload{Source: shared.SourceFacts{PDFSHA256: pdfHash, Facts: []shared.SourceFact{fixed}},
		Coverage: []inventoryCoverage{
			{Slot: "conditions", State: "ABSENT_DE_LA_SOURCE", Reason: "No conditions apply to this grant."},
			{Slot: "echeance", State: "ABSENT_DE_LA_SOURCE", Reason: "The document does not give a filing deadline."},
			{Slot: "encaissement", State: "ETABLI", FactIDs: []string{fixed.ID}},
		}}
	buf, err := json.Marshal(payload)
	require.NoError(t, err)
	sealed := verifiedInventory{data: buf, hash: digest(buf)}
	assessment := grantCandidateAssessment{Clauses: []grantClauseAssessment{{fixed.ID, "MATCH"}}, PaymentSourceIDs: []string{fixed.ID}}
	require.NoError(t, checkGrantCoverage(pdfHash, sealed, assessment))
	require.ErrorContains(t, checkGrantCoverage(digest([]byte("different convention")), sealed, assessment), "PDF version changed")
}
