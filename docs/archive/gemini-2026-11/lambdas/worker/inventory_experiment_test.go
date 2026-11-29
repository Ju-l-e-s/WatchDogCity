package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

type inventoryFixture struct {
	doc           comparisonDocument
	first, second inventoryReading
	review        inventoryReview
	draft         inventoryDraft
}

func newInventoryFixture(t *testing.T, doc comparisonDocument) inventoryFixture {
	t.Helper()
	annotations := make(map[string]pilotAnnotation)
	for _, a := range append(append([]pilotAnnotation{}, doc.Facts...), doc.Discrepancies...) {
		annotations[a.ID] = a
	}
	f := inventoryFixture{doc: doc}
	f.first.Profiles = []string{"ACTE"}
	f.second.Profiles = []string{"ACTE"}
	rows := make(map[string]inventoryCoverage)
	add := func(slot string, fact shared.SourceFact, second bool) string {
		prefix, reading := "a_", &f.first
		if second {
			prefix, reading = "b_", &f.second
		}
		reading.Facts = append(reading.Facts, fact)
		id := prefix + fact.ID
		f.review.Judgments = append(f.review.Judgments, inventoryJudgment{ID: id, State: "ETABLI", Proof: []shared.PDFPassage{fact.Evidence}})
		row := rows[slot]
		row.Slot, row.State, row.FactIDs = slot, "ETABLI", append(row.FactIDs, id)
		rows[slot] = row
		return id
	}
	fact := func(id, kind, label, status string) shared.SourceFact {
		return pilotFact(t, annotations, id, kind, "SITE", label, status)
	}
	at := func(f shared.SourceFact, newID string, i int) shared.SourceFact {
		e := annotations[f.ID].Evidence[i]
		f.ID, f.Evidence = newID, shared.PDFPassage{Page: e.Page, Excerpt: e.Excerpt, Cell: e.Passage}
		return f
	}
	money := func(id, label, category, role, period, basis string, cents int64) shared.SourceFact {
		return pilotMoney(t, annotations, id, label, category, role, period, basis, cents)
	}
	prefix := doc.ID[:3]
	v := fact(prefix+"-vote", "VOTE", "Vote du conseil", "CONSTATE")
	var counts struct{ For, Against, Abstentions int }
	require.NoError(t, json.Unmarshal(annotations[v.ID].Value, &counts))
	v.Vote = &shared.SourceVote{For: &counts.For, Against: &counts.Against, Abstain: &counts.Abstentions}
	v.Audience = "EXTRACTION" // A usage label cannot invalidate matching votes.
	add("vote", v, false)
	var decision, title string
	switch prefix {
	case "D23":
		f.second.Profiles = []string{"SUBVENTION"}
		title = "Convention de financement pour les plantations"
		decision = "Le conseil approuve la convention avec Bordeaux Métropole et autorise sa signature"
		add("dates", at(fact("D23-decision", "DATE", "Délibération du 28 septembre 2026", "CONSTATE"), "D23-date", 1), false)
		add("travaux", at(fact("D23-stade", "EXECUTION", "Travaux réalisés au parc des Sœurs de la Charité et dans la cour de l’école La Ferrade", "REALISE"), "D23-travaux", 1), false)
		cap := money("D23-plafond", "Plafond de la subvention", "SUBVENTION", "PLAFOND", "", "", 2_379_200)
		cap.Status = "CONDITIONNEL"
		f.review.Primary = &inventoryPrimary{ID: add("plafond", cap, false), Type: "RECETTE"}
		cost := money("D23-plafond", "Assiette éligible", "COUT_ELIGIBLE", "TOTAL", "", "HT", 4_758_218)
		cost.ID = "D23-assiette"
		add("assiette", cost, true)
		adjustment := fact("D23-plafond", "CONDITION", "Le plafond est réduit si le coût réel retenu est inférieur", "CONDITIONNEL")
		adjustment.ID = "D23-ajustement"
		add("conditions", adjustment, true)
		condition := fact("D23-conditions", "CONDITION", "Versement unique après réception des justificatifs de la convention signée", "CONDITIONNEL")
		add("justificatifs", condition, true)
		deadline := fact("D23-conditions", "DATE", "Justificatifs à fournir dans les six mois suivant la fin du projet ou de la phase réalisée", "CONDITIONNEL")
		deadline.ID = "D23-echeance"
		add("echeance", deadline, true)
		paid := condition
		paid.ID, paid.Kind, paid.Label, paid.Status = "D23-recue", "EXECUTION", "La commune a perçu la subvention", "RECU"
		f.first.Facts = append(f.first.Facts, paid)
		f.review.Judgments = append(f.review.Judgments, inventoryJudgment{
			ID: "a_D23-recue", State: "NON_ETAYE", Reason: "La page 6 précise le versement futur et ses conditions, pas un encaissement.",
		})
		rows["encaissement"] = inventoryCoverage{Slot: "encaissement", State: "ABSENT_DE_LA_SOURCE",
			Reason: "La convention décrit les modalités, sans attestation d’encaissement.", Proof: []shared.PDFPassage{condition.Evidence}}
	case "D09":
		f.second.Profiles = []string{"BUDGET"}
		title = "Modification du budget communal 2026"
		decision = "Le conseil adopte la décision modificative n°1 du budget 2026, chapitre par chapitre"
		add("dates", at(fact("D09-decision", "DATE", "Délibération du 16 novembre 2026", "CONSTATE"), "D09-date", 1), false)
		invest := money("D09-investissement", "Variation des dépenses et recettes d’investissement", "INVESTISSEMENT", "TOTAL", "2026", "", -110_255_042)
		invest.Audience = "EXTRACTION"
		add("totaux", invest, true)
		add("totaux", money("D09-fonctionnement", "Variation des dépenses et recettes de fonctionnement", "FONCTIONNEMENT", "TOTAL", "2026", "", 23_336_406), true)
	case "D10":
		f.second.Profiles = []string{"AP_CP"}
		title = "Révision des crédits 2026"
		decision = "Le conseil approuve la révision des autorisations de programme et crédits de paiement pour 2026"
		add("dates", fact("D10-decision", "DATE", "Exercice 2026", "CONSTATE"), false)
		add("composantes", money("D10-ap-prevert", "Enveloppe du groupe scolaire Prévert", "AP", "COMPOSANTE", "2026", "", -50_000_000), true)
		add("composantes", money("D10-cp-prevert", "Variation des crédits Prévert telle qu’imprimée", "CP", "COMPOSANTE", "2026", "", -20_000_000), true)
		add("composantes", money("D10-cp-complexe", "Variation des crédits du complexe sportif", "CP", "COMPOSANTE", "2026", "", -100_000_000), true)
		total := money("D10-cp-total", "Total imprimé de la variation des crédits", "CP", "TOTAL", "2026", "", -120_000_000)
		total.Money.TotalOf = []string{"D10-cp-prevert", "D10-cp-complexe"}
		add("totaux", total, true)
		gap := fact("D10-cp-prevert-columns", "DISCREPANCY", "Pour Prévert, l’écart de −700 000 € entre les colonnes avant et après diffère de l’ajustement imprimé de −200 000 €", "INCERTAIN")
		gap.Comparison = &shared.SourceComparison{Before: new(int64(717_945_712)), After: new(int64(647_945_712)), Printed: new(int64(-20_000_000))}
		add("divergence", gap, true)
	case "D07":
		f.second.Profiles = []string{"SERVICE"}
		title = "Recrutement pour le recensement"
		decision = "Le conseil décide de recruter sept agents vacataires pour le recensement"
		dates := fact("D07-recrutement", "DATE", "Le recensement général se déroule du 21 janvier au 27 février 2027", "PREVU")
		dates.ID = "D07-general"
		general := add("calendrier", dates, true)
		rows["dates"] = inventoryCoverage{Slot: "dates", State: "ETABLI", FactIDs: []string{general}}
		add("calendrier", fact("D07-hmsa", "DATE", "Les habitations mobiles et les personnes sans abri sont recensées les 21 et 22 janvier 2027", "PREVU"), true)
		public := fact("D07-hmsa", "CIVIC_SCOPE", "Le recensement inclut les habitations mobiles et les personnes sans abri", "PREVU")
		public.ID = "D07-public"
		add("public", public, true)
		for _, rate := range []struct {
			id, basis string
			cents     int64
		}{
			{"logement", "par formulaire logement", 207}, {"famille", "par enquête famille", 200},
			{"individuel", "par formulaire individuel", 311}, {"formation", "pour la formation et le repérage", 7500},
			{"transport", "pour les transports sur la période", 3500},
		} {
			tariff := money("D07-bareme", "Rémunération prévue", "TARIF", "TARIF", "2027", rate.basis, rate.cents)
			tariff.ID = "D07-" + rate.id
			add("tarifs", tariff, true)
		}
	default:
		t.Fatalf("unexpected document %s", doc.ID)
	}
	decisionAnnotation := prefix + "-decision"
	if prefix == "D07" {
		decisionAnnotation = "D07-recrutement"
	}
	mainDecision := fact(decisionAnnotation, "DECISION", decision, "ADOPTE")
	mainDecision.ID += "-acte"
	mainID := add("decision", mainDecision, false)
	f.draft = inventoryDraft{TopicTag: validTopicTags[0], ClimateImpact: "neutre", IsSubstantial: new(true),
		Lines: []inventoryDraftLine{
			{Field: "title", Text: title, FactIDs: []string{mainID}},
			{Field: "summary", Text: decision + ".", FactIDs: []string{mainID}},
			{Field: "decision", Text: decision + ".", FactIDs: []string{mainID}},
		}}
	f.review.Profiles = append([]string{"ACTE"}, f.second.Profiles...)
	for _, profile := range f.review.Profiles {
		for _, slot := range experimentSlots[profile] {
			f.review.Coverage = append(f.review.Coverage, rows[slot])
		}
	}
	for _, id := range requiredInventoryProse(f.review.Coverage) {
		if id == mainID {
			continue
		}
		for _, source := range f.second.Facts {
			if "b_"+source.ID == id {
				f.draft.Lines = append(f.draft.Lines, inventoryDraftLine{Field: "key_points", Text: source.Label + ".", FactIDs: []string{id}})
			}
		}
	}
	return f
}

