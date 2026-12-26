package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

func TestDocumentVoteRows(t *testing.T) {
	const text = "VOTANTS : 10 VOIX\nPour 8\nContre 0\nAbstentions 2\nNe participent pas au vote 3\nADOPTÉE À LA MAJORITÉ"
	position := func(i int) (float64, float64, bool) {
		y := 100 - 10*float64(strings.Count(text[:i], "\n"))
		if text[i] >= '0' && text[i] <= '9' {
			return 60, y, true
		}
		return 10, y, true
	}
	v := readVote(text, position)
	require.Equal(t, &sourceVote{10, map[string]int{"Pour": 8, "Contre": 0, "Abstentions": 2, "non": 3}}, v)
	require.Nil(t, readVote(strings.Replace(text, "10", "13", 1), position))
	require.Nil(t, readVote(text+" "+text, position))
	require.Nil(t, readVote(text, func(i int) (float64, float64, bool) {
		x, y, ok := position(i)
		if text[i] == '8' {
			y -= 10
		}
		return x, y, ok
	}))
	r, _, _ := documentFixture(t)
	r.Vote.HasVote = true
	r.Vote.Pour, r.Vote.Contre, r.Vote.Abstention = new(8), new(0), new(2)
	vote := &shared.SourceVote{For: new(8), Against: new(0), Abstain: new(2)}
	r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{ID: "vote", Kind: "VOTE", Label: "10 votants", Status: "CONSTATE", Audience: "BRIEF", Vote: vote, Evidence: shared.PDFPassage{Page: 1, Excerpt: "Pour 8"}})
	pages := []sourcePage{{text: canonicalQuote(text), vote: v}}
	require.Error(t, checkVoteInventory(pages, r))
	require.NoError(t, projectVoteInventory(pages, r))
	require.NotNil(t, r.Vote.Contre)
	require.Equal(t, "BRIEF", r.CriticalFacts[2].Audience)
	require.Equal(t, "3 non-participations au vote", r.CriticalFacts[2].Label)
	delete(v.counts, "Contre")
	pages[0].text = strings.Replace(pages[0].text, "Contre 0 ", "", 1)
	require.NoError(t, projectVoteInventory(pages, r))
	require.Nil(t, r.Vote.Contre)
	require.Nil(t, vote.Against)
	require.Len(t, r.CriticalFacts, 3)
	r.CriticalFacts[2].Label = "2 non-participations au vote"
	require.Error(t, checkVoteInventory(pages, r))
	r.CriticalFacts[2].Label = "3 non-participations au vote"
	pages = append(pages, sourcePage{text: "Ne participeront pas au vote pour chacune des associations."})
	require.Error(t, checkVoteInventory(pages, r))
	r.Vote.Pour = new(9)
	require.Error(t, checkVoteInventory(pages[:1], r))
}

func TestDocumentDistribution(t *testing.T) {
	var r shared.PDFResult
	var pages []sourcePage
	for _, d := range []struct {
		year, a, b, total string
		x, y              int64
	}{
		{"2024", "40", "80", "120", 4000, 8000}, {"2025", "10", "20", "30", 1000, 2000},
	} {
		pages = append(pages, sourcePage{text: "Tableau de répartition un quart du montant " + d.year + " Alpha " + d.a + " € Beta " + d.b + " € Total " + d.total + " €"})
		add := func(id, role, cell, s string, n int64, parts ...string) {
			r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{ID: id + d.year, Kind: "FINANCE", Audience: "SITE",
				Money:    &shared.SourceMoney{Cents: &n, Category: "SUBVENTION", Period: d.year, Role: role, TotalOf: parts},
				Evidence: shared.PDFPassage{Page: len(pages), Cell: cell, Excerpt: cell + " " + s + " €"}})
		}
		add("a", "COMPOSANTE", "Alpha", d.a, d.x)
		add("b", "COMPOSANTE", "Beta", d.b, d.y)
		add("t", "TOTAL", "Total", d.total, d.x+d.y, "a"+d.year, "b"+d.year)
	}
	require.NoError(t, checkMoneyInventory(pages, &r))
	a, b := &r.CriticalFacts[3], &r.CriticalFacts[4]
	a.Money.Cents, b.Money.Cents = b.Money.Cents, a.Money.Cents
	require.Error(t, checkMoneyInventory(pages, &r))
	a.Evidence.Excerpt, b.Evidence.Excerpt = "Alpha 20 €", "Beta 10 €"
	pages[1].text = "Alpha 20 € Beta 10 € Total 30 €"
	require.Error(t, checkMoneyInventory(pages, &r))
	a.Evidence = b.Evidence
	require.Error(t, checkMoneyInventory(pages, &r))
	r.CriticalFacts = r.CriticalFacts[:3]
	require.Error(t, checkMoneyInventory(pages, &r))
}

