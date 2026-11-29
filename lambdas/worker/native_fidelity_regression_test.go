package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

func readPDFTextReplay(t *testing.T) map[string][]shared.SourceFact {
	t.Helper()
	data, err := os.ReadFile(pilotArchiveCorpus + "/pilot_pdf_text_2026-11.jsonl")
	require.NoError(t, err)
	require.Equal(t, "eb41fd0025652067a96972aa11093cac1c71ff071a6313e363dfb9a4638ff552", digest(data))
	replay := make(map[string][]shared.SourceFact)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var row struct {
			Kind, PDF, Arm, Raw string
			Model               string `json:"model_version"`
		}
		require.NoError(t, json.Unmarshal([]byte(line), &row))
		if row.Kind != "response" {
			continue
		}
		require.Equal(t, shared.GeminiFlashModel, row.Model)
		var result struct {
			Facts []shared.SourceFact `json:"critical_facts"`
		}
		require.NoError(t, json.Unmarshal([]byte(row.Raw), &result))
		replay[row.PDF[:3]+"/"+row.Arm] = result.Facts
	}
	require.Len(t, replay, 8)
	return replay
}

func factInReplay(t *testing.T, facts []shared.SourceFact, id string) shared.SourceFact {
	t.Helper()
	for _, fact := range facts {
		if fact.ID == id {
			return fact
		}
	}
	t.Fatalf("missing recorded fact %q", id)
	return shared.SourceFact{}
}

func reviewCandidate(facts ...shared.SourceFact) *GeminiResult {
	decision := shared.SourceFact{
		ID: "decision", Kind: "DECISION", Audience: "BRIEF", Status: "ADOPTE",
		Label: "Approbation de la décision", Evidence: shared.PDFPassage{Page: 1, Excerpt: "Le conseil approuve la décision."},
	}
	return &GeminiResult{CriticalFacts: append([]shared.SourceFact{decision}, facts...)}
}

func TestNativeFidelityReplaysRawFailures(t *testing.T) {
	replay := readPDFTextReplay(t)
	require.Equal(t, "critical_facts", deliberationSchema.PropertyOrdering[0])
	for arm, id := range map[string]string{"A": "portee-arbres-plantes", "B": "civic-scope-plantations"} {
		f := factInReplay(t, replay["D23/"+arm], id)
		require.Equal(t, "PREVU", f.Status)
		require.Contains(t, f.Evidence.Excerpt, "495 arbres est planté")
		for _, claim := range replay["D23/"+arm] {
			require.NotEqual(t, "RECU", claim.Status)
		}
	}

	// This benchmark omitted diffusion levels from its schema. Supply that
	// metadata only, keeping the recorded amounts and passages unchanged.
	actual := factInReplay(t, replay["D10/A"], "discrepancy_cp_prevert")
	actual.Audience = "SITE"
	require.NoError(t, validateCriticalFacts(reviewCandidate(actual)))
	require.Equal(t, int64(-70_000_000), *actual.Comparison.After-*actual.Comparison.Before)
	require.Equal(t, int64(-20_000_000), *actual.Comparison.Printed)

	inconsistent := factInReplay(t, replay["D10/B"], "DISCREPANCY_TOTAL_CP_OUVERT_SOMME")
	inconsistent.Audience = "SITE"
	require.Nil(t, inconsistent.Comparison)
	require.ErrorIs(t, validateCriticalFacts(reviewCandidate(inconsistent)), errFactCheckReview)

	// A genuine unresolved ambiguity can be preserved without supplying
	// manufactured amounts. Conversely, equal differences establish no gap.
	uncertain := inconsistent
	uncertain.Status = "INCERTAIN"
	uncertain.Label = "Relation entre les colonnes à clarifier"
	r := reviewCandidate(uncertain)
	require.NoError(t, validateCriticalFacts(r))
	require.Equal(t, uncertain, r.CriticalFacts[1])
	regular := actual
	comparison := *actual.Comparison
	comparison.Printed = new(*comparison.After - *comparison.Before)
	regular.Comparison = &comparison
	require.ErrorContains(t, validateCriticalFacts(reviewCandidate(regular)), "invalid documentary discrepancy")

	// A price per form is a real fact, but it cannot become the headline
	// cost of a programme whose total was not given.
	rate := factInReplay(t, replay["D07/A"], "tarif-feuille-logement")
	rate.Audience = "SITE"
	r = reviewCandidate(rate)
	require.NoError(t, validateCriticalFacts(r))
	require.NoError(t, projectBudgetNote(r))
	require.Empty(t, r.BudgetNote)
	r.BudgetImpact, r.BudgetType = 2, "DÉPENSE"
	require.ErrorIs(t, projectBudgetNote(r), errFactCheckReview)
}

