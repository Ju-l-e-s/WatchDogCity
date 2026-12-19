package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

const (
	pilotReferenceSHA  = "bdb67392e891e5499b870ea098f21168ff1ae62bc4511fc10fbe982d3472889a"
	pilotBaselineSHA   = "1a99a278b0948989b6b48b7884bb34aa4cf669c353d3d96666efd0abd5640db3"
	pilotArchiveCorpus = "../../docs/archive/gemini-2026-11/lambdas/worker/corpus"
)

type pilotAnnotation struct {
	ID       string          `json:"id"`
	Value    json.RawMessage `json:"value"`
	Evidence []struct {
		Page    int    `json:"page"`
		Excerpt string `json:"excerpt"`
		Passage string `json:"passage"`
	} `json:"evidence"`
}

type pilotDocument struct {
	ID            string            `json:"id"`
	SHA256        string            `json:"sha256"`
	Pages         int               `json:"pages"`
	Facts         []pilotAnnotation `json:"critical_facts"`
	Discrepancies []pilotAnnotation `json:"source_discrepancies"`
	Secondary     []pilotAnnotation `json:"secondary_facts"`
}

func loadPilotCorpus(t *testing.T) []pilotDocument {
	t.Helper()
	raw, err := os.ReadFile("corpus/pilot_2026-11.json")
	require.NoError(t, err)
	require.Equal(t, pilotReferenceSHA, digest(raw))
	var corpus struct{ Documents []pilotDocument }
	require.NoError(t, json.Unmarshal(raw, &corpus))
	require.Len(t, corpus.Documents, 4)
	return corpus.Documents
}

func readPublicPDFFixture(t *testing.T, sourceID, sourceSHA string) []byte {
	t.Helper()
	const fixtures = "corpus/fixtures"
	raw, err := os.ReadFile(filepath.Join(fixtures, "public-manifest.json"))
	require.NoError(t, err)
	var manifest struct {
		Kind      string `json:"kind"`
		Documents map[string]struct {
			File         string `json:"file"`
			SourceSHA    string `json:"source_sha256"`
			SyntheticSHA string `json:"synthetic_sha256"`
		} `json:"documents"`
	}
	require.NoError(t, json.Unmarshal(raw, &manifest))
	require.Equal(t, "synthetic", manifest.Kind)
	entry, ok := manifest.Documents[sourceID]
	require.True(t, ok, "missing fixture for %s", sourceID)
	require.True(t, strings.HasSuffix(entry.File, ".synthetic.pdf"))
	if sourceSHA != "" {
		require.Equal(t, sourceSHA, entry.SourceSHA)
	}
	pdf, err := os.ReadFile(filepath.Join(fixtures, entry.File))
	require.NoError(t, err)
	require.Equal(t, entry.SyntheticSHA, digest(pdf))
	require.NotEqual(t, entry.SourceSHA, entry.SyntheticSHA)
	return pdf
}

func readPilotPDF(t *testing.T, doc pilotDocument) []byte {
	t.Helper()
	return readPublicPDFFixture(t, doc.ID, doc.SHA256)
}

func findPilotDocument(t *testing.T, prefix string) pilotDocument {
	t.Helper()
	for _, doc := range loadPilotCorpus(t) {
		if strings.HasPrefix(doc.ID, prefix+"-") {
			return doc
		}
	}
	t.Fatalf("missing pilot PDF for %s", prefix)
	return pilotDocument{}
}

