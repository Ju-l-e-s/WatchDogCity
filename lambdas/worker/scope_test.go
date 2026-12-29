package main

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

// Synthetic acts. Only rendered fields may cover dates from the source.
func TestCalendarCoverageByArticle(t *testing.T) {
	const text = "Article 1 : Marché - calendrier suivant pour 2028 : le 1er août, les 3, 10 et 17 décembre. Article 2 : Port - calendrier 2028 : le 4 avril, le 12 juin et le 9 septembre."
	pdf := syntheticTextPDF(text)
	r := &GeminiResult{Title: "Calendrier 2028", CriticalFacts: []shared.SourceFact{
		{Kind: "DECISION", Label: "Adoption des deux calendriers", Audience: "BRIEF", Evidence: shared.PDFPassage{Page: 1, Excerpt: text}},
		{Kind: "DATE", Label: "Marché 2028, le 1 aout et les 3, 10 et 17 décembre", Audience: "SITE"},
		{Kind: "DATE", Label: "Port 2028, le 4 avril, le 12 juin et le 9 septembre", Audience: "SITE"},
	}}
	require.NoError(t, checkPublicDates(t.Context(), pdf, r))
	r.CriticalFacts[2].Audience = "EXTRACTION"
	require.ErrorIs(t, checkPublicDates(t.Context(), pdf, r), errFactCheckReview)
	r.CriticalFacts[2].Audience = "SITE"
	for _, bad := range []string{"2028, 1er août et 3, 10 décembre", "2029, 1er août et 3, 10 et 17 décembre", "4 dates en 2028"} {
		r.CriticalFacts[1].Label = bad
		require.ErrorIs(t, checkPublicDates(t.Context(), pdf, r), errFactCheckReview)
	}
}

func TestSeparatePeriods(t *testing.T) {
	const prep = "Location du 2 mars au 20 avril 2029"
	const open = "Ouverture du 5 mars 2029 au 20 avril 2029"
	pdf := syntheticTextPDF(prep + "\n" + open)
	r := &GeminiResult{Summary: "Ouverture du 2 mars 2029 au 20 avril 2029", CriticalFacts: []shared.SourceFact{
		{Kind: "DATE", Audience: "BRIEF", Label: prep, Evidence: shared.PDFPassage{Page: 1, Excerpt: open}},
	}}
	require.ErrorIs(t, checkPublicDates(t.Context(), pdf, r), errFactCheckReview)
	r.Summary = open
	require.NoError(t, checkPublicDates(t.Context(), pdf, r))
	r.Summary = "Ouverture du 5 mars 2028 au 20 avril 2029"
	require.ErrorIs(t, checkPublicDates(t.Context(), pdf, r), errFactCheckReview)
}

func TestScopeRequiresEvidence(t *testing.T) {
	for _, claim := range []string{
		"Exonérations pour les commerces", "Autorisation sous réserve de financement",
		"Inscription du 2 mars au 20 avril 2029", "Transfert des contrats à la commune",
	} {
		targets := financialTargets(&GeminiResult{Summary: claim})
		require.Equal(t, "SCOPE", targets["summary"].Mode)
		for _, status := range []string{"SUPPORTED", "NO_COMPLETED_TRANSFER"} {
			pending, err := pendingFinancialChecks(targets, []financialCheck{{Field: "summary", Status: status}})
			require.NoError(t, err)
			require.Contains(t, pending, "summary")
		}
	}
	for _, claim := range []string{"Demande de permis transmise hier", "La commune lance les travaux du parc."} {
		r := &GeminiResult{KeyPoints: []string{claim}, CriticalFacts: []shared.SourceFact{
			{Kind: "EXECUTION", Audience: "SITE", Label: claim, Status: "AUTORISE", Evidence: shared.PDFPassage{Page: 1, Excerpt: "Autorisation de déposer un dossier"}},
		}}
		check := func() error { return checkScopeFacts(r, financialTargets(r)) }
		require.ErrorIs(t, check(), errFactCheckReview)
		r.CriticalFacts[0].Status = "REALISE"
		require.ErrorIs(t, check(), errFactCheckReview)
		r.CriticalFacts[0].Evidence.Excerpt = claim
		require.NoError(t, check())
		r.CriticalFacts[0].Audience = "EXTRACTION"
		require.ErrorIs(t, check(), errFactCheckReview)
	}
	for _, text := range []string{"La demande sera transmise.", "La demande n'a pas été déposée.", "La ville s'engage à financer les travaux."} {
		r := &GeminiResult{Summary: text}
		require.NoError(t, checkScopeFacts(r, financialTargets(r)))
	}
}