func TestDocumentPaymentSchedule(t *testing.T) {
	const first = "premier versement de 40 % en mars 2027 sur facture"
	const last = "versement du solde sur facture et bilan financier définitif des dépenses et recettes"
	pages := []sourcePage{{text: "Contribution 100 €. Le paiement se fera en deux fois. " + first + ". " + last + "."}}
	facts := []shared.SourceFact{
		{ID: "a", Money: &shared.SourceMoney{Cents: new(int64(10000)), Role: "PLAFOND", Category: "SUBVENTION"}, Evidence: shared.PDFPassage{Page: 1, Excerpt: "Contribution 100 €"}},
		{Kind: "CONDITION", Status: "CONDITIONNEL", FinancialFactID: "a", Label: first, Evidence: shared.PDFPassage{Page: 1, Excerpt: first}},
		{Kind: "CONDITION", Status: "CONDITIONNEL", FinancialFactID: "a", Label: last, Evidence: shared.PDFPassage{Page: 1, Excerpt: last}},
	}
	require.NoError(t, checkPaymentSchedule(pages, facts))
	require.Error(t, checkPaymentSchedule(pages, facts[:2]))
	facts[2].FinancialFactID = "b"
	require.Error(t, checkPaymentSchedule(pages, facts))
	facts[2].FinancialFactID = "a"
	facts[1].Label = "140 % en mars 2027 sur facture"
	require.Error(t, checkPaymentSchedule(pages, facts))
	facts[1].Label = first
	facts[0].Money.Category = "RECETTE"
	require.Error(t, checkPaymentSchedule(pages, facts))
}

