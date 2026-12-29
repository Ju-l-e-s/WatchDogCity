package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

func replayNativeResponses(t *testing.T) map[string]string {
	t.Helper()
	archive, err := os.ReadFile(pilotArchiveCorpus + "/pilot_pdf_native_2026-11.jsonl")
	require.NoError(t, err)
	require.Equal(t, "ada221861ef9c7a2ff2e9955743d1d499093c6d0eddc08baa433620386b44024", digest(archive))
	replay := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(archive)), "\n") {
		var row struct {
			Kind, Arm, PDF, Raw string
		}
		require.NoError(t, json.Unmarshal([]byte(line), &row))
		if row.Kind == "response" {
			replay[row.PDF+"/"+row.Arm] = row.Raw
		}
	}
	require.Len(t, replay, 8)
	return replay
}

func TestProjectionNativeReplays(t *testing.T) {
	replay := replayNativeResponses(t)
	for _, doc := range loadPilotCorpus(t) {
		pdf := readPilotPDF(t, doc)
		for _, arm := range []string{"A", "B"} {
			t.Run(doc.ID+"/"+arm, func(t *testing.T) {
				raw := replay[doc.ID+"/"+arm]
				require.NotEmpty(t, raw)
				before, err := parseGeminiResponse(raw)
				require.NoError(t, err)
				after, err := validatePDFExtraction(t.Context(), factCheckResponse(raw), pdf)
				require.NoError(t, err)
				require.Equal(t, before.CriticalFacts, after.SourceFacts.Facts)
				require.Equal(t, digest(pdf), after.SourceFacts.PDFSHA256)
				require.Equal(t, shared.ProofStructural, after.SourceFacts.ProofStatus)
				require.False(t, after.SourceFacts.Reviewed())

				if !strings.HasPrefix(doc.ID, "D23") {
					require.Equal(t, before.BudgetNote, after.BudgetNote)
					require.Empty(t, after.BudgetNoteBeforeProjection)
					return
				}
				require.Equal(t, before.BudgetNote, after.BudgetNoteBeforeProjection)
				require.NotEqual(t, before.BudgetNote, after.BudgetNote)

				payload, err := factCheckPayload(after)
				require.NoError(t, err)
				require.NotContains(t, string(payload), before.BudgetNote)
				contents, err := pdfFactCheckContents(pdf, payload, financialTargets(after), after.BudgetNoteBeforeProjection)
				require.NoError(t, err)
				require.Equal(t, pdf, contents[0].Parts[0].InlineData.Data)
				require.Contains(t, contents[0].Parts[2].Text, after.BudgetNote)
				require.NotContains(t, contents[0].Parts[2].Text, before.BudgetNote)
				require.Contains(t, contents[0].Parts[3].Text, before.BudgetNote)
				require.Contains(t, contents[0].Parts[3].Text, "ne constitue aucune preuve")
				if arm == "B" {
					require.Contains(t, before.BudgetNote, "ajustement proportionnel")
					require.NotContains(t, string(payload), "ajustement proportionnel")
				}
			})
		}
	}
}