func inventoryDocument(t *testing.T, prefix string) comparisonDocument {
	t.Helper()
	for _, doc := range extractionComparisonCorpus(t) {
		if strings.HasPrefix(doc.ID, prefix) {
			return doc
		}
	}
	t.Fatalf("missing document %s", prefix)
	return comparisonDocument{}
}

func (f inventoryFixture) stages() map[string]any {
	report := inventoryDraftReview{Omissions: []string{}}
	for i := range f.draft.Lines {
		report.Checks = append(report.Checks, inventoryDraftCheck{Index: new(i), State: "ETABLI"})
	}
	return map[string]any{
		"inventory_read": f.first, "inventory_blind_read": f.second, "inventory_source_review": f.review,
		"inventory_write": f.draft, "inventory_final_review": report,
	}
}

func inventorySimulation(t *testing.T, values map[string]any) inventoryGenerate {
	t.Helper()
	return func(_ context.Context, stage string, _ []*genai.Content, _ *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
		value, ok := values[stage]
		require.True(t, ok, stage)
		raw, err := json.Marshal(value)
		require.NoError(t, err)
		resp := factCheckResponse(string(raw))
		resp.ModelVersion = shared.GeminiFlashModel
		resp.UsageMetadata = &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: 100, CandidatesTokenCount: 90, ThoughtsTokenCount: 10, TotalTokenCount: 200}
		return resp, nil
	}
}

