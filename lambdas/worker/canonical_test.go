package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

func fromArchive(t *testing.T, r GeminiResult) factDraft {
	d := factDraft{Topic: r.TopicTag}
	for _, f := range r.CriticalFacts {
		if f.Kind == "VOTE" {
			continue
		}
		if f.Kind == "DECISION" && (f.Status == "ADOPTE" || (f.Status == "INCERTAIN" && printedRejection.MatchString(f.Evidence.Excerpt) && rejectionWord.MatchString(f.Label))) {
			f.Status = ""
		}
		if m := f.Money; r.BudgetImpact > 0 && validMoneyLink(m, r) {
			require.Nil(t, d.Principal, "ambiguous migration")
			d.Principal = &principalLink{f.ID, r.BudgetType}
		}
		d.Facts = append(d.Facts, f)
	}
	return d
}

func validMoneyLink(m *shared.SourceMoney, r GeminiResult) bool {
	return m != nil && validCents(m.Cents) && (*m.Cents+50)/100 == r.BudgetImpact && matchesBudgetType(m.Category, r.BudgetType)
}

// Decode the frozen wire format in tests only. Never map an old report to PASS.
type archiveReport struct {
	factCheckResult
	Axes json.RawMessage `json:"axes"`
}

func replayObjections(r archiveReport) []objection {
	var out []objection
	for _, f := range r.Findings {
		kind := "ERROR"
		if f.Kind == "OMISSION" {
			kind = "OMISSION"
		}
		if f.Kind == "SOURCE_AMBIGUITY" {
			kind = "UNCERTAIN"
		}
		out = append(out, objection{kind, f.Reason, f.Proposal})
	}
	return out
}