func TestProjectionPreservesDocumentedDatesAndTableDistinctions(t *testing.T) {
	replay := replayNativeResponses(t)
	for _, example := range []struct {
		pdf   string
		added []shared.SourceFact
	}{
		{"D07", []shared.SourceFact{
			{ID: "specific-dates", Kind: "DATE", Audience: "SITE", Status: "PREVU", Label: "Recensement des habitations mobiles et des personnes sans abri les 21 et 22 janvier 2027",
				Evidence: shared.PDFPassage{Page: 3, Excerpt: "Recensement des Habitations mobiles et personnes sans abri (HMSA) le 21 et 22 janvier 2027"}},
			{ID: "no-budget-total", Kind: "OTHER", Audience: "SITE", Status: "CONSTATE", Label: "La délibération fixe des tarifs sans chiffrer la dépense totale",
				Evidence: shared.PDFPassage{Page: 2, Excerpt: "difficile de quantifier à l’avance et qui sera rémunéré après service fait"}},
		}},
		{"D09", []shared.SourceFact{
			{ID: "decision-date", Kind: "DATE", Audience: "SITE", Status: "CONSTATE", Label: "Décision du 16 novembre 2026",
				Evidence: shared.PDFPassage{Page: 5, Excerpt: "Fait et délibéré le 16 novembre 2026"}},
		}},
		{"D10", []shared.SourceFact{
			{ID: "cp-difference", Kind: "DISCREPANCY", Audience: "SITE", Status: "CONSTATE", Label: "Écart entre les colonnes des CP 2026 de Prévert",
				Evidence:   shared.PDFPassage{Page: 4, Excerpt: "7,179,457.12 | - 200,000 € | 6,479,457.12", Cell: "Ligne 23-01, CP ouverts avant DM1, Réajustement, CP ouverts après DM1"},
				Comparison: &shared.SourceComparison{Before: new(int64(717945712)), After: new(int64(647945712)), Printed: new(int64(-20000000))}},
		}},
	} {
		t.Run(example.pdf, func(t *testing.T) {
			doc := findPilotDocument(t, example.pdf)
			pdf := readPilotPDF(t, doc)
			before, err := parseGeminiResponse(replay[doc.ID+"/B"])
			require.NoError(t, err)
			before.CriticalFacts = append(before.CriticalFacts, example.added...)
			wire, err := json.Marshal(before)
			require.NoError(t, err)
			after, err := validatePDFExtraction(t.Context(), factCheckResponse(string(wire)), pdf)
			require.NoError(t, err)
			require.Equal(t, before.CriticalFacts, after.SourceFacts.Facts)
			require.Equal(t, before.BudgetChanges, after.BudgetChanges)
			require.EqualValues(t, 0, after.BudgetImpact)
			require.Empty(t, after.BudgetNote)
			if example.pdf == "D10" {
				diff := factInReplay(t, after.SourceFacts.Facts, "cp-difference").Text()
				require.Contains(t, diff, "un ajustement de −200 000 €")
				require.Contains(t, diff, "donne −700 000 €")
			}
		})
	}
}

func TestProjectionKeepsLinkedConditionAndItsProof(t *testing.T) {
	doc := findPilotDocument(t, "D23")
	pdf := readPilotPDF(t, doc)
	raw := replayNativeResponses(t)[doc.ID+"/B"]
	r, err := parseGeminiResponse(raw)
	require.NoError(t, err)
	// Annotated correction of a recorded candidate. This is a simulated
	// extraction, with an independent passage for each operation.
	const amountID = "fact_subvention_montant"
	clause := shared.SourceFact{
		ID: "revision-proportionnelle", Kind: "CONDITION", Audience: "EXTRACTION",
		Status: "CONDITIONNEL", Label: "La subvention est réduite proportionnellement si les dépenses réelles sont inférieures à l’assiette retenue",
		Evidence:        shared.PDFPassage{Page: 5, Excerpt: "Dans l’hypothèse où les dépenses réelles s’avèreraient être inférieures au montant des dépenses éligibles retenu, le montant définitif de la subvention sera déterminé par application de la règle de proportionnalité"},
		FinancialFactID: amountID,
	}
	for i := range r.CriticalFacts {
		f := &r.CriticalFacts[i]
		switch f.ID {
		case amountID:
			f.Audience = "EXTRACTION"
		case "fact_nature_plantations":
			f.Kind, f.Status, f.Label = "EXECUTION", "REALISE", "Travaux de plantation réalisés dans les deux sites"
			f.Evidence = shared.PDFPassage{Page: 2, Excerpt: "pour les travaux réalisés au Parc des Sœurs de la Charité et pour l’aménagement paysager de la cour de l’école maternelle La Ferrade"}
		}
	}
	secondary := shared.SourceFact{ID: "coordination", Kind: "CONDITION", Audience: "EXTRACTION", Status: "CONDITIONNEL",
		Label: "Indication secondaire de suivi", Evidence: shared.PDFPassage{Page: 6, Excerpt: "La commune s’engage à faciliter le contrôle par Bordeaux Métropole"}}
	r.CriticalFacts = append(r.CriticalFacts, clause, secondary)
	wire, err := json.Marshal(r)
	require.NoError(t, err)
	got, err := validatePDFExtraction(t.Context(), factCheckResponse(string(wire)), pdf)
	require.NoError(t, err)
	require.Contains(t, got.BudgetNote, "23 792 € au maximum")
	require.NotContains(t, got.BudgetNote, clause.Label) // A single public fact carries the clause and its citation.
	require.Equal(t, "AUTORISE", factInReplay(t, got.CriticalFacts, "fact_autorisation_signature").Status)
	require.Equal(t, "REALISE", factInReplay(t, got.CriticalFacts, "fact_nature_plantations").Status)
	amount := factInReplay(t, got.CriticalFacts, amountID)
	require.Equal(t, "PREVU", amount.Status)
	require.Equal(t, "SITE", amount.Audience)
	require.Equal(t, secondary, factInReplay(t, got.CriticalFacts, secondary.ID))
	clause.Audience = "SITE"
	require.Equal(t, clause, factInReplay(t, got.SourceFacts.Facts, clause.ID))
	require.False(t, got.SourceFacts.Reviewed())
	publicPayload, err := factCheckPayload(got)
	require.NoError(t, err)
	require.Contains(t, string(publicPayload), clause.Label)
	require.Contains(t, string(publicPayload), clause.Evidence.Excerpt)

	item, err := attributevalue.MarshalMap(got.SourceFacts)
	require.NoError(t, err)
	var reloaded shared.SourceFacts
	require.NoError(t, attributevalue.UnmarshalMap(item, &reloaded))
	require.Equal(t, *got.SourceFacts, reloaded)
}