func TestDocumentScope(t *testing.T) {
	const signature = "CONSIDÉRANT que le versement de cette subvention sera subordonné à la signature d'une convention"
	const award = "Article 1 : D'attribuer une subvention exceptionnelle de 1000 € à l'association Exemple."
	pages := []sourcePage{{text: "OBJET : SUBVENTION"}, {text: signature + " DÉCIDE " + award + " VOTANTS : 10 VOIX Pour 10 ADOPTÉE À L'UNANIMITÉ", vote: &sourceVote{10, map[string]int{"Pour": 10}}}}
	r := &shared.PDFResult{BudgetType: "DÉPENSE", BudgetImpact: 1000, CriticalFacts: []shared.SourceFact{
		{ID: "grant", Kind: "FINANCE", Money: &shared.SourceMoney{Cents: new(int64(100000)), Role: "MONTANT", Category: "SUBVENTION"}, Status: "ADOPTE", Audience: "BRIEF", Evidence: shared.PDFPassage{Page: 2, Excerpt: award}},
		{ID: "sign", Kind: "CONDITION", Audience: "BRIEF", Status: "CONDITIONNEL", FinancialFactID: "grant", Evidence: shared.PDFPassage{Page: 2, Excerpt: signature}, Label: "Le versement est subordonné à la signature d’une convention"},
	}}
	s := eligibleScope(pages, r)
	require.NotNil(t, s)
	row := fundingCoverageCheck{Category: "DEADLINE", Status: "NOT_STATED", Reason: "Toutes les pages examinées", Evidence: &s.passage}
	require.True(t, s.accepts(row))
	require.Error(t, validateFundingCheck(row, nil, r.CriticalFacts, nil, ""))
	row.Category = "PREREQUISITES"
	require.False(t, s.accepts(row))
	row.Category = "STAGE"
	require.False(t, s.accepts(row))
	row.Category = "PAYMENT_MODE"
	require.True(t, s.accepts(row))
	row.Reason = " "
	require.False(t, s.accepts(row))
	row.Reason = "Acte intégral"
	row.Evidence = &shared.PDFPassage{Page: 1, Excerpt: award}
	require.False(t, s.accepts(row))
	row.Evidence = &r.CriticalFacts[1].Evidence
	require.False(t, s.accepts(row))
	require.False(t, allPagesReviewed([]documentAxis{{ID: "A2", Pages: []int{1, 1}}, {ID: "A3", Pages: []int{1, 2}}}, 2))
	require.Nil(t, eligibleScope(pages, &shared.PDFResult{BudgetType: r.BudgetType, BudgetImpact: r.BudgetImpact, CriticalFacts: r.CriticalFacts[:1]}))
	decision := shared.SourceFact{ID: "decision", Kind: "DECISION", Audience: "BRIEF", Status: "ADOPTE", Label: "Attribution votée", Evidence: s.passage}
	facts := append(r.CriticalFacts, decision)
	checks := []fundingCoverageCheck{}
	for _, category := range fundingCategories {
		check := fundingCoverageCheck{Category: category, Status: "NOT_STATED", Reason: "Lecture intégrale", Evidence: &s.passage}
		if category == "PREREQUISITES" || category == "STAGE" {
			f := decision
			if category == "PREREQUISITES" {
				f = facts[1]
			}
			check.Status = "MATCH"
			check.Evidence = &f.Evidence
			check.Matches = []fundingMatch{{FactID: f.ID, CandidateText: f.Label}}
		}
		checks = append(checks, check)
	}
	report := &factCheckResult{Funding: &fundingCoverage{Applies: new(true), ProseConsistent: new(true), Checks: checks}}
	require.NoError(t, validateScopedCoverage(report, facts, s, ""))
	require.Error(t, validateFundingCoverage(report, facts))
	for i, check := range checks {
		if check.Category == "PREREQUISITES" {
			checks[i] = fundingCoverageCheck{Category: check.Category, Status: "NOT_STATED", Reason: "Ignorée", Evidence: &s.passage}
			require.Error(t, validateScopedCoverage(report, facts, s, ""))
			checks[i] = check
			check.Category = "PAYMENT_MODE"
			require.Error(t, validateFundingCheck(check, nil, facts, s, ""))
		}
	}
	for _, clause := range []string{"Le solde dépend du bilan.", "Sur présentation des pièces.", "Le paiement interviendra sous huitaine."} {
		copyPages := []sourcePage{pages[0], pages[1]}
		copyPages[0].text += " " + clause
		require.Nil(t, eligibleScope(copyPages, r))
		r.Summary = clause
		require.Nil(t, eligibleScope(pages, r))
		r.Summary = ""
	}
	pages[0].visual = true
	require.Nil(t, eligibleScope(pages, r))
	pages[0].visual = false
	pages[1].text = strings.Replace(pages[1].text, "VOTANTS", "Une phrase inattendue. VOTANTS", 1)
	require.Nil(t, eligibleScope(pages, r))
}