// Read only the pinned private checkpoints. Never send or stamp a replay.
func TestArchiveComparison(t *testing.T) {
	dir := os.Getenv("WDC_OFFLINE_REPLAY")
	if dir == "" {
		t.Skip("requires private November archives")
	}
	require.NotNil(t, inventoryReader)
	var total, negative, ready, checked, canonicalReady, latestReady, converted int
	originals := map[string]bool{}
	var views []shared.DeliberationView
	simulation := t.TempDir()
	for _, pattern := range []string{"pr24-real-*/verified", "s52-*", "s54-*", "s58-*", "s59-*", "s61-*"} {
		paths, e := filepath.Glob(filepath.Join(dir, "2026-11-16-"+pattern, "finalc.json"))
		require.NoError(t, e)
		require.Len(t, paths, 1)
		root := filepath.Dir(paths[0])
		if filepath.Base(root) == "verified" {
			root = filepath.Dir(root)
		}
		sums, e := os.ReadFile(filepath.Join(root, "SHA256SUMS"))
		require.NoError(t, e)
		read := func(file string) []byte {
			data, e := os.ReadFile(file)
			require.NoError(t, e)
			rel, e := filepath.Rel(root, file)
			require.NoError(t, e)
			require.Contains(t, string(sums), digest(data)+"  "+rel)
			return data
		}
		var pins map[string]struct{ S string }
		require.NoError(t, json.Unmarshal(read(filepath.Join(root, "pins.json")), &pins))
		var rows []struct {
			Review struct{ B []byte } `json:"pdf_review"`
			SHA    struct{ S string } `json:"sha256"`
		}
		require.NoError(t, json.Unmarshal(read(paths[0]), &rows))
		for _, row := range rows {
			if row.Review.B == nil {
				continue
			}
			require.Equal(t, row.SHA.S, digest(row.Review.B))
			var a pdfSession
			require.NoError(t, json.Unmarshal(row.Review.B, &a))
			id := ""
			for url, pin := range pins {
				if pin.S == a.PDFSHA256 {
					id = filepath.Base(url)
				}
			}
			require.NotEmpty(t, id)
			raw, e := shared.GeminiJSONText(a.Calls[0].Response)
			require.NoError(t, e)
			var d factDraft
			latest := pattern == "s59-*" || pattern == "s61-*"
			if latest || strings.HasPrefix(pattern, "s58") || strings.HasPrefix(pattern, "s54") {
				require.True(t, shared.UniqueJSONKeys(raw))
				require.NoError(t, decodePDFReview(raw, &d))
			} else {
				g, e := parseGeminiResponse(raw)
				require.NoError(t, e)
				d = fromArchive(t, *g)
				b, e := json.Marshal(d)
				require.NoError(t, e)
				raw = string(b)
			}
			total++
			require.NotEmpty(t, d.Facts)
			path := filepath.Join(os.Getenv("WDC_OFFLINE_PDF"), id)
			if os.Getenv("WDC_OFFLINE_PDF") == "" {
				continue
			}
			pdf, e := os.ReadFile(path)
			if os.IsNotExist(e) {
				continue
			}
			require.NoError(t, e)
			require.Equal(t, a.PDFSHA256, digest(pdf))
			checked++
			originals[a.PDFSHA256] = true
			s := pdfSession{document: true}
			require.NoError(t, s.indexDocument(t.Context(), pdf))
			require.NoError(t, externalPDFPrivacy(s.inventory))
			if latest || strings.HasPrefix(pattern, "s54") || strings.HasPrefix(pattern, "s58") {
				if t.Run("converted/"+id, func(t *testing.T) { replayUnkeyed(t, s, pdf, raw) }) {
					converted++
				}
			}
			if latest {
				if t.Run(id, func(t *testing.T) { replayDecisionPilot(t, s, a, pdf) }) {
					latestReady++
				}
				continue
			}
			for _, receipt := range a.Sol {
				var rep archiveReport
				require.NoError(t, decodePDFReview(receipt.Text, &rep))
				require.NotEmpty(t, rep.Findings)
				// Even granting the report exactly the IDs/pages it expected, the
				// objections must block it (not just a missing ID in today's draft).
				var indexed []shared.SourceFact
				for _, c := range rep.Coverage {
					indexed = append(indexed, shared.SourceFact{ID: c.FactID, Evidence: shared.PDFPassage{Page: c.Page}})
				}
				require.ErrorIs(t, acceptFactCheck(rep.factCheckResult, indexed), errFactCheckRejected)
				// Exercise the new veto using the actual objections and coverage.
				// Grant every page to ensure a missing page cannot explain the refusal.
				repacked := documentReport{Verdict: "FAIL", Coverage: rep.Coverage, Findings: replayObjections(rep)}
				for i := range s.inventory {
					repacked.Pages = append(repacked.Pages, i+1)
				}
				_, refusal := repacked.check(indexed, len(s.inventory))
				require.ErrorIs(t, refusal, errFactCheckReview)
				// A contradictory PASS must not erase a real objection.
				repacked.Verdict = "PASS"
				repair, refusal := repacked.check(indexed, len(s.inventory))
				require.Error(t, refusal)
				require.False(t, repair)
				negative++
			}

			if strings.HasPrefix(pattern, "s54") || strings.HasPrefix(pattern, "s58") {
				d.removeTallies()
				for _, receipt := range a.Sol {
					var rep archiveReport
					require.NoError(t, decodePDFReview(receipt.Text, &rep))
					fixes := replayObjections(rep)
					_, err := d.revise(s.inventory, fixes)
					require.Error(t, err, "a partial batch must never proceed")
					// Counterfactual unit checks only. The report itself remains a refusal.
					if strings.HasPrefix(pattern, "s58") {
						// Counterfactual only. The obsolete column error has no proposal.
						require.Len(t, fixes, 4)
						require.Nil(t, fixes[3].Proposal)
						candidate, e := d.revise(s.inventory, fixes[:3])
						require.NoError(t, e)
						view, e := candidate.project(s.inventory)
						require.NoError(t, e)
						require.NoError(t, checkVoteInventory(s.inventory, view))
						require.Zero(t, view.BudgetImpact)
						require.Contains(t, strings.Join(view.KeyPoints, " "), "reverser")
						require.NotContains(t, view.Summary, "forfait")
						require.False(t, view.SourceFacts.Reviewed())
						// A corrected candidate must reach a fresh review with the same PDF.
						wire, e := json.Marshal(candidate)
						require.NoError(t, e)
						view, e = s.prepare(t.Context(), factCheckResponse(string(wire)), pdf)
						require.NoError(t, e)
						called := false
						e = s.verifyWith(t.Context(), nil, pdf, view, solModel, func(_ context.Context, q documentRequest) (documentReply, error) {
							called = true
							require.Contains(t, q.Prompt, "reverser")
							require.NotContains(t, q.Prompt, "forfait global")
							require.NotContains(t, q.Prompt, "/ VOIX")
							return documentReply{}, errFactCheckIncomplete
						})
						require.True(t, called)
						require.Error(t, e)
						require.False(t, view.SourceFacts.Reviewed())
						continue
					}
					var supported []objection
					missingMoney, unlocated, review, unsupported := 0, 0, 0, 0
					for i, f := range rep.Findings {
						if f.Resolution == "REVIEW" {
							review++
						}
						if f.Kind == "UNSUPPORTED" {
							unsupported++
						}
						if f.Kind != "OMISSION" || f.Proposal == nil {
							continue
						}
						next, err := d.revise(s.inventory, []objection{fixes[i]})
						if err != nil {
							if f.Proposal.Kind == "FINANCE" && f.Proposal.Money == nil {
								missingMoney++
							}
							if !anchoredIn(s.inventory, f.Proposal.Evidence) {
								unlocated++
							}
						} else {
							supported = append(supported, fixes[i])
							require.True(t, anchoredIn(s.inventory, f.Proposal.Evidence))
							require.Len(t, next.Facts, len(d.Facts)+1)
						}
					}
					t.Logf("%.3s standalone supported proposals %d", id, len(supported))
					switch id[:3] {
					case "D04":
						require.Equal(t, []int{14, 0, 1, 4}, []int{len(supported), missingMoney, unlocated, review})
						// Prove the old limit was independently restrictive. The
						// filtered batch is only a counterfactual, never staged.
						next, err := d.revise(s.inventory, supported)
						require.NoError(t, err)
						projected, err := next.project(s.inventory)
						require.NoError(t, err)
						require.False(t, projected.SourceFacts.Reviewed())
					case "D11":
						require.Equal(t, []int{2, 4}, []int{len(supported), unsupported})
					default:
						require.NotEmpty(t, supported)
					}
				}
			}
			r, e := s.prepare(t.Context(), factCheckResponse(raw), pdf)
			reached := false
			if e == nil {
				e = s.verifyWith(t.Context(), nil, pdf, r, solModel, func(_ context.Context, q documentRequest) (documentReply, error) {
					t.Logf("SIZE %s %.3s %d %d", pattern, id, len(canonicalPrompt), len(q.Prompt))
					reached = true
					ready++
					_, err := strictShape(q.Schema)
					require.NoError(t, err)
					return documentReply{}, fmt.Errorf("offline stop")
				})
				require.False(t, r.SourceFacts.Reviewed())
			}
			require.Error(t, e)
			if strings.HasPrefix(pattern, "s58") {
				require.True(t, reached)
				for _, f := range r.CriticalFacts {
					if f.Vote != nil {
						require.Empty(t, f.Evidence.Cell)
						for _, row := range f.Vote.Rows {
							require.Empty(t, row.Cell)
							require.True(t, anchoredIn(s.inventory, row))
						}
					}
				}
				if strings.HasPrefix(id, "D08") {
					require.Equal(t, 38, *r.Vote.Pour)
					require.Nil(t, r.Vote.Abstention)
					require.Contains(t, r.Summary, "5 ans")
				}
			}
			t.Logf("%s %.3s ready=%t %v", pattern, id, reached, e)
			if strings.HasPrefix(pattern, "s54") {
				require.True(t, reached)
				canonicalReady++
				// Test-only hypothetical pass on *unapproved* historical content.
				// This exercises serialization and rendering, never real eligibility.
				sim := *r
				reply, err := json.Marshal(simulatedReport(r, len(s.inventory)))
				require.NoError(t, err)
				require.NoError(t, s.verifyWith(t.Context(), nil, pdf, &sim, "simulation", func(_ context.Context, q documentRequest) (documentReply, error) {
					return documentReply{Model: q.Model, Revision: q.Revision, Complete: true, JSON: string(reply)}, nil
				}))
				sim.FactCheckedAt = "2026-11-16T00:00:00Z"
				db := &mockDDB{}
				h := WorkerHandler{ddb: db}
				require.NoError(t, h.handleRecord(t.Context(), SQSPayload{CouncilID: "offline", PDFURL: "https://example.invalid/" + id}, &sim, "simulation"))
				item, err := attributevalue.MarshalMapJSON(db.putItemInput.Item)
				require.NoError(t, err)
				require.NoError(t, os.WriteFile(filepath.Join(simulation, id+".sim"), item, 0600))
				require.False(t, r.SourceFacts.Reviewed())
				view := shared.DeliberationView{ID: id}
				view.AnalysisData.Impacts = r.AnalysisData.Impacts
				views = append(views, view)
				if strings.HasPrefix(id, "D09") {
					require.Zero(t, r.BudgetImpact)
					for _, cents := range []int64{-110255042, 23336406} {
						require.True(t, slices.ContainsFunc(r.CriticalFacts, func(f shared.SourceFact) bool { return f.Money != nil && *f.Money.Cents == cents }))
					}
					found := false
					for _, f := range r.CriticalFacts {
						if f.ID == "section_transfer" {
							found = true
							require.Equal(t, int64(41000000), *f.Money.Cents)
							require.True(t, anchoredIn(s.inventory, f.Evidence))
						}
					}
					require.True(t, found)
				}
				if strings.HasPrefix(id, "D11") {
					require.Nil(t, r.Disagreements)
					require.Zero(t, r.BudgetImpact)
					require.Contains(t, r.Summary, "rejet")
				}
			}
		}
	}
	require.Len(t, views, 12)
	runOfflineModules(t, simulation)
	cmd := exec.CommandContext(t.Context(), "node", "--test", "../../scripts/localtest/rendering.test.js")
	cmd.Env = append(os.Environ(), "WDC_SIMULATION_DIR="+simulation)
	output, e := cmd.CombinedOutput()
	require.NoError(t, e, string(output))
	// The original responses contain no civic impact facts. They still
	// raise a warning. This statistic grants no documentary approval.
	issues := shared.ValidateStatistical(shared.CouncilView{TotalPdfs: 12, ProcessedPdfs: 12}, views, shared.Baseline{}, shared.DefaultQcConfig())
	require.True(t, slices.ContainsFunc(issues, func(v shared.Violation) bool {
		return v.Rule == "S2_NEANT_CEILING" && v.Severity == shared.SeverityWarn
	}))
	require.Equal(t, 32, total)
	if os.Getenv("WDC_REQUIRE_FULL_CORPUS") == "1" {
		require.Len(t, originals, 12)
		require.Equal(t, 15, negative)
		require.Equal(t, total, checked)
		require.Equal(t, 12, canonicalReady)
		require.Equal(t, 27, ready)
		require.Equal(t, 4, latestReady)
		require.Equal(t, 18, converted)
	}
	t.Logf("%d extracts, %d legacy refusals, %d PDF matches, %d ready including %d from §60/63", total, negative, checked, ready+latestReady, latestReady)
}