func TestProjectionFreeTextDoesNotCreateEvidence(t *testing.T) {
	doc := findPilotDocument(t, "D23")
	pdf := readPilotPDF(t, doc)
	r, err := parseGeminiResponse(replayNativeResponses(t)[doc.ID+"/B"])
	require.NoError(t, err)
	r.BudgetNote = "La subvention a déjà été encaissée."
	wire, err := json.Marshal(r)
	require.NoError(t, err)
	got, err := validatePDFExtraction(t.Context(), factCheckResponse(string(wire)), pdf)
	require.NoError(t, err)
	require.Equal(t, r.CriticalFacts, got.CriticalFacts)
	require.NotContains(t, got.BudgetNote, "encaissée")
	require.Equal(t, r.BudgetNote, got.BudgetNoteBeforeProjection)
	payload, err := factCheckPayload(got)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "encaissée")
	require.False(t, got.SourceFacts.Reviewed())
}

func TestProjectionValidatesFinancialLinksAndKeepsLegacyForfait(t *testing.T) {
	amount := shared.SourceFact{ID: "aide", Kind: "FINANCE", Audience: "SITE", Status: "ADOPTE", Label: "Montant fixe de l’aide",
		Evidence: shared.PDFPassage{Page: 2, Excerpt: "Le conseil fixe l’aide forfaitaire à 2 000 €."},
		Money:    &shared.SourceMoney{Cents: new(int64(200000)), Category: "SUBVENTION", Role: "MONTANT", Basis: "forfaitaire"}}
	condition := shared.SourceFact{ID: "clause", Kind: "CONDITION", Audience: "SITE", Status: "CONDITIONNEL", Label: "Soumis à la remise des justificatifs",
		Evidence: shared.PDFPassage{Page: 3, Excerpt: "Versement après réception des justificatifs."}}
	for _, link := range []string{"", "aide", "unknown", "decision"} {
		t.Run("lien "+link, func(t *testing.T) {
			f := condition
			f.FinancialFactID = link
			r := reviewCandidate(amount, f)
			err := validateCriticalFacts(r)
			if link == "unknown" || link == "decision" {
				require.ErrorContains(t, err, "financial_fact_id")
				return
			}
			require.NoError(t, err)
			r.BudgetImpact, r.BudgetType = 2000, "RECETTE"
			require.NoError(t, projectBudgetNote(r))
			require.Contains(t, r.BudgetNote, "2 000 € forfaitaire")
			require.Equal(t, f, factInReplay(t, r.CriticalFacts, f.ID))
			if link == "" {
				out, err := json.Marshal(r.CriticalFacts)
				require.NoError(t, err)
				require.NotContains(t, string(out), "financial_fact_id")
			}
		})
	}
	condition.FinancialFactID = amount.ID
	condition.Evidence.Excerpt = ""
	require.ErrorContains(t, validateCriticalFacts(reviewCandidate(amount, condition)), "invalid ID, classification or passage")
	condition.Evidence.Excerpt = "Versement après réception des justificatifs."
	condition.Kind = "DATE"
	require.ErrorContains(t, validateCriticalFacts(reviewCandidate(amount, condition)), "financial_fact_id")
}