func TestDocumentConditionalNet(t *testing.T) {
	const text = "La ville sollicite une aide de 20 €. Sous réserve de son attribution, le coût prévisionnel net serait de 80 €. Le plafond de 100 € est maintenu."
	pages := []sourcePage{{text: text}}
	facts := []shared.SourceFact{
		{Money: &shared.SourceMoney{Cents: new(int64(10000)), Role: "PLAFOND", Category: "DEPENSE"}, Status: "PREVU", Evidence: shared.PDFPassage{Page: 1, Excerpt: "plafond de 100 €"}},
		{Money: &shared.SourceMoney{Cents: new(int64(2000)), Role: "MONTANT", Category: "SUBVENTION"}, Label: "Aide sollicitée", Status: "PREVU", Evidence: shared.PDFPassage{Page: 1, Excerpt: "sollicite une aide de 20 €"}},
		{Money: &shared.SourceMoney{Cents: new(int64(8000)), Role: "MONTANT", Category: "DEPENSE"}, Label: "Coût net si aide obtenue", Status: "CONDITIONNEL", Evidence: shared.PDFPassage{Page: 1, Excerpt: "Sous réserve de son attribution, le coût prévisionnel net serait de 80 €"}},
	}
	require.NoError(t, checkConditionalNet(pages, facts))
	require.Error(t, checkConditionalNet(pages, facts[:2]))
	facts[1].Status = "RECU"
	require.Error(t, checkConditionalNet(pages, facts))
	facts[1].Status = "PREVU"
	facts[2].Money.Cents = new(int64(8100))
	facts[2].Evidence.Excerpt = strings.Replace(facts[2].Evidence.Excerpt, "80", "81", 1)
	pages[0].text = strings.Replace(text, "80", "81", 1)
	require.Error(t, checkConditionalNet(pages, facts))
}

func TestDocumentInstalment(t *testing.T) {
	const prior = "40 000 € attribué au Centre social lors du budget 2025"
	const grant = "D'accorder au Centre social, établissement public, un premier versement à valoir sur la subvention 2026, de 10 000 €."
	pages := []sourcePage{{text: prior + " " + grant}}
	a := shared.SourceFact{Evidence: shared.PDFPassage{Page: 1, Excerpt: prior}, Money: &shared.SourceMoney{Period: "2025", Cents: new(int64(4000000))}}
	b := shared.SourceFact{Evidence: shared.PDFPassage{Page: 1, Excerpt: grant}, Money: &shared.SourceMoney{Period: "2026", Cents: new(int64(1000000))}}
	require.True(t, validInstalment(a, b, pages))
	b.Money.Period = "2027"
	require.False(t, validInstalment(a, b, pages))
	b.Money.Period = "2026"
	b.Evidence.Excerpt = strings.Replace(grant, "Centre social", "Centre culturel", 1)
	pages[0].text = prior + " " + b.Evidence.Excerpt
	require.False(t, validInstalment(a, b, pages))
}

func TestGrantFullArticle(t *testing.T) {
	const article = "Article 1 : D'accorder un premier versement à valoir sur 2027, de 1 000 €."
	scope := &grantScope{first: true, award: "amount", passage: shared.PDFPassage{Page: 2, Excerpt: "DÉCIDE " + article}}
	facts := []shared.SourceFact{{ID: "amount", Label: "Montant accordé", Evidence: scope.passage}}
	for _, q := range []string{article, scope.passage.Excerpt} {
		passage := shared.PDFPassage{Page: 2, Excerpt: q}
		row := fundingCoverageCheck{Category: "PAYMENT_MODE", Status: "MATCH", Matches: []fundingMatch{{FactID: "amount", CandidateText: "Montant accordé"}}, Evidence: &passage}
		require.NoError(t, validateFundingCheck(row, nil, facts, scope, ""))
		require.True(t, scope.accepts(fundingCoverageCheck{Category: "DEADLINE", Status: "NOT_STATED", Reason: "Lecture intégrale", Evidence: &passage}))
		passage.Page = 1
		require.Error(t, validateFundingCheck(row, nil, facts, scope, ""))
	}
	for _, q := range []string{"Article 1", "1 000 €.", strings.Replace(article, "2027", "2026", 1), "DÉCIDE DÉCIDE " + article} {
		require.False(t, scope.sameAward(&shared.PDFPassage{Page: 2, Excerpt: q}))
	}
}