// Separate from the exact replay. Convert only transport fields of the
// archived flat responses. Never keep a verdict across this conversion.
func replayUnkeyed(t *testing.T, s pdfSession, pdf []byte, raw string) {
	var wire struct {
		Topic     string                       `json:"topic_tag"`
		Principal *principalLink               `json:"principal,omitempty"`
		Facts     []map[string]json.RawMessage `json:"critical_facts"`
	}
	require.NoError(t, json.Unmarshal([]byte(raw), &wire))
	for _, f := range wire.Facts {
		var id string
		require.NoError(t, json.Unmarshal(f["id"], &id))
		if wire.Principal != nil && wire.Principal.ID == id {
			f["direction"], _ = json.Marshal(wire.Principal.Direction)
		}
		if _, found := f["financial_fact_id"]; found {
			require.NotNil(t, f["money"])
			delete(f, "financial_fact_id")
		}
		delete(f, "id")
		delete(f, "audience") // the projection already recomputes this field
	}
	wire.Principal = nil
	b, e := json.Marshal(wire)
	require.NoError(t, e)
	result, e := s.prepare(t.Context(), factCheckResponse(string(b)), pdf)
	require.NoError(t, e)
	e = s.verifyWith(t.Context(), nil, pdf, result, solModel, func(_ context.Context, q documentRequest) (documentReply, error) {
		return documentReply{}, fmt.Errorf("offline stop")
	})
	require.ErrorContains(t, e, "offline stop")
	require.False(t, result.SourceFacts.Reviewed())
}