func TestPilotSourceFactsOffline(t *testing.T) {
	baselineRaw, err := os.ReadFile("corpus/pilot_2026-11_baseline.json")
	require.NoError(t, err)
	var baseline struct {
		Metadata struct {
			Reference string `json:"reference_sha256"`
		}
		Records []struct {
			Kind, Case string
			Data       json.RawMessage
		}
	}
	require.NoError(t, json.Unmarshal(baselineRaw, &baseline))
	require.Equal(t, pilotReferenceSHA, baseline.Metadata.Reference)
	snapshots := make(map[string]GeminiResult)
	for _, record := range baseline.Records {
		if record.Kind == "normalized_extraction" {
			var result GeminiResult
			require.NoError(t, json.Unmarshal(record.Data, &result))
			snapshots[record.Case] = result
		}
	}
	require.Len(t, snapshots, 4)
	for _, doc := range loadPilotCorpus(t) {
		t.Run(doc.ID, func(t *testing.T) {
			readPilotPDF(t, doc)
			facts := make(map[string]pilotAnnotation)
			for _, annotation := range append(append([]pilotAnnotation{}, doc.Facts...), doc.Discrepancies...) {
				require.NotEmpty(t, annotation.Evidence)
				for _, evidence := range annotation.Evidence {
					require.GreaterOrEqual(t, evidence.Page, 1)
					require.LessOrEqual(t, evidence.Page, doc.Pages)
					require.NotEmpty(t, evidence.Excerpt)
				}
				facts[annotation.ID] = annotation
			}
			for _, annotation := range doc.Secondary {
				require.NotEmpty(t, annotation.Evidence)
				for _, evidence := range annotation.Evidence {
					require.GreaterOrEqual(t, evidence.Page, 1)
					require.LessOrEqual(t, evidence.Page, doc.Pages)
					require.NotEmpty(t, evidence.Excerpt)
				}
			}
			result, present := snapshots[doc.ID]
			require.True(t, present)
			require.Empty(t, result.CriticalFacts)
			require.Error(t, validateCriticalFacts(&result))

			// Build the corrected candidate from the frozen annotations. The
			// baseline remains separate and is exercised with simulated findings.
			baselineCandidate := result
			prefix := doc.ID[:3]
			decisionID := prefix + "-decision"
			if prefix == "D07" {
				decisionID = "D07-recrutement"
			}
			var decisionText string
			if prefix == "D07" {
				decisionText = "Le conseil décide de recruter sept agents vacataires pour le recensement du 21 janvier au 27 février 2027"
			} else {
				require.NoError(t, json.Unmarshal(facts[decisionID].Value, &decisionText))
			}
			decision := pilotFact(t, facts, decisionID, "DECISION", "BRIEF", decisionText, "ADOPTE")
			result.Summary = decisionText
			result.AnalysisData.Decision = &decisionText
			result.AnalysisData.Impacts = new("Néant")
			result.AnalysisData.Contexte = nil
			result.AnalysisData.PointsDebattus = nil
			result.KeyPoints = nil
			result.Disagreements = nil
			result.CriticalFacts = []shared.SourceFact{decision}
			vote := pilotFact(t, facts, prefix+"-vote", "VOTE", "BRIEF", "Vote du conseil", "CONSTATE")
			var votes struct{ For, Against, Abstentions int }
			require.NoError(t, json.Unmarshal(facts[vote.ID].Value, &votes))
			vote.Vote = &shared.SourceVote{For: &votes.For, Against: &votes.Against, Abstain: &votes.Abstentions}
			result.CriticalFacts = append(result.CriticalFacts, vote)

			var findings []factCheckFinding
			switch prefix {
			case "D10":
				finance := pilotMoney(t, facts, "D10-cp-total", "Total de la variation imprimée des CP", "CP", "TOTAL", "2026", "", -120_000_000)
				require.Contains(t, finance.Text(), "−1 200 000 € 2026")
				comparison := pilotFact(t, facts, "D10-cp-prevert-columns", "DISCREPANCY", "SITE", "Écart dans le tableau Prévert", "INCERTAIN")
				comparison.Comparison = &shared.SourceComparison{Before: new(int64(717_945_712)), After: new(int64(647_945_712)), Printed: new(int64(-20_000_000))}
				for _, text := range []string{"7 179 457,12 €", "6 479 457,12 €", "−200 000 €", "−700 000 €"} {
					require.Contains(t, comparison.Text(), text)
				}
				require.Len(t, baselineCandidate.BudgetChanges, 3)
				findings = append(findings, pilotFinding(finance, "OMISSION", "critical_facts", "Total explicite absent de la sortie du pilote"))
				result.CriticalFacts = append(result.CriticalFacts, finance, comparison,
					pilotMoney(t, facts, "D10-ap-prevert", "Révision de l’enveloppe Prévert", "AP", "COMPOSANTE", "2026", "", -50_000_000),
					pilotMoney(t, facts, "D10-cp-prevert", "Réajustement imprimé des crédits Prévert", "CP", "COMPOSANTE", "2026", "", -20_000_000),
					pilotMoney(t, facts, "D10-cp-complexe", "Réajustement des crédits du complexe sportif", "CP", "COMPOSANTE", "2026", "", -100_000_000))
				disclosed := pilotFinding(comparison, "SOURCE_AMBIGUITY", "critical_facts", "Le tableau présente les deux lectures")
				disclosed.FactID, disclosed.Resolution = comparison.ID, "DISCLOSED"
				review, err := parseFactCheckResponse(factCheckFixtureResponse(result.CriticalFacts, disclosed))
				require.NoError(t, err)
				require.NoError(t, acceptFactCheck(review, result.CriticalFacts))
				comparison.Comparison.Printed = new(int64(-70_000_000))
				require.ErrorContains(t, validateCriticalFacts(&result), "invalid documentary discrepancy")
				comparison.Comparison.Printed = new(int64(-20_000_000))
			case "D09":
				invest := pilotMoney(t, facts, "D09-investissement", "Variation de la section investissement", "INVESTISSEMENT", "TOTAL", "2026", "", -110_255_042)
				operation := pilotMoney(t, facts, "D09-fonctionnement", "Variation de la section fonctionnement", "FONCTIONNEMENT", "TOTAL", "2026", "", 23_336_406)
				require.Contains(t, invest.Text(), "−1 102 550,42 €")
				require.Contains(t, operation.Text(), "233 364,06 €")
				reviewed := *baselineCandidate.AnalysisData.Contexte + *baselineCandidate.AnalysisData.Decision + *baselineCandidate.AnalysisData.Impacts
				require.Contains(t, reviewed, "budget supplémentaire")
				findings = append(findings, pilotFinding(decision, "CONTRADICTION", "analysis_data", "La décision modifie le budget 2026, sans constituer un budget supplémentaire"),
					pilotFinding(invest, "OMISSION", "critical_facts", "Total investissement omis"),
					pilotFinding(operation, "OMISSION", "critical_facts", "Total fonctionnement omis"))
				result.CriticalFacts = append(result.CriticalFacts, invest, operation)
			case "D07":
				require.Zero(t, result.BudgetImpact)
				require.False(t, result.IsSubstantial)
				mobile := pilotFact(t, facts, "D07-hmsa", "DATE", "SITE", "Recensement des habitations mobiles et des personnes sans abri les 21 et 22 janvier 2027", "PREVU")
				rate := pilotMoney(t, facts, "D07-bareme", "Rémunération prévue", "TARIF", "TARIF", "2027", "par formulaire logement", 207)
				require.Contains(t, rate.Text(), "2,07 € par formulaire logement")
				findings = append(findings, pilotFinding(mobile, "OMISSION", "critical_facts", "Dates du recensement spécifique manquantes"),
					pilotFinding(rate, "OMISSION", "critical_facts", "Tarif et dénominateur manquants"))
				rate.Audience = "SITE"
				result.CriticalFacts = append(result.CriticalFacts, mobile, rate,
					pilotFact(t, facts, "D07-budget", "OTHER", "SITE", "Le barème est variable et aucun total de dépense n’est indiqué", "CONSTATE"))
				for _, item := range []struct {
					id, basis string
					cents     int64
				}{
					{"famille", "par enquête famille", 200}, {"individuel", "par formulaire individuel", 311},
					{"formation", "pour la formation et le repérage", 7500}, {"transport", "pour les transports sur la période", 3500},
				} {
					tariff := pilotMoney(t, facts, "D07-bareme", "Rémunération prévue", "TARIF", "TARIF", "2027", item.basis, item.cents)
					tariff.ID, tariff.Audience = "D07-"+item.id, "SITE"
					result.CriticalFacts = append(result.CriticalFacts, tariff)
				}
			case "D23":
				require.Contains(t, baselineCandidate.BudgetNote, "perçue")
				result.BudgetNote = "Subvention plafonnée à 23 792 € et conditionnée par la convention signée et les justificatifs."
				period := pilotFact(t, facts, "D23-stade", "DATE", "SITE", "Campagne de plantations 2024–2025", "CONSTATE")
				stage := pilotFact(t, facts, "D23-stade", "EXECUTION", "BRIEF", "Travaux réalisés au parc des Sœurs de la Charité et dans la cour de l’école La Ferrade", "REALISE")
				siteEvidence := facts["D23-stade"].Evidence[1]
				stage.ID = "D23-sites"
				stage.Evidence = shared.PDFPassage{Page: siteEvidence.Page, Excerpt: siteEvidence.Excerpt, Cell: siteEvidence.Passage}
				condition := pilotFact(t, facts, "D23-conditions", "CONDITION", "BRIEF", "Versement unique sur justificatifs de la convention signée, à fournir dans les six mois suivant la fin des travaux", "CONDITIONNEL")
				cap := pilotMoney(t, facts, "D23-plafond", "Plafond de la subvention", "SUBVENTION", "PLAFOND", "", "", 2_379_200)
				findings = append(findings, pilotFinding(condition, "UNSUPPORTED", "budget_note", "Le versement n'est pas attesté"),
					pilotFinding(condition, "OMISSION", "critical_facts", "Conditions de versement manquantes"))
				cap.Status = "CONDITIONNEL"
				cost := pilotMoney(t, facts, "D23-plafond", "Coût éligible", "COUT_ELIGIBLE", "TOTAL", "", "HT", 4_758_218)
				cost.ID, cost.Audience = "D23-cout-eligible", "SITE"
				adjustment := pilotFact(t, facts, "D23-plafond", "CONDITION", "ARTICLE", "Le plafond de subvention peut diminuer si le coût réel est inférieur", "CONDITIONNEL")
				adjustment.ID = "D23-ajustement"
				result.CriticalFacts = append(result.CriticalFacts, condition, cap, stage, period, cost, adjustment)
			}

			require.NoError(t, validateGeminiResult(&result))
			require.NoError(t, validateCriticalFacts(&result))
			good, err := parseFactCheckResponse(factCheckFixtureResponse(result.CriticalFacts))
			require.NoError(t, err)
			require.NoError(t, acceptFactCheck(good, result.CriticalFacts))
			require.NoError(t, projectBudgetNote(&result))
			targets := financialTargets(&result)
			if prefix == "D07" {
				for _, field := range []string{"summary", "analysis_data.decision", "critical_facts[0].label"} {
					require.Equal(t, "SCOPE", targets[field].Mode)
					good.Financial = append(good.Financial, financialCheck{Field: field, Status: "SUPPORTED",
						Evidence: []shared.PDFPassage{decision.Evidence}})
				}
			}
			if target, ok := targets["budget_note"]; ok {
				require.Equal(t, "FINANCE", target.Mode)
				source := facts["D23-plafond"].Evidence[0]
				good.Financial = []financialCheck{{Field: "budget_note", Status: "SUPPORTED",
					Evidence: []shared.PDFPassage{{Page: source.Page, Excerpt: source.Excerpt}}}}
			}
			require.NoError(t, completePDFReview(context.Background(), good, result.CriticalFacts, targets,
				func(context.Context, string, *genai.Schema) (string, error) {
					t.Fatal("positive candidate with complete coverage did not need another call")
					return "", nil
				}))
			replayed, err := parseFactCheckResponse(factCheckFixtureResponse(result.CriticalFacts[:2], findings...))
			require.NoError(t, err)
			require.ErrorIs(t, acceptFactCheck(replayed, result.CriticalFacts[:2]), errFactCheckRejected)

			t.Run("missing or mismatched proof is technical", func(t *testing.T) {
				incomplete := good
				incomplete.Coverage = incomplete.Coverage[1:]
				err := acceptFactCheck(incomplete, result.CriticalFacts)
				require.ErrorContains(t, err, "incomplete coverage")
				require.False(t, isSubstantiveFactCheckRejection(err))

				good.Coverage[0].Page++
				err = acceptFactCheck(good, result.CriticalFacts)
				require.ErrorContains(t, err, "invalid coverage")
				require.False(t, isSubstantiveFactCheckRejection(err))
			})
			t.Run("unresolved critical ambiguity goes to review", func(t *testing.T) {
				finding := pilotFinding(decision, "SOURCE_AMBIGUITY", "critical_facts", "Le passage ne permet pas de trancher")
				finding.FactID, finding.Resolution = decision.ID, "REVIEW"
				response, err := parseFactCheckResponse(factCheckFixtureResponse(result.CriticalFacts, finding))
				require.NoError(t, err)
				require.ErrorIs(t, acceptFactCheck(response, result.CriticalFacts), errFactCheckReview)
			})
		})
	}
}