func inventoryTestExperiment(generate inventoryGenerate) *inventoryExperiment {
	return &inventoryExperiment{generate: generate, now: time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC), budget: 1_000_000_000}
}

func TestInventoryExperimentCorpus(t *testing.T) {
	for _, doc := range extractionComparisonCorpus(t) {
		t.Run(doc.ID, func(t *testing.T) {
			f := newInventoryFixture(t, doc)
			simulate := inventorySimulation(t, f.stages())
			var stages []string
			e := inventoryTestExperiment(func(ctx context.Context, stage string, contents []*genai.Content, cfg *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
				stages = append(stages, stage)
				require.Equal(t, genai.ThinkingLevelLow, cfg.ThinkingConfig.ThinkingLevel)
				require.NotNil(t, cfg.ResponseSchema)
				require.Len(t, contents, 1)
				require.Len(t, contents[0].Parts, 2)
				first, second := contents[0].Parts[0], contents[0].Parts[1]
				if len(stages) <= 3 {
					require.Equal(t, doc.SHA256, digest(first.InlineData.Data))
				}
				if stage == "inventory_blind_read" {
					require.Contains(t, second.Text, "Recherche indépendante")
					require.NotContains(t, second.Text, f.first.Facts[0].Evidence.Excerpt)
					require.NotContains(t, second.Text, f.draft.Lines[0].Text)
				}
				if stage == "inventory_source_review" {
					require.NotContains(t, second.Text, f.first.Facts[0].Evidence.Excerpt)
				}
				if len(stages) > 3 {
					require.Nil(t, first.InlineData)
					require.Nil(t, second.InlineData)
					require.NotContains(t, second.Text, "D23-recue")
				}
				return simulate(ctx, stage, contents, cfg)
			})
			result, err := e.analyze(context.Background(), doc.pdf, doc.Pages)
			require.NoError(t, err)
			require.Equal(t, []string{"inventory_read", "inventory_blind_read", "inventory_source_review", "inventory_write", "inventory_final_review"}, stages)
			require.Equal(t, int64(2_250_000), e.spent) // Includes thought tokens.
			require.True(t, result.SourceFacts.Reviewed())
			require.Equal(t, doc.SHA256, result.SourceFacts.PDFSHA256)
			body, err := factCheckPayload(result)
			require.NoError(t, err)
			require.Equal(t, result.SourceFacts.ReviewedPayloadSHA256, digest(body))
			item, err := attributevalue.MarshalMap(result.SourceFacts)
			require.NoError(t, err)
			var stored shared.SourceFacts
			require.NoError(t, attributevalue.UnmarshalMap(item, &stored))
			require.Equal(t, *result.SourceFacts, stored)

			byID := make(map[string]shared.SourceFact)
			for _, fact := range result.SourceFacts.Facts {
				byID[fact.ID] = fact
			}
			switch doc.ID[:3] {
			case "D23":
				require.NotContains(t, byID, "a_D23-recue")
				require.Contains(t, result.BudgetNote, "23 792 €")
				require.NotContains(t, result.BudgetNote, "perçue")
				require.Equal(t, int64(4_758_218), *byID["b_D23-assiette"].Money.Cents)
				require.Contains(t, strings.Join(result.KeyPoints, " "), "dans les six mois")
			case "D09":
				require.Equal(t, int64(-110_255_042), *byID["b_D09-investissement"].Money.Cents)
				require.Equal(t, "SITE", byID["b_D09-investissement"].Audience)
				require.Equal(t, int64(23_336_406), *byID["b_D09-fonctionnement"].Money.Cents)
			case "D10":
				require.Equal(t, int64(-120_000_000), *byID["b_D10-cp-total"].Money.Cents)
				require.Len(t, result.BudgetChanges, 3)
				require.Equal(t, 9, *result.Vote.Abstention)
				require.Equal(t, "BRIEF", byID["a_D10-vote"].Audience)
				require.Equal(t, int64(-70_000_000), *byID["b_D10-cp-prevert-columns"].Comparison.After-*byID["b_D10-cp-prevert-columns"].Comparison.Before)
			case "D07":
				require.Contains(t, strings.Join(result.KeyPoints, " "), "21 et 22 janvier 2027")
				require.Zero(t, result.BudgetImpact)
				require.Equal(t, int64(311), *byID["b_D07-individuel"].Money.Cents)
			}
		})
	}
}