func TestDocumentMotionRejected(t *testing.T) {
	const outcome = "LA MOTION EST REJETÉE"
	const text = "VOTANTS : 39 VOIX\nPour 9\nContre 30\n" + outcome
	vote := readVote(text, func(i int) (float64, float64, bool) {
		x := 10.0
		if text[i] >= '0' && text[i] <= '9' {
			x = 100
		}
		return x, 100 - float64(strings.Count(text[:i], "\n"))*10, true
	})
	require.NotNil(t, vote)
	pages := []sourcePage{{text: canonicalQuote(text), vote: vote}}
	r, _, _ := documentFixture(t)
	r.Vote.HasVote = true
	r.Vote.Pour, r.Vote.Contre = new(9), new(30)
	r.Summary = "Le conseil a rejeté la motion proposant une hausse de taxe."
	r.AnalysisData.Decision = &r.Summary
	r.CriticalFacts = []shared.SourceFact{
		{ID: "decision", Kind: "DECISION", Audience: "BRIEF", Status: "CONSTATE", Label: "Rejet de la motion", Evidence: shared.PDFPassage{Page: 1, Excerpt: outcome}},
		{ID: "vote", Kind: "VOTE", Audience: "BRIEF", Status: "CONSTATE", Label: "Vote du conseil", Vote: &shared.SourceVote{For: new(9), Against: new(30)}, Evidence: shared.PDFPassage{Page: 1, Excerpt: "Pour 9 Contre 30"}},
	}
	require.NoError(t, validateCriticalFacts(r))
	require.NoError(t, validateGeminiResult(r))
	require.NoError(t, checkVoteInventory(pages, r))
	require.NoError(t, checkMoneyInventory(pages, r))
	r.BudgetImpact = 1000
	require.Error(t, checkVoteInventory(pages, r))
	r.BudgetImpact = 0
	r.Vote.Pour, r.Vote.Contre = r.Vote.Contre, r.Vote.Pour
	require.Error(t, checkVoteInventory(pages, r))
	r.Vote.Pour, r.Vote.Contre = r.Vote.Contre, r.Vote.Pour
	r.CriticalFacts[0].Status = "ADOPTE"
	require.Error(t, checkVoteInventory(pages, r))
	r.CriticalFacts[0].Status = "CONSTATE"
	r.Summary = "La hausse de taxe s'applique en 2027."
	require.Error(t, checkVoteInventory(pages, r))
}

func TestSessionDateRequiresConcordantEvidence(t *testing.T) {
	pages := []sourcePage{{text: "SÉANCE DU 14 DÉCEMBRE 2026 Séance du 14 décembre 2026"}, {text: "VOTANTS : 10 VOIX Pour 10 Fait et délibéré le 14 décembre 2026", vote: &sourceVote{10, map[string]int{"Pour": 10}}}}
	r := &shared.PDFResult{}
	r.Vote.HasVote = true
	require.NoError(t, projectSessionDate(pages, r))
	require.NoError(t, projectSessionDate(pages, r))
	require.Len(t, r.CriticalFacts, 1)
	require.Equal(t, "Séance du 14 décembre 2026", r.CriticalFacts[0].Label)
	require.Equal(t, 2, r.CriticalFacts[0].Evidence.Page)
	pages[0].text = "SÉANCE DU 15 DÉCEMBRE 2026"
	require.Error(t, projectSessionDate(pages, r))
	pages[0].text = "Date d'effet le 14 décembre 2026"
	r.CriticalFacts = nil
	require.NoError(t, projectSessionDate(pages, r))
	require.Empty(t, r.CriticalFacts)
}

func TestDocumentMotionFundingApplicability(t *testing.T) {
	r, _, _ := documentFixture(t)
	r.Summary = "Le conseil demande le rétablissement des crédits nationaux."
	r.Title = "Motion de soutien aux collectivités"
	r.AnalysisData.Decision = &r.Summary
	require.NoError(t, validateGeminiResult(r))
	report := &factCheckResult{Funding: &fundingCoverage{Applies: new(false), Checks: []fundingCoverageCheck{}}}
	require.NoError(t, validateFundingCoverage(report, r.CriticalFacts))
	r.AnalysisData.Contexte = new("La recette simulée dans une autre commune atteint 150 000 €.")
	require.Contains(t, financialTargets(r), "analysis_data.contexte")
	require.Zero(t, r.BudgetImpact)
	r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{Kind: "FINANCE", Money: &shared.SourceMoney{Category: "SUBVENTION"}})
	require.Error(t, validateFundingCoverage(report, r.CriticalFacts))
}