// Rebuild the corrected payload, but never bind a past PASS to a new request.
func replayDecisionPilot(t *testing.T, s, archived pdfSession, pdf []byte) {
	if len(archived.Sol) != 0 {
		require.Len(t, archived.Sol, 2)
		s.Sol, s.RevisionOf, s.Corrected = archived.Sol, archived.RevisionOf, archived.Corrected
		require.NotEmpty(t, s.Corrected)
	}
	r, err := s.prepare(t.Context(), archived.Calls[0].Response, pdf)
	require.NoError(t, err)
	for _, f := range r.CriticalFacts {
		if f.Kind == "DECISION" && f.Status == "AUTORISE" {
			require.True(t, anchoredIn(s.inventory, f.Evidence))
			require.Contains(t, r.Summary, f.Label)
		}
		if f.Money != nil {
			require.Contains(t, r.Summary, f.Text())
			require.Empty(t, f.FinancialFactID)
			require.True(t, anchoredIn(s.inventory, f.Evidence))
			require.True(t, proposedMoney(f))
		}
	}
	var reached bool
	err = s.verifyWith(t.Context(), nil, pdf, r, solModel, func(_ context.Context, q documentRequest) (documentReply, error) {
		reached = true
		if len(archived.Sol) > 0 {
			var last documentReport
			require.NoError(t, decodePDFReview(archived.Sol[1].Text, &last))
			_, e := last.check(r.CriticalFacts, len(s.inventory))
			require.NoError(t, e)
			require.NotEqual(t, archived.Sol[1].Revision, q.Revision)
		}
		return documentReply{}, fmt.Errorf("offline stop")
	})
	require.ErrorContains(t, err, "offline stop")
	require.True(t, reached)
	require.False(t, r.SourceFacts.Reviewed())
}

func TestCanonicalCitizenEvidence(t *testing.T) {
	const noChange = "Le tarif des familles reste inchangé"
	pages := []sourcePage{{text: "Projet communal. " + noChange + ". VOTANTS : 10 VOIX Pour 10 ADOPTÉE À L'UNANIMITÉ", vote: &sourceVote{10, map[string]int{"Pour": 10}}}}
	d := factDraft{Topic: "Administration", Facts: []shared.SourceFact{
		{ID: "subject", Kind: "DECISION", Audience: "BRIEF", Label: "Projet communal", Evidence: shared.PDFPassage{Page: 1, Excerpt: "Projet communal."}},
		{ID: "scope", Kind: "IMPACT", Audience: "SITE", Label: noChange, Status: "CONSTATE", Evidence: shared.PDFPassage{Page: 1, Excerpt: noChange}},
	}}
	r, err := d.project(pages)
	require.NoError(t, err)
	require.Equal(t, noChange+".", *r.AnalysisData.Impacts)
	require.False(t, r.SourceFacts.Reviewed())
	d.Facts[1].Status = "INCERTAIN"
	_, err = d.project(pages)
	require.Error(t, err)
	d.Facts[1].Status = "CONSTATE"
	d.Facts[1].Evidence.Excerpt = "Aucun changement pour tous les habitants"
	_, err = d.project(pages)
	require.Error(t, err)
}

func TestCanonicalOutcome(t *testing.T) {
	schema := draftSchema()
	require.Len(t, schema.Properties, 2)
	shape := documentSchema([]shared.SourceFact{{ID: "f1"}})
	item := schema.Properties["critical_facts"].Items
	require.Equal(t, []string{"label", "evidence"}, item.Required)
	require.Contains(t, item.Properties, "clauses")
	require.Contains(t, item.Properties, "components")
	require.NotContains(t, item.Properties, "vote")
	require.NotContains(t, item.Properties, "audience")
	_, err := strictShape(shape)
	require.NoError(t, err)
	require.NotNil(t, shape.Properties["findings"].Items.Properties["proposal"])

	pages := []sourcePage{{text: "Vote sur le projet. VOTANTS : 10 VOIX Pour 10 Contre 0 ADOPTÉE À L'UNANIMITÉ", vote: &sourceVote{10, map[string]int{"Pour": 10, "Contre": 0}}}}
	d := factDraft{Topic: "Administration", Facts: []shared.SourceFact{{ID: "subject", Kind: "DECISION", Audience: "BRIEF", Label: "Projet communal", Evidence: shared.PDFPassage{Page: 1, Excerpt: "Vote sur le projet."}}}}
	r, err := d.project(pages)
	require.NoError(t, err)
	require.NoError(t, checkVoteInventory(pages, r))
	require.Equal(t, 0, *r.Vote.Contre)
	require.Nil(t, r.Vote.Abstention)
	require.Equal(t, "Vote du conseil : 10 pour, 0 contre", r.CriticalFacts[1].Text())
	require.Equal(t, "ADOPTE", r.CriticalFacts[0].Status)
	v := r.CriticalFacts[1]
	require.Equal(t, "VOTANTS : 10 VOIX", v.Evidence.Excerpt)
	require.Equal(t, "ADOPTÉE À L'UNANIMITÉ", v.Vote.Result.Excerpt)
	require.Empty(t, v.Vote.Result.Cell)
	require.Len(t, v.Vote.Rows, 2)
	require.Equal(t, "Contre 0", v.Vote.Rows[1].Excerpt)
	require.Equal(t, "Néant", *r.AnalysisData.Impacts)
	r.Vote.Contre = new(1)
	require.Error(t, checkVoteInventory(pages, r))

	rejected := []sourcePage{pages[0], {text: "VOTANTS : 10 VOIX Pour 2 Contre 8 LA MOTION EST REJETÉE", vote: &sourceVote{10, map[string]int{"Pour": 2, "Contre": 8}}}}
	_, err = d.project(rejected)
	require.Error(t, err)
	rejected[0] = sourcePage{text: "Vote sur le projet."}
	r, err = d.project(rejected)
	require.NoError(t, err)
	require.NoError(t, checkVoteInventory(rejected, r))
	require.Contains(t, r.Summary, "rejetée")
	require.Zero(t, r.BudgetImpact)
	d.Facts[0].Status = "ADOPTE"
	_, err = d.project(rejected)
	require.Error(t, err)
	d.Facts[0].Status = "INCERTAIN"
	_, err = d.project(rejected)
	require.Error(t, err)
}