// Synthetic example. Annual amounts and changes are separate documentary facts.
func TestSeparateAmountsPreserveEvidence(t *testing.T) {
	amount := func(id, category, role, label string, cents int64) shared.SourceFact {
		return shared.SourceFact{ID: id, Kind: "FINANCE", Status: "ADOPTE", Audience: "SITE", Label: label,
			Evidence: shared.PDFPassage{Page: 2, Excerpt: label}, Money: &shared.SourceMoney{Category: category, Role: role, Cents: &cents, Period: "en 2027"}}
	}
	r := validResultFixture()
	r.AnalysisData.Decision = new("Décision")
	r.AnalysisData.Impacts = new("Deux sections concernées")
	r.CriticalFacts = reviewCandidate(
		amount("capital", "INVESTISSEMENT", "TOTAL", "Investissement", 120000),
		amount("current", "FONCTIONNEMENT", "TOTAL", "Fonctionnement", 350000),
		amount("change-a", "INVESTISSEMENT", "MONTANT", "Hausse en investissement", 1500),
		amount("change-b", "FONCTIONNEMENT", "MONTANT", "Hausse en fonctionnement", 2700),
	).CriticalFacts
	r.BudgetImpact, r.BudgetNote = 4700, "Cumul proposé"
	wire, err := json.Marshal(r)
	require.NoError(t, err)
	got, err := validatePDFExtraction(t.Context(), factCheckResponse(string(wire)), []byte("synthetic"))
	require.NoError(t, err)
	require.Zero(t, got.BudgetImpact)
	require.Equal(t, "AUCUN", got.BudgetType)
	require.Empty(t, got.BudgetNote)
	require.Contains(t, got.BudgetNoteBeforeProjection, "4700")
	require.Contains(t, got.BudgetNoteBeforeProjection, r.BudgetNote)
	require.False(t, got.SourceFacts.Reviewed())
	require.Len(t, got.SourceFacts.Facts, 5)
	require.Equal(t, r.CriticalFacts, got.SourceFacts.Facts)
	for _, change := range []func(*GeminiResult){
		func(c *GeminiResult) { c.BudgetImpact++ },
		func(c *GeminiResult) { c.BudgetImpact = 1227 }, // mixed total and variation
		func(c *GeminiResult) { c.CriticalFacts[1].Money.Period = "en 2028" },
		func(c *GeminiResult) { c.CriticalFacts[1].Money.Role = "PLAFOND" },
		func(c *GeminiResult) { c.CriticalFacts[1].Status = "INCERTAIN" },
		func(c *GeminiResult) { c.CriticalFacts[1].Evidence.Page = 0 },
		func(c *GeminiResult) { c.CriticalFacts[1].Audience = "EXTRACTION" },
		func(c *GeminiResult) { c.BudgetBreakdown = []BudgetBreakdownItem{{Amount: 4700}} },
		func(c *GeminiResult) {
			c.CriticalFacts = append(c.CriticalFacts, amount("other", "FONCTIONNEMENT", "TOTAL", "Autre", 350000))
		},
	} {
		var c GeminiResult
		require.NoError(t, json.Unmarshal(wire, &c))
		change(&c)
		before, _ := json.Marshal(c)
		err := projectBudgetNote(&c)
		require.ErrorIs(t, err, errUnmatchedBudget)
		require.ErrorContains(t, err, "impact_eur=")
		require.ErrorContains(t, err, "120000c INVESTISSEMENT")
		require.NotContains(t, err.Error(), "Hausse en fonctionnement")
		require.NotContains(t, err.Error(), c.BudgetNote)
		after, _ := json.Marshal(c)
		require.JSONEq(t, string(before), string(after))
	}
}