func pilotFact(t *testing.T, annotations map[string]pilotAnnotation, id, kind, audience, label, status string) shared.SourceFact {
	t.Helper()
	a, ok := annotations[id]
	require.True(t, ok, id)
	e := a.Evidence[0]
	return shared.SourceFact{ID: id, Kind: kind, Audience: audience, Label: label, Status: status,
		Evidence: shared.PDFPassage{Page: e.Page, Excerpt: e.Excerpt, Cell: e.Passage}}
}

func pilotMoney(t *testing.T, annotations map[string]pilotAnnotation, id, label, category, role, period, basis string, cents int64) shared.SourceFact {
	t.Helper()
	f := pilotFact(t, annotations, id, "FINANCE", "ARTICLE", label, "CONSTATE")
	f.Money = &shared.SourceMoney{Cents: &cents, Category: category, Role: role, Period: period, Basis: basis}
	return f
}

func pilotFinding(f shared.SourceFact, kind, field, reason string) factCheckFinding {
	return factCheckFinding{Kind: kind, Field: field, Claim: f.Text(), Reason: reason, Resolution: "BLOCK", Evidence: &f.Evidence}
}

func TestStructuredMoneyDoesNotRoundOrCombineCategories(t *testing.T) {
	decision := shared.SourceFact{ID: "decision", Kind: "DECISION", Audience: "BRIEF", Label: "Le conseil vote une modification", Status: "ADOPTE",
		Evidence: shared.PDFPassage{Page: 1, Excerpt: "Vote la modification"}}
	total := decision
	total.ID, total.Kind = "total", "FINANCE"
	total.Money = &shared.SourceMoney{Cents: new(int64(-120_000_000)), Category: "CP", Role: "TOTAL", Period: "2026", TotalOf: []string{"school", "sports"}}
	school, sports := total, total
	school.ID, sports.ID = "school", "sports"
	school.Money = &shared.SourceMoney{Cents: new(int64(-20_000_000)), Category: "CP", Role: "COMPOSANTE", Period: "2026"}
	sports.Money = &shared.SourceMoney{Cents: new(int64(-100_000_000)), Category: "CP", Role: "COMPOSANTE", Period: "2026"}
	candidate := &GeminiResult{CriticalFacts: []shared.SourceFact{decision, total, school, sports}}
	require.NoError(t, validateCriticalFacts(candidate))
	*school.Money.Cents = 20_000_000
	require.ErrorContains(t, validateCriticalFacts(candidate), "do not match")
	*school.Money.Cents = -20_000_000
	school.Money.Period = "2025"
	require.ErrorContains(t, validateCriticalFacts(candidate), "incomparable")
	school.Money.Period = "2026"
	school.Money.Category = "AP"
	require.ErrorContains(t, validateCriticalFacts(candidate), "incomparable")
	school.Money.Category = "CP"
	total.Money.TotalOf = []string{"school", "school", "sports"}
	require.ErrorContains(t, validateCriticalFacts(candidate), "duplicate")
	total.Money.TotalOf = nil
	require.NoError(t, validateCriticalFacts(candidate)) // A printed total may coexist with an incomplete breakdown.
	_, err := parseGeminiResponse(`{"budget_impact":12.75}`)
	require.Error(t, err)
}
