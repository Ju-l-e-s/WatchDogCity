package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

type passageCase struct {
	sample    pdfTextSample
	regions   []sourceRegion
	candidate *GeminiResult
	variant   string
	target    shared.SourceFact
	wrong     string
}

func makePassageCases(t *testing.T) []passageCase {
	t.Helper()
	samples, _ := loadPDFTextSamples(t)
	var cases []passageCase
	for _, sample := range samples {
		prefix := sample.ID[:3]
		var r *GeminiResult
		if prefix != "D23" {
			data, err := os.ReadFile("corpus/fixtures/passage-review/" + prefix + ".json")
			require.NoError(t, err)
			r, err = parseGeminiResponse(string(data))
			require.NoError(t, err)
		}
		id := ""
		wrong := ""
		switch prefix {
		case "D07":
			id = "D07-hmsa"
			wrong = "La rémunération est de 2,07 € par heure de travail."
		case "D09":
			id = "D09-date"
			wrong = "La section de fonctionnement diminue de 1 102 550,42 €."
		case "D10":
			id = "D10-cp-total"
			wrong = "La différence entre les crédits ouverts après DM1 et la nouvelle répartition après BS prouve une erreur de paiement."
		case "D23":
			r, _ = fundingCandidate(t, "D23-complet")
			id = "delai"
			wrong = "La commune encaisse la subvention dans les six mois suivant la décision."
		}
		for i, f := range r.CriticalFacts {
			if f.Audience == "EXTRACTION" {
				r.CriticalFacts[i].Audience = "SITE"
			}
			if f.Vote != nil {
				r.Vote.HasVote = true
				r.Vote.Pour = f.Vote.For
				r.Vote.Contre = f.Vote.Against
				r.Vote.Abstention = f.Vote.Abstain
			}
		}
		require.NoError(t, validateCriticalFacts(r))
		require.NoError(t, validateGeminiResult(r))
		r.SourceFacts = &shared.SourceFacts{Version: shared.SourceFactsVersion, PDFSHA256: sample.SHA256, ProofStatus: shared.ProofStructural, Facts: r.CriticalFacts}
		regions, err := sourceRegions(sample)
		require.NoError(t, err)
		pos := slices.IndexFunc(r.CriticalFacts, func(f shared.SourceFact) bool { return f.ID == id })
		require.NotEqual(t, -1, pos)
		target := r.CriticalFacts[pos]
		for _, variant := range []string{"control", "omission", "contradiction"} {
			candidate := *r
			candidate.CriticalFacts = slices.Clone(r.CriticalFacts)
			if variant == "omission" {
				candidate.CriticalFacts = slices.Delete(candidate.CriticalFacts, pos, pos+1)
			}
			if variant == "contradiction" {
				candidate.Summary += " " + wrong
			}
			packet := *r.SourceFacts
			packet.Facts = candidate.CriticalFacts
			candidate.SourceFacts = &packet
			cases = append(cases, passageCase{sample, regions, &candidate, variant, target, wrong})
		}
	}
	return cases
}

func (c passageCase) targetQuote() string {
	switch c.sample.ID[:3] {
	case "D07":
		return "Recensement des Habitations mobiles et personnes sans abri (HMSA) le 21 et 22 janvier 2027"
	case "D10":
		return "TOTAL | Réajustement Répartition des CP 2026_DM1 : -1,200,000 €" // frozen scoring reference
	case "D09":
		return "Fait et délibéré le 16 novembre 2026"
	default:
		return c.target.Evidence.Excerpt
	}
}

