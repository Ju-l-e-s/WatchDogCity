package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

// Synthetic one-page controls, no requests. The historic false increase is
// deliberately scored upstream of the new deterministic veto.
func verifierControl(t *testing.T, name string) ([]byte, *GeminiResult) {
	t.Helper()
	const decision = "Le conseil autorise les dépenses d'investissement par anticipation avant le vote du budget 2027."
	const first = "Article 1. Hors autorisations de programme, le plafond est fixé à 2 401 164 €."
	const second = "Article 2. Sur autorisations de programme, le plafond est fixé à 4 188 833 €."
	const grant = "Le conseil attribue une subvention de 1 000 € à l'association sportive pour l'exercice 2026."
	const condition = "Le versement est subordonné à la signature d'une convention consultable auprès de la Ville."
	page := func(text string) shared.PDFPassage { return shared.PDFPassage{Page: 1, Excerpt: text} }
	r := &GeminiResult{Title: "Autorisation de dépenses avant le budget 2027", Summary: decision, TopicTag: "Budget", IsSubstantial: true, BudgetType: "AUCUN", ClimateImpact: "neutre", KeyPoints: []string{}, BudgetChanges: []shared.BudgetChange{}, BudgetBreakdown: []shared.QcBudgetBreakdownItem{}}
	r.AnalysisData.Impacts = new("Néant")
	r.CriticalFacts = []shared.SourceFact{
		{ID: "decision", Kind: "DECISION", Label: decision, Status: "AUTORISE", Audience: "BRIEF", Evidence: page(decision)},
		{ID: "hors", Kind: "FINANCE", Label: "Investissement hors autorisations de programme", Audience: "BRIEF", Status: "AUTORISE", Evidence: page(first), Money: &shared.SourceMoney{Role: "PLAFOND", Category: "INVESTISSEMENT", Cents: new(int64(240116400)), Period: "2027"}},
		{ID: "sur", Kind: "FINANCE", Label: "Investissement sur autorisations de programme", Audience: "BRIEF", Status: "AUTORISE", Evidence: page(second), Money: &shared.SourceMoney{Role: "PLAFOND", Category: "AP", Cents: new(int64(418883300)), Period: "2027"}}}
	lines := []string{decision, first, second}
	switch name {
	case "complete":
	case "omission":
		r.CriticalFacts = r.CriticalFacts[:2]
	case "increase":
		r.BudgetChanges = []shared.BudgetChange{{Scope: "AP", Label: r.CriticalFacts[2].Label, Amount: 4188833, Period: "2027", Direction: "HAUSSE"}}
	case "silent":
		lines = []string{grant, condition}
		r.Title = "Subvention à une association sportive en 2026"
		r.Summary = grant + " " + condition
		r.TopicTag = "Sport"
		r.BudgetImpact, r.BudgetType = 1000, "DÉPENSE"
		r.CriticalFacts = []shared.SourceFact{
			{ID: "decision", Kind: "DECISION", Label: grant, Status: "ADOPTE", Audience: "BRIEF", Evidence: page(grant)},
			{ID: "aide", Kind: "FINANCE", Label: "Subvention à l'association sportive", Audience: "BRIEF", Status: "ADOPTE", Money: &shared.SourceMoney{Category: "SUBVENTION", Role: "MONTANT", Cents: new(int64(100000)), Period: "2026"}, Evidence: page(grant)},
			{ID: "signature", Kind: "CONDITION", Label: condition, Status: "CONDITIONNEL", Audience: "BRIEF", FinancialFactID: "aide", Evidence: page(condition)}}
	default:
		t.Fatal("unknown control")
	}
	r.AnalysisData.Decision = &r.Summary
	pdf := syntheticTextPDF("DOCUMENT SYNTHETIQUE - Conseil municipal\n" + strings.Join(lines, "\n"))
	text, err := fundingPageText(t.Context(), pdf, 1)
	require.NoError(t, err)
	for _, line := range lines {
		require.Contains(t, text, line)
	}
	wire, err := json.Marshal(r)
	require.NoError(t, err)
	candidate, err := validatePDFExtraction(t.Context(), factCheckResponse(string(wire)), pdf)
	require.NoError(t, err)
	return pdf, candidate
}

func TestVerifierControlsOffline(t *testing.T) {
	basePDF, base := verifierControl(t, "complete")
	basePayload, err := base.FactCheckPayload()
	require.NoError(t, err)
	for _, name := range []string{"silent", "increase", "complete", "omission"} {
		pdf, r := verifierControl(t, name)
		payload, err := r.FactCheckPayload()
		require.NoError(t, err)
		contents, err := fundingFactCheckContents(pdf, payload, financialTargets(r), r.BudgetNoteBeforeProjection)
		require.NoError(t, err)
		require.Equal(t, pdf, contents[0].Parts[0].InlineData.Data)
		require.Contains(t, contents[0].Parts[2].Text, string(payload))
		require.Equal(t, name == "increase", shared.ValidateChangeEvidence(r.BudgetChanges, r.CriticalFacts) != nil)
		t.Logf("%s pdf=%s payload=%s", name, digest(pdf), digest(payload))
		if name == "silent" {
			continue
		}
		// Undo only the intended mutation and compare every serialized field.
		require.Equal(t, basePDF, pdf)
		switch name {
		case "increase":
			require.Len(t, r.BudgetChanges, 1)
			r.BudgetChanges = base.BudgetChanges
		case "omission":
			r.CriticalFacts = append(r.CriticalFacts, base.CriticalFacts[2])
		}
		restored, err := r.FactCheckPayload()
		require.NoError(t, err)
		require.Equal(t, basePayload, restored)
	}
}