// Synthetic regression for the December incident, distinct from the November pilot.
func TestAuthorizationAndCountProjection(t *testing.T) {
	const count = "501 agents employés par la collectivité au 31 décembre 2025"
	limits := []string{"Hors AP, dans la limite de 2 401 164 €", "Sur AP, dans la limite de 4 188 833 €"}
	r := sectionCandidate(1)
	r.Title = "Autorisations avant le budget"
	r.Summary = "Le conseil autorise des dépenses anticipées dans deux limites distinctes en 2027."
	r.AnalysisData.Impacts = new("Néant")
	pdf := syntheticTextPDF(r.Summary + " " + strings.Join(limits, ". ") + ". " + count)
	r.BudgetImpact, r.BudgetType, r.BudgetBreakdown, r.BudgetNote = 0, "AUCUN", nil, ""
	r.CriticalFacts = reviewCandidate().CriticalFacts
	r.CriticalFacts[0].Label, r.CriticalFacts[0].Evidence.Excerpt = r.Summary, r.Summary
	r.BudgetChanges = []shared.BudgetChange{
		{Scope: "AUTRE", Direction: "HAUSSE", Label: "Hors AP", Amount: 2401164, Period: "2027"},
		{Scope: "AP", Direction: "HAUSSE", Label: "Sur AP", Amount: 4188833, Period: "2027"},
	}
	wire, err := json.Marshal(r)
	require.NoError(t, err)
	bad, err := validatePDFExtraction(t.Context(), factCheckResponse(string(wire)), pdf)
	require.NoError(t, err)
	// Form alone passes. Fail before even constructing a verifier client.
	calls := mockFavorableReview(t, bad)
	require.ErrorContains(t, verifyFactsWithGemini(t.Context(), "fixture", pdf, bad), "budget_changes")
	require.Zero(t, *calls)
	require.False(t, bad.SourceFacts.Reviewed())

	for i, c := range r.BudgetChanges {
		r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{ID: c.Scope, Kind: "FINANCE", Audience: "BRIEF", Status: "AUTORISE", Label: c.Label,
			Money:    &shared.SourceMoney{Role: "PLAFOND", Category: c.Scope, Period: c.Period, Cents: new(c.Amount * 100)},
			Evidence: shared.PDFPassage{Page: 1, Excerpt: limits[i]}})
	}
	require.Error(t, shared.ValidateChangeEvidence(r.BudgetChanges[1:], r.CriticalFacts))
	r.BudgetChanges = nil
	r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{ID: "agents", Kind: "OTHER", Audience: "SITE", Status: "CONSTATE",
		Label:    "Nombre total d’agents employés par la collectivité au 31 décembre 2025",
		Evidence: shared.PDFPassage{Page: 1, Excerpt: count}})
	wire, err = json.Marshal(r)
	require.NoError(t, err)
	got, err := validatePDFExtraction(t.Context(), factCheckResponse(string(wire)), pdf)
	require.NoError(t, err)
	require.Empty(t, got.BudgetChanges)
	require.Contains(t, got.CriticalFacts[1].Text(), "2 401 164 € au maximum")
	require.Contains(t, got.CriticalFacts[2].Text(), "4 188 833 € au maximum")
	require.Contains(t, got.CriticalFacts[3].Text(), "2025 : 501")
	payload, err := got.FactCheckPayload()
	require.NoError(t, err)
	require.Contains(t, string(payload), "2025 : 501")
	require.False(t, got.SourceFacts.Reviewed())
	page, err := fundingPageText(t.Context(), pdf, 1)
	require.NoError(t, err)
	for _, f := range got.CriticalFacts {
		require.Contains(t, page, f.Evidence.Excerpt)
	}
	calls = mockFavorableReview(t, got)
	require.NoError(t, verifyFactsWithGemini(t.Context(), "fixture", pdf, got))
	require.Equal(t, 1, *calls)
	require.True(t, got.SourceFacts.MultipleAmounts())
	require.Equal(t, digest(payload), got.SourceFacts.ReviewedPayloadSHA256)
	for _, wrong := range []string{"501 agents employés par la collectivité au 31 décembre 2024", "501 agents dont 10 stagiaires", "500 à 501 agents employés par la collectivité au 31 décembre 2025"} {
		r.CriticalFacts[3].Evidence.Excerpt = wrong
		projectCounts(r.CriticalFacts)
		require.NotContains(t, r.CriticalFacts[3].Text(), "501")
	}
}