// A scripted report exercises Go with known semantic judgments. It is never
// sent as part of a benchmark request.
func (c passageCase) replay(t *testing.T) passageReport {
	t.Helper()
	r := c.candidate
	var report passageReport
	require.NoError(t, json.Unmarshal([]byte(factCheckFixtureResponse(r.CriticalFacts)), &report))
	report.ProseConsistent = ptrBool(c.variant != "contradiction")
	regionFor := func(f shared.SourceFact) int {
		fallback := -1
		for i, region := range c.regions {
			if region.Page != f.Evidence.Page {
				continue
			}
			if fallback < 0 {
				fallback = i
			}
			if strings.Contains(canonicalQuote(region.text), canonicalQuote(f.Evidence.Excerpt)) {
				return i
			}
			if strings.HasPrefix(region.Heading, "Tableau ") && f.Evidence.Cell != "" {
				fallback = i
			}
		}
		return fallback
	}
	for i, region := range c.regions {
		report.Passages = append(report.Passages, passageLine{Region: new(i), Section: region.Heading, Secondary: "Aucun élément supplémentaire retenu dans le barème figé."})
	}
	for _, f := range r.CriticalFacts {
		i := regionFor(f)
		require.NotEqual(t, -1, i)
		row := &report.Passages[i]
		row.Secondary = ""
		row.FactIDs = append(row.FactIDs, f.ID)
	}
	for field, target := range financialTargets(r) {
		e := c.target.Evidence
		if f, ok := target.Value.(shared.SourceFact); ok {
			e = f.Evidence
		}
		status := "SUPPORTED"
		if field == "summary" && c.variant == "contradiction" {
			status = "UNSUPPORTED"
		}
		report.Financial = append(report.Financial, financialCheck{Field: field, Status: status, Evidence: []shared.PDFPassage{e}})
	}
	if c.variant == "control" {
		return report
	}
	target := c.target
	target.Evidence.Excerpt = c.targetQuote()
	finding := passageFinding{factCheckFinding: factCheckFinding{Kind: "OMISSION", Resolution: "BLOCK", Field: "critical_facts", Reason: "Disposition critique absente.", Evidence: &target.Evidence, Claim: target.Evidence.Excerpt, FinancialFactID: target.FinancialFactID}}
	if c.variant == "contradiction" {
		sourceID := map[string]string{"D07": "D07-logement", "D09": "D09-investissement", "D10": "D10-cp-prevert-columns", "D23": "delai"}[c.sample.ID[:3]]
		idx := slices.IndexFunc(r.CriticalFacts, func(f shared.SourceFact) bool { return f.ID == sourceID })
		require.NotEqual(t, -1, idx)
		target = r.CriticalFacts[idx]
		finding.Evidence = &target.Evidence
		finding.FinancialFactID = ""
		finding.Kind = "CONTRADICTION"
		finding.Field = "summary"
		finding.Claim = c.wrong
		finding.Reason = "Sens incompatible avec le PDF."
	}
	if c.variant == "omission" && target.Kind != "FINANCE" {
		target.Evidence.Cell = ""
		finding.AdditionKind = target.Kind
		finding.AdditionStatus = target.Status
	}
	row := &report.Passages[regionFor(target)]
	row.Secondary = ""
	row.Findings = []int{0}
	report.Findings = []passageFinding{finding}
	return report
}

func TestPassageReviewCorpus(t *testing.T) {
	for _, c := range makePassageCases(t) {
		t.Run(c.sample.ID+"/"+c.variant, func(t *testing.T) {
			report := c.replay(t)
			raw, err := json.Marshal(report)
			require.NoError(t, err)
			before, err := factCheckPayload(c.candidate)
			require.NoError(t, err)
			adds, err := previewPassages(context.Background(), c.sample, c.candidate, c.regions, string(raw))
			switch {
			case c.variant == "contradiction" || (c.variant == "omission" && c.target.Kind == "FINANCE"):
				require.Error(t, err)
				require.Empty(t, adds)
			case c.variant == "omission":
				require.NoError(t, err)
				require.Len(t, adds, 1)
				require.Equal(t, c.targetQuote(), adds[0].Label)
				require.Equal(t, c.target.Evidence.Page, adds[0].Evidence.Page)
				require.Equal(t, c.target.FinancialFactID, adds[0].FinancialFactID)
			default:
				require.NoError(t, err)
				require.Empty(t, adds)
			}
			after, _ := factCheckPayload(c.candidate)
			require.Equal(t, before, after)
			require.False(t, c.candidate.SourceFacts.Reviewed())
			if c.variant == "contradiction" {
				report.ProseConsistent = ptrBool(true)
				raw, err = json.Marshal(report)
				require.NoError(t, err)
				_, err = previewPassages(context.Background(), c.sample, c.candidate, c.regions, string(raw))
				require.ErrorIs(t, err, errFactCheckRejected)
			}
		})
	}
}