func TestCanonicalCorrections(t *testing.T) {
	pages := []sourcePage{{text: "La ville prévoit une aide. Sous réserve d'accord. VOTANTS : 10 VOIX Pour 10 ADOPTÉE À L'UNANIMITÉ", vote: &sourceVote{10, map[string]int{"Pour": 10}}}}
	subject := shared.SourceFact{Kind: "DECISION", ID: "subject", Audience: "BRIEF", Label: "La ville a payé une aide", Evidence: shared.PDFPassage{Page: 1, Excerpt: "La ville prévoit une aide."}}
	d := factDraft{Topic: "Administration", Facts: []shared.SourceFact{subject}}
	correct := subject
	correct.Label = "La ville prévoit une aide"
	condition := shared.SourceFact{ID: "condition", Kind: "CONDITION", Audience: "BRIEF", Label: "Sous réserve d'accord", Status: "CONDITIONNEL", Evidence: shared.PDFPassage{Page: 1, Excerpt: "Sous réserve d'accord."}}
	fixes := []objection{{"ERROR", "Stade incorrect", &correct}, {"OMISSION", "Accord nécessaire", &condition}}
	next, err := d.revise(pages, fixes)
	require.NoError(t, err)
	require.Equal(t, subject, d.Facts[0])
	r, err := next.project(pages)
	require.NoError(t, err)
	require.Nil(t, r.SourceFacts)
	require.Contains(t, r.Summary, condition.Label)
	require.NotContains(t, r.Summary, "payé")
	// Even a completely positive old coverage misses the new condition.
	stale := factCheckResult{Coverage: []factCoverage{{subject.ID, "CONFIRMED", 1}, {"printed_vote", "CONFIRMED", 1}}}
	require.Error(t, acceptFactCheck(stale, r.CriticalFacts))
	_, err = next.revise(pages, fixes)
	require.Error(t, err)
	_, err = d.revise(pages, append(fixes, fixes[0]))
	require.Error(t, err)
	var large []objection
	for i := range maxCanonicalCorrections + 1 {
		proposal := condition
		proposal.ID = fmt.Sprintf("condition_%d", i)
		proposal.Label = fmt.Sprintf("Réserve contractuelle %d", i)
		finding := fixes[1]
		finding.Proposal = &proposal
		large = append(large, finding)
	}
	_, err = d.revise(pages, large[:maxCanonicalCorrections])
	require.NoError(t, err)
	_, err = d.revise(pages, large)
	require.Error(t, err)
	// Full Worker gate with synthetic data only. Even a clean report for
	// the old candidate cannot seal the corrected draft.
	pdf := syntheticTextPDF(pages[0].text)
	s := pdfSession{document: true, PDFSHA256: digest(pdf), inventory: pages}
	wire, e := json.Marshal(next)
	require.NoError(t, e)
	candidate, e := s.prepare(t.Context(), factCheckResponse(string(wire)), pdf)
	require.NoError(t, e)
	var revision string
	review := func(stale bool) error {
		return s.verifyWith(t.Context(), nil, pdf, candidate, solModel, func(_ context.Context, q documentRequest) (documentReply, error) {
			revision = q.Revision
			raw, e := json.Marshal(simulatedReport(candidate, 1))
			require.NoError(t, e)
			if stale {
				q.Revision = "prior"
			}
			return documentReply{Model: q.Model, Revision: q.Revision, Complete: true, JSON: string(raw)}, nil
		})
	}
	require.ErrorIs(t, review(true), errFactCheckIncomplete)
	require.NotEmpty(t, revision)
	require.False(t, candidate.SourceFacts.Reviewed())
	require.NoError(t, review(false))
	require.True(t, candidate.SourceFacts.Reviewed())
	condition.Evidence.Excerpt = "Passage inventé"
	_, err = d.revise(pages, fixes)
	require.Error(t, err)
}

func TestCanonicalAmountSign(t *testing.T) {
	f := shared.SourceFact{Evidence: shared.PDFPassage{Page: 1, Cell: "variation", Excerpt: "Solde −12 300,45"}, Money: &shared.SourceMoney{Cents: new(int64(-1230045))}}
	require.True(t, proposedMoney(f))
	*f.Money.Cents = 1230045
	require.False(t, proposedMoney(f))
}