func TestInventoryExperimentCoverageAndProof(t *testing.T) {
	doc := inventoryDocument(t, "D23")
	for _, test := range []struct {
		name, slot, state string
		want              error
	}{
		{"right page and insufficient evidence", "encaissement", "ETABLI", errFactCheckReview},
		{"omission still open after both readings", "assiette", "NON_RETROUVE", errFactCheckReview},
		{"unresolved ambiguity", "conditions", "AMBIGU", errFactCheckReview},
		{"unreadable evidence", "justificatifs", "ILLISIBLE", errFactCheckReview},
		{"missing coverage row", "echeance", "", errFactCheckIncomplete},
		{"invalid page in new proof", "assiette", "WRONG_PAGE", errFactCheckReview},
		{"ceiling mislabeled as received", "plafond", "WRONG_STAGE", errFactCheckReview},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newInventoryFixture(t, doc)
			for i, row := range f.review.Coverage {
				if row.Slot != test.slot {
					continue
				}
				switch test.state {
				case "":
					f.review.Coverage = append(f.review.Coverage[:i], f.review.Coverage[i+1:]...)
				case "ETABLI":
					// The page 6 quote is structurally valid. The source review
					// already denied that it attests a completed payment.
					require.True(t, validateInventoryProof(row.Proof, doc.Pages))
					row.State, row.FactIDs = "ETABLI", []string{"a_D23-recue"}
					f.review.Coverage[i] = row
				case "WRONG_PAGE":
					for j := range f.review.Judgments {
						if f.review.Judgments[j].ID == row.FactIDs[0] {
							f.review.Judgments[j].Proof[0].Page = doc.Pages + 1
						}
					}
				case "WRONG_STAGE":
					for j := range f.first.Facts {
						if "a_"+f.first.Facts[j].ID == row.FactIDs[0] {
							f.first.Facts[j].Status = "RECU"
						}
					}
					// Isolate the financial Go validation from the contradictory
					// absence guard and simulate an overconfident review.
					for k := range f.review.Coverage {
						if f.review.Coverage[k].Slot == "encaissement" {
							f.review.Coverage[k] = inventoryCoverage{Slot: "encaissement", State: "ETABLI", FactIDs: row.FactIDs}
						}
					}
				default:
					f.review.Coverage[i] = inventoryCoverage{Slot: test.slot, State: test.state}
				}
				break
			}
			e := inventoryTestExperiment(inventorySimulation(t, f.stages()))
			got, err := e.analyze(context.Background(), doc.pdf, doc.Pages)
			require.ErrorIs(t, err, test.want)
			require.Nil(t, got)
			require.Equal(t, 3, e.calls, "do not write from an unresolved inventory")
			if test.state == "WRONG_STAGE" {
				require.ErrorContains(t, err, "completed transfer")
			}
			if containsValue([]string{"NON_RETROUVE", "AMBIGU", "ILLISIBLE"}, test.state) {
				var pending *inventoryReviewRequired
				require.ErrorAs(t, err, &pending)
				require.Equal(t, test.slot, pending.Coverage.Slot)
				require.Equal(t, test.state, pending.Coverage.State)
			}
		})
	}
}