func TestNativeFidelitySeparateWorksAndFunding(t *testing.T) {
	doc := findPilotDocument(t, "D23")
	annotations := make(map[string]pilotAnnotation)
	for _, fact := range doc.Facts {
		annotations[fact.ID] = fact
	}
	cap := pilotMoney(t, annotations, "D23-plafond", "Plafond de la subvention", "SUBVENTION", "PLAFOND", "", "", 2_379_200)
	cap.Status = "CONDITIONNEL"
	works := pilotFact(t, annotations, "D23-stade", "EXECUTION", "SITE", "Travaux de plantation réalisés", "REALISE")
	candidate := reviewCandidate(cap, works)
	candidate.BudgetImpact, candidate.BudgetType = 23792, "RECETTE"
	require.NoError(t, validateCriticalFacts(candidate))
	require.NoError(t, projectBudgetNote(candidate))
	require.Contains(t, candidate.BudgetNote, "23 792 € au maximum")
	require.Contains(t, candidate.BudgetNote, "sous conditions")
	require.NotContains(t, candidate.BudgetNote, "forfait")
	require.Equal(t, "REALISE", factInReplay(t, candidate.CriticalFacts, works.ID).Status)
	// No targeted request is added just because the document is a grant.
	report, err := parseFactCheckResponse(factCheckFixtureResponse(candidate.CriticalFacts))
	require.NoError(t, err)
	report.Financial = []financialCheck{{Field: "budget_note", Status: "SUPPORTED",
		Evidence: []shared.PDFPassage{{Page: 5, Excerpt: "23 792 € ; montant maximal de subvention"}}}}
	require.NoError(t, completePDFReview(context.Background(), report, candidate.CriticalFacts, financialTargets(candidate),
		func(context.Context, string, *genai.Schema) (string, error) {
			t.Fatal("should not add a call for a covered conditional amount")
			return "", nil
		}))

}

func TestNativeFidelityDocumentedForfaitAndTransfer(t *testing.T) {
	for _, tc := range []struct {
		name, stage, verdict, excerpt string
		want                          error
	}{
		{"forfait établi", "ADOPTE", "SUPPORTED", "Le conseil fixe l’aide forfaitaire à 2 000 €.", nil},
		{"paiement attesté", "RECU", "SUPPORTED", "La subvention forfaitaire de 2 000 € a été créditée le 2 juin.", nil},
		{"autorisation ne prouve pas paiement", "RECU", "UNSUPPORTED", "Article 1 : le conseil autorise la signature de la convention.", errFactCheckRejected},
	} {
		t.Run(tc.name, func(t *testing.T) {
			grant := shared.SourceFact{ID: "grant", Kind: "FINANCE", Audience: "SITE", Status: tc.stage, Label: "Subvention",
				Evidence: shared.PDFPassage{Page: 2, Excerpt: tc.excerpt}, Money: &shared.SourceMoney{Category: "SUBVENTION", Role: "MONTANT", Cents: new(int64(200000)), Basis: "forfaitaire"}}
			r := reviewCandidate(grant)
			require.NoError(t, validateCriticalFacts(r))
			targets := financialTargets(r)
			const field = "critical_facts[1]"
			require.Contains(t, targets, field)
			report, err := parseFactCheckResponse(factCheckFixtureResponse(r.CriticalFacts))
			require.NoError(t, err)
			report.Financial = []financialCheck{{Field: field, Status: "SUPPORTED", Evidence: []shared.PDFPassage{grant.Evidence}}}
			calls := 0
			err = completePDFReview(context.Background(), report, r.CriticalFacts, targets,
				func(_ context.Context, _ string, _ *genai.Schema) (string, error) {
					calls++
					result, err := json.Marshal(map[string]any{"financial_checks": []financialCheck{
						{Field: field, Status: tc.verdict, Evidence: []shared.PDFPassage{grant.Evidence}},
					}})
					return string(result), err
				})
			require.ErrorIs(t, err, tc.want)
			if tc.stage == "RECU" {
				require.Equal(t, 1, calls)
			} else {
				require.Zero(t, calls)
			}
		})
	}
}