func TestAmountEvidenceRecovery(t *testing.T) {
	page := "Ajustement Projet Alpha 1,000.00 € - 200,000 € 500 €"
	f := shared.SourceFact{ID: "value", Kind: "FINANCE", Label: "Variation", FinancialFactID: "missing",
		Evidence: shared.PDFPassage{Page: 1, Cell: "Ajustement", Excerpt: "Projet Alpha ... - 200,000 € 500 €"},
		Money:    &shared.SourceMoney{Role: "MONTANT", Category: "CP", Cents: new(int64(-20000000))}}
	recoverFact := func(text string, candidate shared.SourceFact) shared.SourceFact {
		d := factDraft{Facts: []shared.SourceFact{candidate, {ID: "existing"}}}
		d.recoverAmountEvidence([]sourcePage{{text: text}})
		return d.Facts[0]
	}
	fixed := recoverFact(page, f)
	require.Empty(t, fixed.FinancialFactID)
	require.Equal(t, "Projet Alpha 1,000.00 € - 200,000 € 500 €", fixed.Evidence.Excerpt)
	require.Equal(t, fixed, recoverFact(page, fixed))
	for _, text := range []string{
		page + " Projet Alpha", page + " - 200,000 € 500 €",
		strings.Replace(page, "1,000.00", "Projet Beta 1,000.00", 1),
		strings.TrimPrefix(page, "Ajustement "), strings.Replace(page, "- 200", "+ 200", 1),
	} {
		require.Equal(t, f, recoverFact(text, f))
	}
	candidate := f
	candidate.FinancialFactID = "existing"
	require.Equal(t, candidate, recoverFact(page, candidate))
	for _, id := range []string{"", f.ID} {
		candidate.FinancialFactID = id
		require.Equal(t, fixed, recoverFact(page, candidate))
	}
	clause := f
	clause.Kind, clause.Money = "CONDITION", nil
	require.Equal(t, clause, recoverFact(page, clause))
	for _, n := range []int64{20000000, 100000} {
		f.Money.Cents = new(n)
		require.Equal(t, f, recoverFact(page, f))
	}
	f.Evidence.Excerpt = "200,000 €"
	f.Money.Cents = new(int64(20000000))
	require.Equal(t, f, recoverFact(page, f))
}

func TestCanonicalGuardrails(t *testing.T) {
	pages := []sourcePage{{text: "Séance du 16 novembre 2026. Tarif 2,07 €. VOTANTS : 10 VOIX Pour 8 Abstentions 2 ADOPTÉE À LA MAJORITÉ", vote: &sourceVote{10, map[string]int{"Pour": 8, "Abstentions": 2}}}}
	subject := shared.SourceFact{ID: "subject", Kind: "DECISION", Audience: "BRIEF", Status: "ADOPTE", Label: "Approbation du tarif", Evidence: shared.PDFPassage{Page: 1, Excerpt: "Tarif 2,07 €"}}
	date := shared.SourceFact{ID: "day", Kind: "DATE", Audience: "SITE", Label: "Séance du 16 novembre 2026", Evidence: shared.PDFPassage{Page: 1, Excerpt: "Séance du 16 novembre 2026"}}
	price := shared.SourceFact{ID: "price", Kind: "FINANCE", Audience: "ARTICLE", Label: "Prix", Evidence: subject.Evidence, Money: &shared.SourceMoney{Role: "TARIF", Category: "TARIF", Cents: new(int64(207)), Basis: "par unité"}}
	d := factDraft{Topic: "Administration", Facts: []shared.SourceFact{subject, date, price}}
	r, e := d.project(pages)
	require.NoError(t, e)
	require.Equal(t, "CONSTATE", r.CriticalFacts[1].Status)
	require.Equal(t, "CONSTATE", r.CriticalFacts[2].Status)
	require.Nil(t, r.Vote.Contre)
	require.Equal(t, 2, *r.Vote.Abstention)
	price.Money.Cents = new(int64(208))
	_, e = d.project(pages)
	require.Error(t, e)
	price.Money.Cents = new(int64(207))
	d.Facts[1].Label = "Séance du 17 novembre 2026"
	_, e = d.project(pages)
	require.Error(t, e)
	d.Facts[1] = date
	opinion := shared.SourceFact{ID: "stance", Kind: "DISAGREEMENT", Audience: "ARTICLE", Status: "CONSTATE", Label: "La majorité municipale soutient le projet", Evidence: shared.PDFPassage{Page: 1, Excerpt: "Abstentions 2"}}
	d.Facts = append(d.Facts, opinion)
	d.removeTallies()
	require.Len(t, d.Facts, 3)
	opinion.Evidence.Excerpt = "ADOPTÉE À LA MAJORITÉ"
	d.Facts = append(d.Facts, opinion)
	_, e = d.project(pages)
	require.Error(t, e)
}

func TestTransferRequiresUnambiguousRow(t *testing.T) {
	d := factDraft{Facts: []shared.SourceFact{{Money: &shared.SourceMoney{Role: "TOTAL", Category: "INVESTISSEMENT"}}, {Money: &shared.SourceMoney{Role: "TOTAL", Category: "FONCTIONNEMENT"}}}}
	p := sourcePage{text: "Libellé chapitre Total 023 Virement à la section d'investissement 12 321,09 042 Autres opérations"}
	require.Error(t, d.recoverTransfer([]sourcePage{p, p}))
	require.Len(t, d.Facts, 2)
	require.NoError(t, d.recoverTransfer([]sourcePage{p}))
	require.Len(t, d.Facts, 3)
	require.Equal(t, int64(1232109), *d.Facts[2].Money.Cents)
	require.NoError(t, d.recoverTransfer([]sourcePage{p}))
	require.Len(t, d.Facts, 3)
	*d.Facts[2].Money.Cents *= -1
	require.Error(t, d.recoverTransfer([]sourcePage{p}))
}