func TestInventoryExperimentDraftFidelity(t *testing.T) {
	doc := inventoryDocument(t, "D23")
	t.Run("secondary fact and rejected paid assertion need not appear in a good draft", func(t *testing.T) {
		f := newInventoryFixture(t, doc)
		secondary := pilotFact(t, map[string]pilotAnnotation{doc.Secondary[0].ID: doc.Secondary[0]},
			"D23-arbres", "OTHER", "EXTRACTION", "La convention indique 495 arbres", "CONSTATE")
		f.second.Facts = append(f.second.Facts, secondary)
		f.review.Judgments = append(f.review.Judgments, inventoryJudgment{ID: "b_D23-arbres", State: "ETABLI", Proof: []shared.PDFPassage{secondary.Evidence}})
		e := inventoryTestExperiment(inventorySimulation(t, f.stages()))
		result, err := e.analyze(context.Background(), doc.pdf, doc.Pages)
		require.NoError(t, err)
		require.NotContains(t, result.Summary, "495")
	})
	for _, test := range []struct {
		name  string
		stage string
		want  error
	}{
		{"invented paid claim with valid id", "false", errFactCheckRejected},
		{"essential omission despite valid id", "omission", errFactCheckRejected},
		{"invalid final review", "incomplete", errFactCheckIncomplete},
		{"invented fact identifier", "id", errFactCheckRejected},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newInventoryFixture(t, doc)
			switch test.stage {
			case "false":
				f.draft.Lines[1].Text = "La commune a déjà perçu 23 792 €."
				f.draft.Lines[1].FactIDs = []string{"a_D23-plafond"}
			case "omission":
				for i, line := range f.draft.Lines {
					if line.FactIDs[0] == "b_D23-echeance" {
						f.draft.Lines[i].Text = "Des justificatifs sont à fournir."
					}
				}
			case "id":
				f.draft.Lines[1].FactIDs = []string{"a_D23-recue"}
			}
			stages := f.stages()
			report := stages["inventory_final_review"].(inventoryDraftReview)
			switch test.stage {
			case "false":
				report.Checks[1].State = "NON_ETAYE"
			case "omission":
				report.Omissions = append(report.Omissions, "b_D23-echeance")
			case "incomplete":
				report.Checks[len(report.Checks)-1].Index = report.Checks[0].Index
			}
			stages["inventory_final_review"] = report
			e := inventoryTestExperiment(inventorySimulation(t, stages))
			got, err := e.analyze(context.Background(), doc.pdf, doc.Pages)
			require.ErrorIs(t, err, test.want)
			require.Nil(t, got)
			if test.stage == "id" {
				require.Equal(t, 4, e.calls)
			} else {
				require.Equal(t, 5, e.calls)
			}
		})
	}
}

