package shared

import (
	"strings"
	"testing"
)

func intPtr(n int) *int { return &n }

func TestColdNewsletterStatsReflectNonUnanimousVotes(t *testing.T) {
	stats := computeColdNewsletterStats([]ColdDeliberation{
		{HasVote: true, Pour: intPtr(26), Contre: intPtr(9), Abstention: intPtr(0)},
		{HasVote: true, Pour: intPtr(26), Contre: intPtr(0), Abstention: intPtr(9)},
		{HasVote: true, Pour: intPtr(35), Contre: intPtr(0), Abstention: intPtr(0)},
	})
	if stats.voteClimat != "VOTES NON UNANIMES" {
		t.Fatalf("voteClimat = %q", stats.voteClimat)
	}
	if stats.voteStats != "2 votes non unanimes / 1 avec voix contre / 1 avec abstention / jusqu'à 9 voix contre" {
		t.Fatalf("voteStats = %q", stats.voteStats)
	}
}

func TestColdNewsletterStatsDistinguishAbstentionsAndMissingVotes(t *testing.T) {
	cases := []struct {
		name string
		cold []ColdDeliberation
		want string
	}{
		{"abstentions", []ColdDeliberation{{HasVote: true, Pour: intPtr(26), Abstention: intPtr(9)}}, "VOTES NON UNANIMES"},
		{"unanimity", []ColdDeliberation{{HasVote: true, Pour: intPtr(35), Contre: intPtr(0), Abstention: intPtr(0)}}, "VOTES UNANIMES"},
		{"missing abstentions", []ColdDeliberation{{HasVote: true, Pour: intPtr(35), Contre: intPtr(0)}}, "VOTES INCOMPLETS"},
		{"mixed", []ColdDeliberation{{HasVote: true, Pour: intPtr(35), Contre: intPtr(0), Abstention: intPtr(0)}, {HasVote: true}}, "VOTES INCOMPLETS"},
		{"missing", []ColdDeliberation{{HasVote: true}}, "VOTES NON RENSEIGNÉS"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := computeColdNewsletterStats(tc.cold).voteClimat; got != tc.want {
				t.Fatalf("voteClimat = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestColdNewsletterStatsReportOppositionAndAbstentionsSeparately(t *testing.T) {
	stats := computeColdNewsletterStats([]ColdDeliberation{
		{HasVote: true, Pour: intPtr(29), Contre: intPtr(0), Abstention: intPtr(9)},
		{HasVote: true, Pour: intPtr(30), Contre: intPtr(9), Abstention: intPtr(0)},
		{HasVote: true, Pour: intPtr(30), Contre: intPtr(4), Abstention: intPtr(5)},
		// Values without HasVote must not affect the public count.
		{Pour: intPtr(1), Contre: intPtr(40), Abstention: intPtr(1)},
	})
	if stats.voteClimat != "VOTES NON UNANIMES" {
		t.Fatalf("voteClimat = %q", stats.voteClimat)
	}
	want := "3 votes non unanimes / 2 avec voix contre / 2 avec abstentions / jusqu'à 9 voix contre"
	if stats.voteStats != want {
		t.Fatalf("voteStats = %q, want %q", stats.voteStats, want)
	}
}

func TestColdNewsletterStatsNovemberCouncilVoteBreakdown(t *testing.T) {
	stats := computeColdNewsletterStats([]ColdDeliberation{
		{HasVote: true, Pour: intPtr(35), Contre: intPtr(0), Abstention: intPtr(3)},
		{HasVote: true, Pour: intPtr(29), Contre: intPtr(0), Abstention: intPtr(9)},
		{HasVote: true, Pour: intPtr(30), Contre: intPtr(0), Abstention: intPtr(9)},
		{HasVote: true, Pour: intPtr(9), Contre: intPtr(30)},
		{HasVote: true, Pour: intPtr(30), Contre: intPtr(9)},
	})
	if stats.voteClimat != "VOTES NON UNANIMES" {
		t.Fatalf("voteClimat = %q", stats.voteClimat)
	}
	want := "5 votes non unanimes / 2 avec voix contre / 3 avec abstentions / jusqu'à 30 voix contre"
	if stats.voteStats != want {
		t.Fatalf("voteStats = %q, want %q", stats.voteStats, want)
	}
}

func TestColdNewsletterPromptPrioritizesBroadPublicImpactOverOneOffEvent(t *testing.T) {
	cold := []ColdDeliberation{
		{ID: "service.pdf", TopicTag: "Administration", Title: "Horaires du service d'accueil"},
		{ID: "budget.pdf", TopicTag: "Budget", Title: "Ajustement comptable", BudgetImpact: 10_000_000},
	}
	prompt := buildColdNewsletterPrompt("Conseil municipal", "2026-11-16", cold, coldNewsletterStats{}, "", 1, 12)
	for _, want := range []string{
		"La portée pour les habitants détermine aussi le choix entre 'adopted' et 'briefs'",
		"le recensement ou les crèches",
		"les tarifs des forains d'un carnaval",
		"place la mesure événementielle dans 'briefs'",
		"Le montant d'un budget ne suffit pas à justifier un article",
		"Les ajustements comptables sans effet concret documenté peuvent rester en brève",
		"N'impose aucun nombre d'articles",
		"- ID: service.pdf",
		"- ID: budget.pdf",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("newsletter prompt missing editorial priority %q", want)
		}
	}
}

func TestArchivedBudgetLabelsKeepOnlyScalarAmounts(t *testing.T) {
	archive := NewsletterParams{FactCheckVersion: 1,
		Tensions: []TensionItem{{Budget: "500 €", HasBudget: true}},
		Adopted: []AdoptedItem{
			{Budget: "Paiements 1 200 000 € ; autorisation 500 000", HasBudget: true},
			{BudgetLabel: "−1,2 M€"},
		},
	}
	prepared := archive.WithArchivedBudgetLabels()
	if prepared.Tensions[0].BudgetLabel != "500 €" || prepared.Adopted[0].BudgetLabel != "" ||
		prepared.Adopted[1].BudgetLabel != "−1,2 M€" || prepared.FactCheckVersion != 1 ||
		archive.Tensions[0].BudgetLabel != "" || prepared.Tensions[0].Budget != archive.Tensions[0].Budget {
		t.Fatalf("unexpected compatibility conversion: %+v", prepared)
	}
}

func TestFormatBudgetChangesKeepsAPAndCPAmountsDistinct(t *testing.T) {
	got := formatBudgetChangesFR([]BudgetChange{
		{Scope: "CP", Direction: "BAISSE", Label: "Prévert", Amount: 200_000, Period: "2026"},
		{Scope: "CP", Direction: "BAISSE", Label: "Complexe sportif polyvalent", Amount: 1_000_000, Period: "2026"},
		{Scope: "AP", Direction: "BAISSE", Label: "Prévert", Amount: 500_000},
	})
	for _, want := range []string{"Paiements prévus en 2026 (CP) — Prévert : baisse de 200 000 €", "Complexe sportif polyvalent : baisse de 1 000 000 €", "Enveloppe autorisée pour engager le projet sur plusieurs années (AP) — Prévert : baisse de 500 000 €"} {
		if !strings.Contains(got, want) {
			t.Fatalf("budget changes %q missing %q", got, want)
		}
	}
}

func TestFinalizeNewsletterUsesSourceBudgetChangesInsteadOfModelBudget(t *testing.T) {
	cold := []ColdDeliberation{{ID: "D10.pdf", BudgetChanges: []BudgetChange{
		{Scope: "CP", Direction: "BAISSE", Label: "Total des crédits de paiement", Amount: 1_200_000, Period: "2026"},
		{Scope: "AP", Direction: "BAISSE", Label: "École Prévert", Amount: 500_000},
	}}}
	impact := "Les paiements prévus en 2026 baissent de 1,2 million d'euros. Le budget autorisé sur plusieurs années pour l'école Prévert baisse de 500 000 €."
	params := &NewsletterParams{Adopted: []AdoptedItem{{SourceID: "D10.pdf", Budget: "1200000", HasBudget: true, Impact: impact}}}
	finalizeNewsletterParams(params, "2026-11-16", cold, coldNewsletterStats{}, "", 1, 12)
	item := params.Adopted[0]
	if item.BudgetLabel != "−1,2 M€" || item.Budget != "" || item.HasBudget || item.Impact != impact {
		t.Fatalf("unexpected budget badge or copy: %+v", item)
	}
	cold[0].BudgetChanges[0].Label = "Un projet parmi plusieurs"
	finalizeNewsletterParams(params, "2026-11-16", cold, coldNewsletterStats{}, "", 1, 12)
	if params.Adopted[0].BudgetLabel != "" {
		t.Fatal("ambiguous budget changes should not select a badge")
	}
}

func TestFinalizeNewsletterParamsOverridesModelFacts(t *testing.T) {
	cold := []ColdDeliberation{
		{Title: "Cession de parcelles à Domofrance pour 27 logements", BudgetImpact: 696000, BudgetType: "RECETTE", HasVote: true, Pour: intPtr(26), Abstention: intPtr(9), Summary: "8 logements sociaux et 19 intermédiaires"},
		{Title: "Annulation de créances", TopicTag: "Budget", BudgetImpact: 31247, BudgetType: "DÉPENSE", HasVote: true, Pour: intPtr(35)},
	}
	params := &NewsletterParams{
		MainIssue:            "27 logements sociaux sont construits",
		BudgetTotal:          "31 247",
		HasGlobalBudget:      true,
		VoteClimat:           "CONSENSUS",
		VoteStats:            "Unanimité totale",
		TotalDelibsInCouncil: 99,
		CouncilDate:          "2028",
		TotalCouncils:        999,
		TotalDelibs:          999,
		Adopted: []AdoptedItem{
			{Context: "La Ville attribue 30 000 euros à l'association SAGE. Cette aide soutient l'accueil des enfants."},
			{Context: "La ville reçoit un financement pour la plantation d'arbres. Le projet concerne deux sites."},
		},
	}
	finalizeNewsletterParams(params, "2026-09-28", cold,
		computeColdNewsletterStats(cold), "16 novembre", 10, 171)
	if params.BudgetTotal != "" || params.HasGlobalBudget {
		t.Fatalf("misleading global budget remains: %+v", params)
	}
	if params.VoteClimat != "VOTES NON UNANIMES" || params.VoteStats != "1 vote non unanime / 1 avec abstention" {
		t.Fatalf("model vote figures remain: %+v", params)
	}
	if params.CouncilTitle != "Conseil municipal du 28 septembre 2026" || params.CouncilDate != "28 septembre 2026" || params.TotalDelibsInCouncil != 2 || params.TotalCouncils != 10 || params.TotalDelibs != 171 {
		t.Fatalf("model metadata remains: %+v", params)
	}
	if params.MainIssue != "La ville attribue 30 000 euros à l'association SAGE. Elle reçoit un financement pour la plantation d'arbres." {
		t.Fatalf("main issue does not lead with adopted decisions: %q", params.MainIssue)
	}
}

func TestDeterministicMainIssueSelectsDecisionsAfterBackground(t *testing.T) {
	params := &NewsletterParams{Adopted: []AdoptedItem{
		{Context: "L'association gère trois établissements et fait face à des difficultés financières. Le conseil lui attribue une subvention exceptionnelle de 30 000 €."},
		{Context: "Des travaux ont été réalisés en 2024-2025. Le conseil approuve une convention de financement avec Bordeaux Métropole."},
	}}
	got := deterministicMainIssue(params)
	if !strings.HasPrefix(got, "Le conseil lui attribue une subvention") || !strings.Contains(got, "Le conseil approuve une convention") || strings.Contains(got, "fait face") {
		t.Fatalf("introduction must lead with two decisions, got %q", got)
	}
}

func TestNewsletterAmendmentIntro(t *testing.T) {
	const lead = "Le conseil municipal modifie les règlements de fonctionnement des trois crèches municipales à compter du 1er janvier 2027."
	p := &NewsletterParams{Adopted: []AdoptedItem{{Context: lead + " Le maire est autorisé à signer."}}}
	if err := validateNewsletterIntro(p); err != nil || deterministicMainIssue(p) != lead {
		t.Fatal(err, deterministicMainIssue(p))
	}
	p.Adopted[0].Context = "Le conseil constate que le règlement modifie la tarification."
	if validateNewsletterIntro(p) == nil {
		t.Fatal("background accepted")
	}
}

func TestNewsletterIntroRequiresStandaloneDecisionSentences(t *testing.T) {
	params := &NewsletterParams{Adopted: []AdoptedItem{
		{Context: "L'association SAGE gère 64 places d'accueil. Le conseil lui attribue 30 000 €."},
		{Context: "Le conseil approuve une convention de financement pour des travaux déjà réalisés."},
	}}
	if err := validateNewsletterIntro(params); err == nil {
		t.Fatal("background sentence was accepted as introduction")
	}
	params.Adopted[0].Context = "Le conseil attribue une subvention de 30 000 € à l'association SAGE. Cette aide vise le maintien de 64 places."
	if err := validateNewsletterIntro(params); err != nil {
		t.Fatalf("standalone decisions rejected: %v", err)
	}
}

func TestFinalizeNewsletterParamsHidesUnqualifiedRecurringAmount(t *testing.T) {
	cold := []ColdDeliberation{{
		Title: "Restaurant au Chapitô", BudgetImpact: 12264, BudgetType: "RECETTE",
		Summary: "Une redevance annuelle fixe de 10 200 euros, une part variable de 5 % et un forfait mensuel de 172 euros sont prévus.",
	}}
	params := &NewsletterParams{Adopted: []AdoptedItem{{
		Title: "Restaurant au Chapitô", Context: "La ville autorise un restaurant pour trois ans.", Budget: "12264", HasBudget: true,
	}}}
	finalizeNewsletterParams(params, "2026-09-28", cold, computeColdNewsletterStats(cold), "", 0, 0)
	if params.Adopted[0].HasBudget || params.Adopted[0].Budget != "" {
		t.Fatalf("unqualified annual amount remains visible: %+v", params.Adopted[0])
	}
	params.Adopted[0].Budget = "12264"
	params.Adopted[0].Context = "La ville percevra au moins 12 264 euros par an, plus une part variable."
	finalizeNewsletterParams(params, "2026-09-28", cold, computeColdNewsletterStats(cold), "", 0, 0)
	if !params.Adopted[0].HasBudget || params.Adopted[0].Budget != "12 264" {
		t.Fatalf("qualified annual amount was hidden: %+v", params.Adopted[0])
	}
}

func TestSourceAmountQualifiedRequiresCapInCopy(t *testing.T) {
	cold := []ColdDeliberation{{ID: "D18.pdf", BudgetImpact: 1200,
		BudgetNote: "Aide de 40 € par foyer, soit 1 200 € au maximum."}}
	if sourceAmountQualified("D18.pdf", "1 200", "La ville verse 1 200 euros.", cold) {
		t.Fatal("uncertain ceiling presented as a fixed expense")
	}
	if !sourceAmountQualified("D18.pdf", "1 200", "La dépense atteindra au maximum 1 200 euros.", cold) {
		t.Fatal("qualified ceiling was rejected")
	}
	stadium := ColdDeliberation{ID: "D02.pdf", BudgetImpact: 394_000, Summary: "Une subvention maximale de 394 000 euros est approuvée."}
	for _, input := range []struct{ budget, context, want string }{
		{"394 000", "La ville approuve une subvention plafonnée à 394 000 €.", "394 000 €"},
		{"394 000", "La ville a versé 394 000 €.", ""},
		{"Plafond de 394 000", "La ville approuve une subvention plafonnée à 394 000 €.", ""},
	} {
		_, got := newsletterBudgetFields(input.budget, stadium.ID, input.context, stadium, []ColdDeliberation{stadium})
		if got != input.want {
			t.Errorf("budget %q, context %q: got %q, want %q", input.budget, input.context, got, input.want)
		}
	}
}