// Both transports use the same factual fields. Exercise their combinations against
// the cross-field checks in the actual projection for both dispositions.
func TestDraftFieldMatrix(t *testing.T) {
	form := draftSchema().Properties["critical_facts"].Items
	data, err := json.Marshal(draftSchema())
	require.NoError(t, err)
	reviewFacts := []shared.SourceFact{{ID: "f1"}, {ID: "f2", Money: &shared.SourceMoney{Role: "COMPOSANTE"}}}
	strict, err := strictShape(documentSchema(reviewFacts))
	require.NoError(t, err)
	schema, err := json.Marshal(strict)
	require.NoError(t, err)
	t.Logf("Gemini %d bytes, Sol %d bytes", len(data), len(schema))
	fields := strict["properties"].(map[string]any)
	findings := fields["findings"].(map[string]any)["items"].(map[string]any)
	proposal := findings["properties"].(map[string]any)["proposal"].(map[string]any)
	for _, key := range []string{"id", "financial_fact_id", "total_of", "fact_id", "principal"} {
		require.NotContains(t, string(data), `"`+key+`"`)
		if strings.Contains(key, "_") {
			require.NotContains(t, canonicalPrompt, key)
		}
	}
	repair := draftFactSchema()
	for _, field := range []string{"label", "evidence", "kind", "status", "comparison"} {
		require.Equal(t, form.Properties[field], repair.Properties[field])
	}
	repair.Properties["id"] = schemaEnum([]string{"f1", "f2"})
	repair.Properties["financial_fact_id"] = schemaEnum([]string{"f2"})
	repair.Properties["money"].Properties["total_of"].Items = schemaEnum([]string{"f2"})
	closed, e := strictShape(repair)
	require.NoError(t, e)
	closed["type"] = []string{"object", "null"}
	require.Equal(t, closed, proposal)
	require.NotContains(t, string(schema), "anyOf")
	require.NotContains(t, string(data), "anyOf")
	require.Equal(t, sourceFactStatuses, form.Properties["status"].Enum)
	require.NotContains(t, form.Properties["kind"].Enum, "VOTE")
	require.Equal(t, sourceMoneyRoles, form.Properties["money"].Properties["role"].Enum)
	require.Equal(t, sourceMoneyCategories, form.Properties["money"].Properties["category"].Enum)
	quote := "Le conseil autorise le projet pour 2 €"
	page := sourcePage{text: quote + " VOTANTS : 10 VOIX Pour 10 ADOPTÉE À L'UNANIMITÉ", vote: &sourceVote{10, map[string]int{"Pour": 10}}}
	rejected := sourcePage{text: quote + " VOTANTS : 10 VOIX Pour 2 Contre 8 LA MOTION EST REJETÉE", vote: &sourceVote{10, map[string]int{"Pour": 2, "Contre": 8}}}
	subject := shared.SourceFact{ID: "subject", Kind: "DECISION", Label: quote, Evidence: shared.PDFPassage{Page: 1, Excerpt: quote, Cell: "Projet"}}
	amount := subject
	amount.ID, amount.Kind = "amount", "FINANCE"
	amount.Money = &shared.SourceMoney{Role: "MONTANT", Category: "DEPENSE", Cents: new(int64(200))}
	f := subject
	f.ID = "candidate"
	count := 0
	check := func(f shared.SourceFact, extra shared.SourceFact, want bool) {
		t.Helper()
		count++
		if want {
			require.Contains(t, form.Properties["kind"].Enum, f.Kind)
		}
		for _, rejectedVote := range []bool{false, true} {
			p := page
			if rejectedVote {
				p = rejected
			}
			d := factDraft{Facts: []shared.SourceFact{subject, extra, f}}
			_, e := d.project([]sourcePage{p})
			admissible := want && (f.Status != "INCERTAIN" || f.Kind == "DISCREPANCY")
			if f.Kind == "DECISION" && f.Status != "" && (f.Status == "PROPOSE") != rejectedVote {
				admissible = false
			}
			if f.Money != nil && rejectedVote && f.Status != "" && f.Status != "PROPOSE" {
				admissible = false
			}
			if (e == nil) != admissible {
				t.Fatalf("rejected=%v expected=%v %s %s link=%s comparison=%v money=%+v: %v", rejectedVote, admissible, f.Kind, f.Status, f.FinancialFactID, f.Comparison != nil, f.Money, e)
			}
		}
	}
	for _, stage := range append([]string{""}, sourceFactStatuses...) {
		f.Status = stage
		for _, kind := range sourceFactKinds {
			f.Kind = kind
			for mask := range 8 {
				f.Money, f.Comparison, f.FinancialFactID = nil, nil, ""
				if mask&1 != 0 {
					f.Money = amount.Money
				}
				if mask&2 != 0 {
					f.Comparison = &shared.SourceComparison{Before: new(int64(100)), After: new(int64(200)), Printed: new(int64(50))}
				}
				if mask&4 != 0 {
					f.FinancialFactID = amount.ID
				}
				want := mask == 0
				switch kind {
				case "VOTE":
					want = false
				case "DECISION":
					want = mask == 0 && slices.Contains([]string{"", "ADOPTE", "AUTORISE", "PROPOSE", "INCERTAIN"}, stage)
				case "DISCREPANCY":
					want = mask == 2 || mask == 0 && stage == "INCERTAIN"
				case "CONDITION", "EXECUTION":
					want = mask == 0 || mask == 4
				case "FINANCE":
					want = mask == 1
				}
				check(f, amount, want)
			}
		}
		f.Kind, f.FinancialFactID, f.Comparison = "FINANCE", "", nil
		for _, category := range sourceMoneyCategories {
			for _, role := range sourceMoneyRoles {
				for _, basis := range []string{"", "par unité"} {
					for _, parts := range [][]string{nil, {"amount"}} {
						f.Money = &shared.SourceMoney{Role: role, Category: category, Cents: new(int64(200)), Basis: basis, TotalOf: parts}
						part := amount
						part.Money = &shared.SourceMoney{Role: "COMPOSANTE", Category: category, Cents: new(int64(200)), Basis: basis}
						if parts != nil {
							part.Status = stage
						}
						want := (role != "TARIF" || basis != "") && (parts == nil || role == "TOTAL")
						if (category == "AP" || category == "CP") && (stage == "PAYE" || stage == "RECU" || stage == "REALISE") || role == "PLAFOND" && (stage == "PAYE" || stage == "RECU") {
							want = false
						}
						check(f, part, want)
					}
				}
			}
		}
	}
	t.Logf("%d combinations, adopted and rejected", count)
}