func TestExpenseControls(t *testing.T) {
	const first = "premier versement de 40 % en mars 2027 sur facture"
	const last = "versement du solde sur facture et bilan financier définitif des dépenses et recettes"
	pages := []sourcePage{{text: "Prix maximal 100 €. Le paiement se fera en deux fois. " + first + ". " + last + "."}}
	facts := []shared.SourceFact{
		{ID: "cap", Kind: "FINANCE", Status: "PREVU", Audience: "SITE", Money: &shared.SourceMoney{Cents: new(int64(10000)), Role: "PLAFOND", Category: "DEPENSE"}, Evidence: shared.PDFPassage{Page: 1, Excerpt: "Prix maximal 100 €"}},
		{ID: "part", Kind: "CONDITION", Status: "CONDITIONNEL", FinancialFactID: "cap", Label: first, Evidence: shared.PDFPassage{Page: 1, Excerpt: first}},
		{ID: "end", Kind: "CONDITION", Status: "CONDITIONNEL", FinancialFactID: "cap", Label: last, Evidence: shared.PDFPassage{Page: 1, Excerpt: last}},
		{ID: "aid", Kind: "FINANCE", Money: &shared.SourceMoney{Category: "SUBVENTION"}},
	}
	id, err := scheduledExpense(pages, facts)
	require.NoError(t, err)
	require.Equal(t, "cap", id)
	row := fundingCoverageCheck{Category: "PAYMENT_MODE", Status: "MATCH", Matches: []fundingMatch{{"part", first}, {"end", last}}, Evidence: &facts[1].Evidence}
	require.NoError(t, validateFundingCheck(row, nil, facts, nil, id))
	require.Error(t, validateFundingCheck(row, nil, facts, nil, ""))
	facts[2].FinancialFactID = "aid"
	require.Error(t, validateFundingCheck(row, nil, facts, nil, id))
	_, err = scheduledExpense(pages, facts)
	require.Error(t, err)
}

func TestRevisionCue(t *testing.T) {
	for _, s := range []string{"montant révisable", "RÉVISION", "prix irrévisable", "prévision annuelle"} {
		require.True(t, outstandingClause.MatchString(s))
	}
	require.False(t, outstandingClause.MatchString("TRÉVISE"))
}