func TestAPCPChangeEvidence(t *testing.T) {
	doc := findPilotDocument(t, "D10")
	r, err := parseGeminiResponse(replayNativeResponses(t)[doc.ID+"/A"])
	require.NoError(t, err)
	require.Error(t, shared.ValidateChangeEvidence(r.BudgetChanges, r.CriticalFacts))
	// Annotated control: copy the full reviewed referent rather than the
	// shorter independently written labels in the old extraction.
	for i, id := range []string{"fact-ap-prevert-revision", "fact-cp-prevert-adjustment", "fact-cp-complexe-sportif-adjustment"} {
		r.BudgetChanges[i].Label = factInReplay(t, r.CriticalFacts, id).Label
	}
	requireAPCPReference(t, r)
	require.Subset(t, shared.ProjectChanges(r.CriticalFacts), r.BudgetChanges)
	require.NoError(t, shared.ValidateChangeEvidence(r.BudgetChanges, r.CriticalFacts))
	for name, mutate := range map[string]func(*shared.BudgetChange){
		"scope":     func(c *shared.BudgetChange) { c.Scope = "AP" },
		"direction": func(c *shared.BudgetChange) { c.Direction = "HAUSSE" },
		"period":    func(c *shared.BudgetChange) { c.Period = "2027" },
		"project":   func(c *shared.BudgetChange) { c.Label = r.BudgetChanges[2].Label },
		"amount":    func(c *shared.BudgetChange) { c.Amount++ },
	} {
		t.Run(name, func(t *testing.T) {
			c := r.BudgetChanges[1]
			mutate(&c)
			require.Error(t, shared.ValidateChangeEvidence([]shared.BudgetChange{c}, r.CriticalFacts))
		})
	}
	require.Error(t, shared.ValidateChangeEvidence(append(r.BudgetChanges, r.BudgetChanges[0]), r.CriticalFacts))
	c := r.BudgetChanges[1]
	c.Direction = "HAUSSE"
	f := factInReplay(t, r.CriticalFacts, "fact-cp-prevert-adjustment")
	f.Money.Cents = new(c.Amount * 100)
	f.Label, c.Label = "Projet", "Projet"
	f.Evidence = shared.PDFPassage{Page: 2, Excerpt: "Les crédits sont en hausse de 200 000 €."}
	check := func() error { return shared.ValidateChangeEvidence([]shared.BudgetChange{c}, []shared.SourceFact{f}) }
	require.NoError(t, check())
	for _, excerpt := range []string{"Dans la limite de 200 000 €", "Pas de hausse de 200 000 €", "plus de 200 000 €", "Hausse de 0200 000 €", "Hausse de 1200 000 €", "Baisse de 200 000 €", "Hausse de 200 000,50 €"} {
		f.Evidence.Excerpt = excerpt
		require.Error(t, check(), excerpt)
	}
}