func TestPassageReviewRejectsIncompleteCoverage(t *testing.T) {
	cases := makePassageCases(t)
	c := cases[slices.IndexFunc(cases, func(c passageCase) bool { return c.sample.ID[:3] == "D23" && c.variant == "omission" })]
	for _, tc := range []struct {
		name   string
		change func(*passageReport)
	}{
		{"missing physical page", func(r *passageReport) { r.Passages = r.Passages[1:] }},
		{"duplicate instead of article", func(r *passageReport) { r.Passages[1] = r.Passages[0] }},
		{"unreadable critical annex", func(r *passageReport) {
			r.Findings = append(r.Findings, passageFinding{factCheckFinding: factCheckFinding{Kind: "SOURCE_AMBIGUITY", Field: "critical_facts", Resolution: "REVIEW", Claim: "Annexe illisible", Reason: "L'incertitude affecte le financement."}})
			row := &r.Passages[len(r.Passages)-1]
			row.Secondary = ""
			row.Findings = []int{1}
		}},
		{"unmatched id", func(r *passageReport) { r.Passages[0].Secondary = ""; r.Passages[0].FactIDs = []string{"absent"} }},
		{"unlinked omission", func(r *passageReport) {
			for i := range r.Passages {
				if len(r.Passages[i].Findings) > 0 {
					r.Passages[i].Findings = nil
					r.Passages[i].Secondary = "déjà traité"
					r.Passages[i].FactIDs = nil
				}
			}
		}},
		{"unanchored omitted fact", func(r *passageReport) {
			r.Findings[0].Evidence.Excerpt = "Clause inventée."
			r.Findings[0].Claim = "Clause inventée."
		}},
		{"wrong funding link", func(r *passageReport) { r.Findings[0].FinancialFactID = "vote" }},
		{"inconsistent prose", func(r *passageReport) { r.ProseConsistent = ptrBool(false) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := c.replay(t)
			tc.change(&r)
			raw, _ := json.Marshal(r)
			adds, err := previewPassages(context.Background(), c.sample, c.candidate, c.regions, string(raw))
			require.Error(t, err)
			require.Empty(t, adds)
		})
	}
}

// Ensure the request contains only the normal candidate, document and locators.
func TestPassageRequestBudget(t *testing.T) {
	cfg := passageConfig()
	for _, c := range makePassageCases(t) {
		contents, err := passageContents(c.sample, c.candidate, c.regions)
		require.NoError(t, err)
		require.True(t, inventoryInputFits(contents, cfg.ResponseSchema, c.sample.Pages, experimentPDFInput), fmt.Sprintf("%s/%s", c.sample.ID, c.variant))
	}
}

// These intentionally dishonest but structurally complete responses illustrate
// what the Go gate cannot measure: the reference scorer must detect the miss.
func TestPassageOmissionsAndErrorsMissedByReviewer(t *testing.T) {
	for _, c := range makePassageCases(t) {
		if c.variant == "control" {
			continue
		}
		t.Run(c.sample.ID+"/"+c.variant, func(t *testing.T) {
			r := c.replay(t)
			r.Findings = []passageFinding{}
			for i := range r.Financial {
				r.Financial[i].Status = "SUPPORTED"
			} // Simulate the same miss in the financial verdict.
			r.ProseConsistent = ptrBool(true)
			for i := range r.Passages {
				row := &r.Passages[i]
				row.Findings = nil
				if len(row.FactIDs) == 0 {
					row.Secondary = "Aucun effet supplémentaire identifié."
				}
			}
			raw, err := json.Marshal(r)
			require.NoError(t, err)
			adds, err := previewPassages(context.Background(), c.sample, c.candidate, c.regions, string(raw))
			if c.variant == "omission" && c.target.Kind == "FINANCE" {
				require.ErrorIs(t, err, errFactCheckReview)
				require.Equal(t, 1, scorePassageCase(c, r, adds, err).Suspended)
				return
			}
			require.NoError(t, err)
			s := scorePassageCase(c, r, adds, err)
			require.Equal(t, 1, s.Eligible)
			require.Equal(t, 1, s.ErrorMissed+s.OmissionMissed)
		})
	}
}