func TestSingleGrantSignatureLink(t *testing.T) {
	const grant = "Article 1 : D'attribuer une subvention exceptionnelle de 1 200,50 €"
	const clause = "Le versement de cette subvention sera subordonné à la signature d'une convention."
	const text = grant + " au club. " + clause
	for _, tc := range []struct {
		source string
		amount int64
		want   string
	}{
		{text, 120050, "aide"},
		{text, 120000, ""},
		{text + " " + grant + " au syndicat.", 120050, ""},
		{grant, 120050, ""},
		{clause, 120050, ""},
	} {
		r := &GeminiResult{CriticalFacts: []shared.SourceFact{
			{ID: "aide", Audience: "BRIEF", Kind: "FINANCE", Status: "ADOPTE", Evidence: shared.PDFPassage{Page: 1, Excerpt: grant}, Money: &shared.SourceMoney{Role: "MONTANT", Category: "SUBVENTION", Cents: &tc.amount}},
			{ID: "condition", Audience: "SITE", Kind: "CONDITION", Status: "CONDITIONNEL", Evidence: shared.PDFPassage{Page: 1, Excerpt: clause}},
		}}
		linkGrantSignature(t.Context(), syntheticTextPDF(tc.source), r)
		require.Equal(t, tc.want, r.CriticalFacts[1].FinancialFactID)
		require.Empty(t, r.FactCheckModel)
		r.CriticalFacts[1].FinancialFactID = ""
		r.CriticalFacts[1].Status = ""
		linkGrantSignature(t.Context(), syntheticTextPDF(tc.source), r)
		require.Equal(t, tc.want, r.CriticalFacts[1].FinancialFactID)
		r.CriticalFacts[1].FinancialFactID = ""
		r.CriticalFacts = append(r.CriticalFacts, r.CriticalFacts[0])
		linkGrantSignature(t.Context(), syntheticTextPDF(text), r)
		require.Empty(t, r.CriticalFacts[1].FinancialFactID)
	}
}

// Synthetic exemption. A policy objective cannot supply an eligibility rule.
func TestExemptionClaimRequiresPublicCondition(t *testing.T) {
	r := &GeminiResult{Summary: "Exonérations pour les familles sous condition de ressources."}
	check := func() error { return checkScopeFacts(r, financialTargets(r)) }
	require.ErrorIs(t, check(), errFactCheckReview)
	r.CriticalFacts = []shared.SourceFact{{Kind: "CONDITION", Audience: "SITE", Label: "Inscription avant juin"}}
	require.ErrorIs(t, check(), errFactCheckReview)
	r.CriticalFacts[0].Label = "Familles exonérées sous condition de ressources"
	require.NoError(t, check())
	r.CriticalFacts[0].Audience = "EXTRACTION"
	require.ErrorIs(t, check(), errFactCheckReview)
	r.Summary = "Révision des exonérations pour 2028."
	require.NoError(t, check())
}

func TestApprovalMustRemainVisible(t *testing.T) {
	r := &GeminiResult{Summary: "Ouverture prévue en septembre.", CriticalFacts: []shared.SourceFact{
		{Kind: "DECISION", Audience: "BRIEF", Label: "Ouverture en septembre", Evidence: shared.PDFPassage{Page: 2, Excerpt: "Ouverture sous réserve de l’autorisation de la préfecture."}},
		{Kind: "CONDITION", Audience: "EXTRACTION", Label: "Sous réserve de l'autorisation de la préfecture"},
	}}
	check := func() error { return checkScopeFacts(r, financialTargets(r)) }
	require.ErrorIs(t, check(), errFactCheckReview)
	r.CriticalFacts[1].Audience = "SITE"
	require.NoError(t, check())
	r.CriticalFacts = r.CriticalFacts[:1]
	r.KeyPoints = []string{"Sous réserve de financement."}
	require.ErrorIs(t, check(), errFactCheckReview)
	r.KeyPoints = []string{"Ouverture sous réserve de l'accord de la préfecture."}
	require.NoError(t, check())
}