func TestInventoryExperimentTechnicalFailures(t *testing.T) {
	doc := inventoryDocument(t, "D23")
	f := newInventoryFixture(t, doc)
	valid := inventorySimulation(t, f.stages())
	for _, test := range []struct {
		name, at  string
		wantCalls int
		mutate    func(*genai.GenerateContentResponse) error
		want      error
	}{
		{"max tokens", "inventory_source_review", 3, func(r *genai.GenerateContentResponse) error {
			r.Candidates[0].FinishReason = genai.FinishReasonMaxTokens
			return nil
		}, errFactCheckIncomplete},
		{"timeout", "inventory_blind_read", 2, func(*genai.GenerateContentResponse) error {
			return context.DeadlineExceeded
		}, context.DeadlineExceeded},
		{"usage missing", "inventory_read", 1, func(r *genai.GenerateContentResponse) error {
			r.UsageMetadata = nil
			return nil
		}, errFactCheckIncomplete},
		{"broken JSON", "inventory_write", 4, func(r *genai.GenerateContentResponse) error {
			r.Candidates[0].Content.Parts[0].Text = "}{"
			return nil
		}, errFactCheckIncomplete},
		{"usage exceeds reserve", "inventory_read", 1, func(r *genai.GenerateContentResponse) error {
			r.UsageMetadata.PromptTokenCount = experimentPDFInput + 1
			return nil
		}, errFactCheckIncomplete},
		{"empty candidate", "inventory_final_review", 5, func(r *genai.GenerateContentResponse) error {
			r.Candidates = nil
			return nil
		}, errFactCheckIncomplete},
	} {
		t.Run(test.name, func(t *testing.T) {
			e := inventoryTestExperiment(func(ctx context.Context, stage string, c []*genai.Content, cfg *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
				r, err := valid(ctx, stage, c, cfg)
				if stage == test.at {
					err = test.mutate(r)
				}
				return r, err
			})
			out, err := e.analyze(context.Background(), doc.pdf, doc.Pages)
			require.Nil(t, out)
			require.ErrorIs(t, err, test.want)
			require.Equal(t, test.wantCalls, e.calls)
			if test.name == "max tokens" {
				require.ErrorContains(t, err, "MAX_TOKENS")
			}
		})
	}
}