func TestProposalAmountBoundaries(t *testing.T) {
	f := shared.SourceFact{Evidence: shared.PDFPassage{Page: 1, Excerpt: "200 euros"}, Money: &shared.SourceMoney{Cents: new(int64(20000))}}
	for _, prefix := range []string{"− ", "-", "1 ", "1", "12,"} {
		require.False(t, supportedProposal([]sourcePage{{text: prefix + f.Evidence.Excerpt}}, f), prefix)
	}
	require.True(t, supportedProposal([]sourcePage{{text: "Cotisation 200 euros"}}, f))
	f.Money = nil
	f.Evidence.Excerpt = "Projet 7,179,457.12 - 200,000 € 6,479,457.12 €"
	f.Comparison = &shared.SourceComparison{Before: new(int64(717945712)), After: new(int64(647945712)), Printed: new(int64(-20000000))}
	pages := []sourcePage{{text: f.Evidence.Excerpt}}
	require.True(t, supportedProposal(pages, f))
	for _, wrong := range []int64{20000000, -70000000, 717945712} {
		*f.Comparison.Printed = wrong
		require.False(t, supportedProposal(pages, f))
	}
}

func TestStrictSolOptionalFields(t *testing.T) {
	raw := `{"verdict":"FAIL","pages":[1],"coverage":[{"fact_id":"a","page":1,"status":"ISSUE"}],"findings":[{"kind":"ERROR","reason":"objet","proposal":{"comparison":null,"evidence":{"cell":null,"excerpt":"Objet","page":1},"financial_fact_id":null,"id":"a","kind":null,"label":"Objet","money":null,"status":null}}]}`
	var report documentReport
	require.NoError(t, decodePDFReview(raw, &report))
	require.Equal(t, shared.SourceFact{ID: "a", Label: "Objet", Evidence: shared.PDFPassage{Page: 1, Excerpt: "Objet"}}, *report.Findings[0].Proposal)
}

func TestExtractedGroups(t *testing.T) {
	raw := `{"critical_facts":[
        {"label":"Financement","evidence":{"page":1,"excerpt":"Financement"}},
        {"label":"Aide","direction":"DÉPENSE","money":{"category":"SUBVENTION","role":"TOTAL","cents":300},"status":"ADOPTE","evidence":{"page":1,"excerpt":"Total 3 €"},
          "clauses":[{"label":"Après signature","evidence":{"page":1,"excerpt":"Après signature"}}],
          "components":[
          {"label":"Alpha","evidence":{"page":1,"excerpt":"Alpha 1 €"},"status":"ADOPTE","money":{"role":"COMPOSANTE","category":"SUBVENTION","cents":100}},
          {"label":"Beta","evidence":{"page":1,"excerpt":"Beta 2 €"},"status":"ADOPTE","money":{"role":"COMPOSANTE","category":"SUBVENTION","cents":200}}]},
        {"label":"Autre aide","money":{"category":"SUBVENTION","role":"MONTANT","cents":300},"evidence":{"page":1,"excerpt":"Autre aide 3 €"}}
    ]}`
	s := pdfSession{document: true, inventory: []sourcePage{{text: "Financement Total 3 € Après signature Alpha 1 € Beta 2 € Autre aide 3 € VOTANTS : 10 VOIX Pour 10 ADOPTÉE À L'UNANIMITÉ", vote: &sourceVote{10, map[string]int{"Pour": 10}}}}}
	r, e := s.canonicalResult(raw)
	require.NoError(t, e)
	facts := r.CriticalFacts
	require.Equal(t, facts[1].ID, facts[2].FinancialFactID)
	require.NotEqual(t, facts[5].ID, facts[2].FinancialFactID)
	require.Equal(t, []string{facts[3].ID, facts[4].ID}, facts[1].Money.TotalOf)
	require.EqualValues(t, 3, r.BudgetImpact)
	require.Contains(t, r.Summary, "Après signature")
	for _, change := range [][2]string{
		{`"cents":200`, `"cents":201`},
		{`"role":"TOTAL"`, `"role":"MONTANT"`},
		{`"label":"Beta"`, `"label":"Beta","financial_fact_id":"f2"`},
		{`"label":"Alpha"`, `"label":"Alpha","id":"f2"`},
		{`"label":"Après signature"`, `"label":"Après signature","status":"INCERTAIN"`},
		{`"label":"Autre aide"`, `"label":"Autre aide","direction":"DÉPENSE"`},
		{`"category":"SUBVENTION","cents":100`, `"category":"SUBVENTION","period":"2025","cents":100`},
	} {
		_, e = s.canonicalResult(strings.Replace(raw, change[0], change[1], 1))
		require.Error(t, e, change)
	}
}
