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

type pilotReply struct {
	Case, Stage, Text string
	FinishReason      string `json:"finish_reason"`
	Usage             genai.GenerateContentResponseUsageMetadata
}

func readPilotTwo(t *testing.T) []pilotReply {
	t.Helper()
	data, err := os.ReadFile("corpus/pilot_2026-11_second.json")
	require.NoError(t, err)
	var fixture struct {
		ReferenceSHA string `json:"reference_sha256"`
		BaselineSHA  string `json:"baseline_sha256"`
		Responses    []pilotReply
	}
	require.NoError(t, json.Unmarshal(data, &fixture))
	require.Equal(t, pilotReferenceSHA, fixture.ReferenceSHA)
	require.Equal(t, pilotBaselineSHA, fixture.BaselineSHA)
	base, err := os.ReadFile("corpus/pilot_2026-11_baseline.json")
	require.NoError(t, err)
	require.Equal(t, pilotBaselineSHA, digest(base))
	require.Len(t, fixture.Responses, 12)
	return fixture.Responses
}

func pilotTwoReply(t *testing.T, replies []pilotReply, id, stage string) pilotReply {
	t.Helper()
	for _, r := range replies {
		if r.Case == id && r.Stage == stage {
			return r
		}
	}
	t.Fatalf("pilot reply not found for %s / %s", id, stage)
	return pilotReply{}
}

func TestPilotTwoBudgetNoteAndVoteReplay(t *testing.T) {
	replies := readPilotTwo(t)
	pdf := []byte("%PDF")
	for _, row := range []struct {
		id   string
		test func(*testing.T, *GeminiResult, *GeminiResult)
	}{
		{"D23-2026_113.pdf", func(t *testing.T, raw, prepared *GeminiResult) {
			require.Contains(t, raw.BudgetNote, "perçue")
			require.Contains(t, prepared.BudgetNote, "23 792 €")
			for _, term := range []string{"perçue", "reçu", "payé", "n’a pas eu lieu"} {
				require.NotContains(t, prepared.BudgetNote, term)
			}
		}},
		{"D10-2026_128.pdf", func(t *testing.T, raw, prepared *GeminiResult) {
			requireAPCPReference(t, prepared)
			require.Equal(t, raw.Vote, prepared.Vote)
			require.Equal(t, "SITE", raw.CriticalFacts[1].Audience)
			require.Equal(t, "BRIEF", prepared.CriticalFacts[0].Audience)
			require.Equal(t, "BRIEF", prepared.CriticalFacts[1].Audience)
			prepared.CriticalFacts[1].Vote.Abstain = new(8)
			require.ErrorContains(t, validateCriticalFacts(prepared), "vote differs")
		}},
	} {
		t.Run(row.id, func(t *testing.T) {
			reply := pilotTwoReply(t, replies, row.id, "pdf_extract")
			raw, err := parseGeminiResponse(reply.Text)
			require.NoError(t, err)
			prepared, err := validatePDFExtraction(t.Context(), factCheckResponse(reply.Text), pdf)
			require.NoError(t, err)
			require.Equal(t, digest(pdf), prepared.SourceFacts.PDFSHA256)
			row.test(t, raw, prepared)
		})
	}
}

func TestBudgetNoteFromExactStageAndAmount(t *testing.T) {
	for _, tc := range []struct{ status, label string }{
		{"AUTORISE", "autorisé"}, {"ENGAGE", "engagé"}, {"PREVU", "prévu"}, {"CONDITIONNEL", "sous conditions"},
		{"REALISE", "réalisé"}, {"PAYE", "payé"}, {"RECU", "reçu"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			role, value := "MONTANT", "23 792,01 € en 2026"
			if tc.status == "CONDITIONNEL" {
				role, value = "PLAFOND", "23 792,01 € au maximum en 2026"
			}
			r := &GeminiResult{BudgetImpact: 23792, BudgetType: "RECETTE", BudgetNote: "perçue",
				CriticalFacts: []shared.SourceFact{{ID: "aide", Kind: "FINANCE", Status: tc.status,
					Money: &shared.SourceMoney{Cents: new(int64(2379201)), Category: "SUBVENTION", Role: role, Period: "en 2026"}},
					{ID: "cout", Kind: "FINANCE", Status: "CONSTATE",
						Money: &shared.SourceMoney{Cents: new(int64(4758218)), Category: "COUT_ELIGIBLE", Role: "TOTAL"}}}}
			require.NoError(t, projectBudgetNote(r))
			require.Contains(t, r.BudgetNote, value)
			require.Contains(t, r.BudgetNote, tc.label)
			require.NotContains(t, r.BudgetNote, "47 582,18")
			require.NotContains(t, r.BudgetNote, "perçue")
			r.CriticalFacts[0].Money.Cents = new(int64(2499900))
			require.ErrorIs(t, projectBudgetNote(r), errFactCheckReview)
		})
	}
}