func TestInventoryExperimentRestartsAndConcurrentRenders(t *testing.T) {
	doc := inventoryDocument(t, "D09")
	f := newInventoryFixture(t, doc)
	valid := inventorySimulation(t, f.stages())
	reader := inventoryTestExperiment(func(ctx context.Context, stage string, c []*genai.Content, cfg *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
		if stage == "inventory_write" {
			return nil, context.DeadlineExceeded
		}
		return valid(ctx, stage, c, cfg)
	})
	sealed, err := reader.verifyInventory(context.Background(), doc.pdf, doc.Pages)
	require.NoError(t, err)
	_, err = reader.renderInventory(context.Background(), doc.SHA256, sealed)
	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, 4, reader.calls)

	t.Run("changed pdf or checkpoint refuses restart", func(t *testing.T) {
		e := inventoryTestExperiment(valid)
		_, err := e.renderInventory(context.Background(), digest([]byte("different PDF")), sealed)
		require.ErrorContains(t, err, "source PDF version changed")
		corrupt := verifiedInventory{hash: sealed.hash, data: append([]byte(nil), sealed.data...)}
		corrupt.data[0] ^= 1
		_, err = e.renderInventory(context.Background(), doc.SHA256, corrupt)
		require.ErrorContains(t, err, "verified inventory changed")
		require.Zero(t, e.calls)
	})
	for _, attempt := range []string{"resumed", "concurrent"} {
		t.Run(attempt, func(t *testing.T) {
			t.Parallel()
			e := inventoryTestExperiment(inventorySimulation(t, f.stages()))
			got, err := e.renderInventory(context.Background(), doc.SHA256, sealed)
			require.NoError(t, err)
			require.Equal(t, 2, e.calls)
			require.Equal(t, sealed.hash, digest(sealed.data))
			require.True(t, got.SourceFacts.Reviewed())
		})
	}
}

func TestInventoryExperimentResourceGuards(t *testing.T) {
	doc := inventoryDocument(t, "D09")
	valid := inventorySimulation(t, newInventoryFixture(t, doc).stages())
	e := inventoryTestExperiment(valid)
	e.budget = 60_719_999
	_, err := e.analyze(context.Background(), doc.pdf, doc.Pages)
	require.ErrorContains(t, err, "budget reservation exceeded")
	require.Zero(t, e.calls)
	require.Equal(t, int64(60_720_000), experimentNanoUSD(e.now, experimentPDFInput, 8192))
	require.Equal(t, int64(121_440_000), experimentNanoUSD(e.now.AddDate(1, 0, 0), experimentPDFInput, 8192))
	e.budget = 1_000_000_000
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_, err = e.analyze(ctx, doc.pdf, doc.Pages)
	require.ErrorContains(t, err, "insufficient time")
	_, err = e.analyze(context.Background(), make([]byte, experimentMaxPDF+1), doc.Pages)
	require.ErrorContains(t, err, "unsupported PDF size")
	_, err = e.analyze(context.Background(), doc.pdf, 1000)
	require.ErrorContains(t, err, "input token envelope")
	require.Zero(t, e.calls)
	require.ErrorContains(t, checkInventoryStorageSize(&GeminiResult{Title: strings.Repeat("x", experimentMaxItem)}), "storage envelope")
	_, err = e.analyze(context.Background(), doc.pdf, doc.Pages)
	require.NoError(t, err)
	_, err = e.analyze(context.Background(), doc.pdf, doc.Pages)
	require.ErrorContains(t, err, "no call available")
	require.Equal(t, experimentMaxCalls, e.calls)
}

func TestInventoryExperimentPrintedTotals(t *testing.T) {
	doc := inventoryDocument(t, "D10")
	for _, test := range []struct {
		name string
		edit func(*inventoryFixture)
		want string
	}{
		{"printed total and components need not be linked", func(f *inventoryFixture) {
			for _, fact := range f.second.Facts {
				if fact.ID == "D10-cp-total" {
					fact.Money.TotalOf = nil
				}
			}
		}, ""},
		{"a claimed partition must add up", func(f *inventoryFixture) {
			for _, fact := range f.second.Facts {
				if fact.ID == "D10-cp-total" {
					fact.Money.TotalOf = fact.Money.TotalOf[:1]
				}
			}
		}, "total"},
		{"a table proof needs a cell locator", func(f *inventoryFixture) {
			for _, judgment := range f.review.Judgments {
				if judgment.ID == "b_D10-cp-total" {
					judgment.Proof[0].Cell = ""
				}
			}
		}, "incompatible fact for totaux"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newInventoryFixture(t, doc)
			test.edit(&f)
			e := inventoryTestExperiment(inventorySimulation(t, f.stages()))
			result, err := e.analyze(context.Background(), doc.pdf, doc.Pages)
			if test.want != "" {
				require.ErrorIs(t, err, errFactCheckReview)
				require.ErrorContains(t, err, test.want)
				require.Nil(t, result)
			} else {
				require.NoError(t, err)
				require.Len(t, result.BudgetChanges, 3)
			}
		})
	}
}