func TestPrintedSubtotalsDoNotEstablishIdentity(t *testing.T) {
	pages := []sourcePage{
		{text: "Tableau de répartition un quart du montant Alpha 40 € Beta 80 € Total Fonction 123 120 € Total 120 €"},
		{text: "Gamma 10 € Beta 20 € Total Fonction 123 30 € Total 30 €"},
	}
	var r shared.PDFResult
	for _, d := range []struct {
		y, cell, x, b, total string
		n, m                 int64
		page                 int
	}{
		{"2024", "Alpha", "40", "80", "120", 4000, 8000, 1}, {"2025", "Gamma", "10", "20", "30", 1000, 2000, 2},
	} {
		add := func(id, role, cell, s string, n int64, parts ...string) {
			r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{ID: id + d.y, Kind: "FINANCE", Audience: "SITE", Money: &shared.SourceMoney{Cents: &n, Category: "SUBVENTION", Period: d.y, Role: role, TotalOf: parts}, Evidence: shared.PDFPassage{Page: d.page, Cell: cell, Excerpt: cell + " " + s + " €"}})
		}
		add("a", "COMPOSANTE", d.cell, d.x, d.n)
		add("b", "COMPOSANTE", "Beta", d.b, d.m)
		add("t", "TOTAL", "Total", d.total, d.n+d.m, "a"+d.y, "b"+d.y)
		add("s", "TOTAL", "Total Fonction 123", d.total, d.n+d.m, "a"+d.y, "b"+d.y)
	}
	require.Error(t, checkMoneyInventory(pages, &r))
	r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{ID: "gap", Kind: "DISCREPANCY", Status: "INCERTAIN", Audience: "BRIEF", Label: "Fonction 123 – « Alpha » en 2024 et « Gamma » en 2025. Identité commune non établie.", Evidence: shared.PDFPassage{Page: 2, Excerpt: "Gamma"}})
	require.NoError(t, checkMoneyInventory(pages, &r))
	for _, change := range []func([]shared.SourceFact){
		func(a []shared.SourceFact) { a[8].Audience = "SITE" },
		func(a []shared.SourceFact) { a[8].Label = "Alpha et Gamma désignent la même association." },
		func(a []shared.SourceFact) { a[7].Evidence.Page = 1 },
		func(a []shared.SourceFact) { a[7].Evidence.Excerpt += " 15 €" },
		func(a []shared.SourceFact) { a[7].Money.TotalOf = []string{"a2025", "a2025"} },
		func(a []shared.SourceFact) {
			a[4].Money.Cents, a[5].Money.Cents = a[5].Money.Cents, a[4].Money.Cents
			a[4].Evidence.Excerpt = "Gamma 20 €"
			a[5].Evidence.Excerpt = "Beta 10 €"
		},
	} {
		facts := append([]shared.SourceFact(nil), r.CriticalFacts...)
		for i, f := range facts {
			if f.Money != nil {
				m := *f.Money
				facts[i].Money = &m
			}
		}
		change(facts)
		require.Error(t, checkMoneyInventory([]sourcePage{{text: pages[0].text, visual: true}, {text: pages[1].text, visual: true}}, &shared.PDFResult{CriticalFacts: facts}))
	}
}

func TestDistributionSilence(t *testing.T) {
	const article = "Article 1 : Premier versement selon le tableau de répartition."
	const rule = "Un quart du montant de référence."
	pages := []sourcePage{{text: article, visual: true}, {text: rule, visual: true}}
	r := shared.PDFResult{CriticalFacts: []shared.SourceFact{
		{Kind: "DECISION", Evidence: shared.PDFPassage{Page: 1, Excerpt: article}},
		{Kind: "CONDITION", Evidence: shared.PDFPassage{Page: 2, Excerpt: rule}},
	}}
	for i := 1; i <= 2; i++ {
		r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{Money: &shared.SourceMoney{Category: "SUBVENTION", Role: "COMPOSANTE"}, Evidence: shared.PDFPassage{Page: i}})
	}
	s := distributionScope(pages, &r)
	require.NotNil(t, s)
	row := fundingCoverageCheck{Category: "DEADLINE", Status: "NOT_STATED", Evidence: &s.passage, Reason: "Examen des deux tableaux"}
	require.True(t, s.accepts(row))
	row.Category = "PREREQUISITES"
	require.False(t, s.accepts(row))
	require.False(t, s.tablesReviewed([]documentAxis{{ID: "B2", Pages: []int{1}}}))
	require.True(t, s.tablesReviewed([]documentAxis{{ID: "B2", Pages: []int{1, 2}}}))
	require.Nil(t, distributionScope(append(pages, sourcePage{visual: true, text: "Annexe"}), &r))
	r.Summary = "Versement en janvier."
	require.Nil(t, distributionScope(pages, &r))
	r.Summary = ""
	pages[1].text += " Paiement sous 30 jours."
	require.Nil(t, distributionScope(pages, &r))
}

func TestExternalPDFPrivacy(t *testing.T) {
	if err := externalPDFPrivacy([]sourcePage{{text: "Séance présidée par Mme la Maire."}}); err != nil {
		t.Fatal(err)
	}
	for _, page := range []sourcePage{{text: "IBAN confidentiel"}, {text: "Annexe", visual: true}, {}} {
		if err := externalPDFPrivacy([]sourcePage{page}); err == nil {
			t.Fatal("uncertain page passed")
		}
	}
}