func TestPilotSourceOnlyOmissions(t *testing.T) {
	replies := readPilotTwo(t)
	ctx := context.Background()
	for _, doc := range loadPilotCorpus(t) {
		t.Run(doc.ID, func(t *testing.T) {
			var missing []string
			switch doc.ID[:3] {
			case "D07":
				missing = []string{"D07-hmsa"}
			case "D09":
				missing = []string{"D09-investissement", "D09-fonctionnement"}
			case "D10":
				missing = []string{"D10-cp-total"}
			case "D23":
				missing = []string{"D23-conditions"}
			}
			replay := pilotTwoReply(t, replies, doc.ID, "pdf_extract")
			for _, absent := range map[string][]string{"D07": {"et 22 janvier"}, "D09": {"110255042", "23336406"},
				"D10": {"120000000", "1 200 000"}, "D23": {"justificatifs"}}[doc.ID[:3]] {
				require.NotContains(t, replay.Text, absent)
			}
			candidate, err := parseGeminiResponse(replay.Text)
			require.NoError(t, err)
			var source []shared.PDFPassage
			var omissions []factCheckFinding
			for _, fact := range doc.Facts {
				if !containsValue(missing, fact.ID) {
					continue
				}
				ref := fact.Evidence[0]
				// Use one independently sourced, atomic passage in each review.
				quote, _, _ := strings.Cut(ref.Excerpt, " […] ")
				source = append(source, shared.PDFPassage{Page: ref.Page, Excerpt: quote})
				omissions = append(omissions, factCheckFinding{Kind: "OMISSION", Field: "critical_facts", Claim: fact.ID,
					Resolution: "BLOCK", Reason: "Absent de la sortie brute", Evidence: &source[len(source)-1]})
			}
			require.Len(t, source, len(missing))
			actual, err := parseFactCheckResponse(factCheckFixtureResponse(candidate.CriticalFacts, omissions...))
			require.NoError(t, err)
			count := 0
			require.ErrorIs(t, completePDFReview(ctx, actual, candidate.CriticalFacts, nil, func(_ context.Context, prompt string, _ *genai.Schema) (string, error) {
				count++
				for _, finding := range omissions {
					require.NotContains(t, prompt, finding.Claim)
					require.NotContains(t, prompt, finding.Evidence.Excerpt)
				}
				json, err := json.Marshal(map[string]any{"passages": source})
				require.NoError(t, err)
				return string(json), nil
			}), errFactCheckRejected)
			require.Equal(t, 1, count)
			// A source-only pass that cannot recover the same independent
			// passage leaves the decision for review, without claiming a miss.
			require.ErrorIs(t, completePDFReview(ctx, actual, candidate.CriticalFacts, nil, func(context.Context, string, *genai.Schema) (string, error) {
				return `{"passages":[]}`, nil
			}), errFactCheckReview)
			// The positive source fixtures in TestPilotSourceFactsOffline
			// include the missing facts. Blank reports must not create an
			// omission here just because the historical candidate missed one.
			actual.Findings = nil
			require.NoError(t, completePDFReview(ctx, actual, candidate.CriticalFacts, nil, func(context.Context, string, *genai.Schema) (string, error) {
				t.Fatal("unexpected extra call without a pending check")
				return "", nil
			}))
		})
	}
}

func TestD23FinancialReviewTargetedMutations(t *testing.T) {
	replies := readPilotTwo(t)
	raw := pilotTwoReply(t, replies, "D23-2026_113.pdf", "pdf_extract")
	report, err := parseFactCheckResponse(pilotTwoReply(t, replies, raw.Case, "pdf_verify").Text)
	require.NoError(t, err)
	require.Empty(t, report.Findings, "second pilot accepted this candidate")
	r, err := parseGeminiResponse(raw.Text)
	require.NoError(t, err)
	require.Contains(t, r.BudgetNote, "perçue")
	for _, name := range []string{"budget_note", "summary", "analysis_data.impacts", "key_points[0]"} {
		t.Run(name, func(t *testing.T) {
			claim := "La commune a encaissé la subvention."
			r := *r
			r.BudgetNote = "Subvention sous conditions."
			switch name {
			case "budget_note":
				r.BudgetNote = claim
			case "summary":
				r.Summary = claim
			case "analysis_data.impacts":
				r.AnalysisData.Impacts = &claim
			case "key_points[0]":
				r.KeyPoints = []string{claim}
			}
			targets := financialTargets(&r)
			require.Contains(t, targets, name)
			calls := 0
			err := completePDFReview(context.Background(), report, r.CriticalFacts, targets,
				func(_ context.Context, prompt string, _ *genai.Schema) (string, error) {
					calls++
					require.Contains(t, prompt, claim)
					out, err := json.Marshal(map[string]any{"financial_checks": []financialCheck{{Field: name, Status: "UNSUPPORTED"}}})
					require.NoError(t, err)
					return string(out), nil
				})
			require.ErrorIs(t, err, errFactCheckRejected)
			require.ErrorContains(t, err, name)
			require.Equal(t, 1, calls)
		})
	}
}

func TestFinancialJudgmentRequiresEvidenceForCompletedStage(t *testing.T) {
	evidence := &shared.PDFPassage{Page: 2, Excerpt: "La subvention a été créditée le 18 mars."}
	facts := []shared.SourceFact{{ID: "payment", Status: "RECU", Evidence: *evidence}}
	report, err := parseFactCheckResponse(factCheckFixtureResponse(facts))
	require.NoError(t, err)
	targets := map[string]financialTarget{"critical_facts[0]": {Mode: "TRANSFER", Value: facts[0]}}
	report.Financial = []financialCheck{{Field: "critical_facts[0]", Status: "SUPPORTED", Evidence: []shared.PDFPassage{*evidence}}}
	for _, tc := range []struct {
		name    string
		check   financialCheck
		wantErr error
	}{
		{"passage attesting receipt", report.Financial[0], nil},
		{"no evidence", financialCheck{Field: "critical_facts[0]", Status: "SUPPORTED"}, errFactCheckReview},
		{"no-completed-transfer verdict for completed claim", financialCheck{Field: "critical_facts[0]", Status: "NO_COMPLETED_TRANSFER"}, errFactCheckReview},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			err := completePDFReview(context.Background(), report, facts, targets, func(context.Context, string, *genai.Schema) (string, error) {
				calls++
				out, err := json.Marshal(map[string]any{"financial_checks": []financialCheck{tc.check}})
				return string(out), err
			})
			require.ErrorIs(t, err, tc.wantErr)
			require.Equal(t, 1, calls)
		})
	}
	future := &GeminiResult{Summary: "Le fonds sera versé sur justificatifs."}
	require.Equal(t, "SIGNAL", financialTargets(future)["summary"].Mode)
	require.NoError(t, completePDFReview(context.Background(), factCheckResult{Financial: []financialCheck{{Field: "summary", Status: "NO_COMPLETED_TRANSFER"}}},
		nil, financialTargets(future), func(context.Context, string, *genai.Schema) (string, error) {
			t.Fatal("unexpected targeted check on confirmed future phrasing")
			return "", nil
		}))
}

func TestPilotD23MaxTokensIsIncomplete(t *testing.T) {
	replay := pilotTwoReply(t, readPilotTwo(t), "control_omission", "pdf_verify")
	require.Equal(t, "MAX_TOKENS", replay.FinishReason)
	require.EqualValues(t, 3518, replay.Usage.ThoughtsTokenCount)
	require.False(t, json.Valid([]byte(replay.Text)))
	calls := 0
	resp, raw, err := callFactCheckWithResponseRetry(context.Background(), nil, parseFactCheckResponse, func(context.Context) (*genai.GenerateContentResponse, error) {
		calls++
		fixture := factCheckResponse(replay.Text)
		fixture.Candidates[0].FinishReason = genai.FinishReason(replay.FinishReason)
		fixture.UsageMetadata = &replay.Usage
		return fixture, nil
	})
	require.ErrorIs(t, err, errFactCheckIncomplete)
	require.ErrorContains(t, err, "MAX_TOKENS")
	require.False(t, isSubstantiveFactCheckRejection(err))
	require.Empty(t, raw)
	require.Nil(t, resp)
	require.Equal(t, 1, calls)
}

func TestPDFReviewFindingPaths(t *testing.T) {
	candidate := &GeminiResult{BudgetNote: "Montant prévu", KeyPoints: []string{"Le conseil approuve la convention."}}
	payload, err := factCheckPayload(candidate)
	require.NoError(t, err)
	for _, path := range []string{"budget_note", "analysis_data.decision", "key_points[0]", "critical_facts"} {
		require.NoError(t, validateFindingPaths(payload, []factCheckFinding{{Field: path}}))
	}
	for _, path := range []string{"budget_note.amount", "analysis_data.fake", "key_points[1]", "key_points[0", "key_points[0].missing"} {
		require.ErrorIs(t, validateFindingPaths(payload, []factCheckFinding{{Field: path}}), errFactCheckIncomplete)
	}
}

func TestMinorOmissionCannotMaskRejectedFinancialClaim(t *testing.T) {
	report := factCheckResult{
		Findings:  []factCheckFinding{{Kind: "OMISSION", Field: "summary", Resolution: "NON_CRITICAL"}},
		Financial: []financialCheck{{Field: "budget_note", Status: "UNSUPPORTED"}},
	}
	err := completePDFReview(context.Background(), report, nil, map[string]financialTarget{"budget_note": {}}, nil)
	require.ErrorIs(t, err, errFactCheckRejected)
}
