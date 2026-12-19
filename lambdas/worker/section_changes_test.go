package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

// Synthetic reconstruction, not an archived response. Only the aggregate,
// row count and two SITE facts (category, status, role, cents) were logged.
// The two rows, labels, year and passages are reconstructed from the decision.
const annualText = "En 2027, l'investissement s'élèvera à 910 277 € et le fonctionnement s'élèvera à 6 293 160 €."
const changeText = "En 2027, l'investissement sera majoré de 5 868 € et le fonctionnement sera majoré de 51 289 €."

func sectionCandidate(page int) *GeminiResult {
	r := validResultFixture()
	r.Title = "Révision des attributions"
	r.Summary = "Le conseil fixe les attributions pour les deux sections."
	r.AnalysisData.Decision = &r.Summary
	r.AnalysisData.Impacts = new("Les deux montants augmentent.")
	r.BudgetImpact, r.BudgetNote = 7203437, "Cumul des deux sections"
	r.BudgetBreakdown = []BudgetBreakdownItem{
		{Label: "Fonctionnement", TopicTag: "Budget", Amount: 6293160},
		{Label: "Investissement", TopicTag: "Budget", Amount: 910277},
	}
	r.CriticalFacts = reviewCandidate().CriticalFacts
	for _, row := range r.BudgetBreakdown {
		r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{ID: strings.ToLower(row.Label), Label: row.Label, Kind: "FINANCE", Status: "PREVU", Audience: "SITE",
			Money:    &shared.SourceMoney{Role: "MONTANT", Category: strings.ToUpper(row.Label), Cents: new(row.Amount * 100), Period: "en 2027"},
			Evidence: shared.PDFPassage{Page: page, Excerpt: annualText}})
	}
	return r
}

// One page with a WinAnsi text stream. Exercise the same reader as production.
func sectionPDF() []byte {
	return syntheticTextPDF("Le conseil approuve la décision. " + changeText + " " + annualText)
}

func syntheticTextPDF(text string) []byte {
	var encoded []byte
	for _, r := range text {
		if r == '€' {
			r = 0x80
		}
		encoded = append(encoded, byte(r))
	}
	var lines []string
	for _, line := range strings.Split(string(encoded), "\n") {
		lines = append(lines, fmt.Sprintf("<%x> Tj T*", line))
	}
	stream := "BT /F1 10 Tf 14 TL 12 174 Td " + strings.Join(lines, " ") + " ET"
	width := "2000"
	if len(lines) > 1 {
		width = "600"
	}
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Count 1 /Kids [3 0 R] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 " + width + " 200] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(stream), stream),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>"}
	pdf := "%PDF-1.4\n"
	xref := "xref\n0 6\n0000000000 65535 f \n"
	for i, o := range objects {
		xref += fmt.Sprintf("%010d 00000 n \n", len(pdf))
		pdf += fmt.Sprintf("%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	return []byte(pdf + xref + fmt.Sprintf("trailer\n<< /Size 6 /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(pdf)))
}

func TestSectionBreakdownThroughQC(t *testing.T) {
	original := sectionCandidate(1)
	pdf := sectionPDF()
	checkSections(t, original, pdf, 1)

	// The same evidence must suffice when there is no legacy amount or breakdown.
	original.BudgetImpact, original.BudgetType, original.BudgetBreakdown = 0, "AUCUN", nil
	checkSections(t, original, pdf, 1)
}

func checkSections(t *testing.T, original *GeminiResult, pdf []byte, changePage int) {
	t.Helper()
	wire, err := json.Marshal(original)
	require.NoError(t, err)
	r, err := validatePDFExtraction(t.Context(), factCheckResponse(string(wire)), pdf)
	require.NoError(t, err)
	require.Zero(t, r.BudgetImpact)
	require.Equal(t, "AUCUN", r.BudgetType)
	require.Equal(t, original.BudgetBreakdown, r.BudgetBreakdown)
	require.Equal(t, original.CriticalFacts, r.CriticalFacts[:3])
	require.Len(t, r.CriticalFacts, 5)
	require.False(t, r.SourceFacts.Reviewed())
	for i, cents := range []int64{586800, 5128900} {
		f := r.CriticalFacts[i+3]
		require.Equal(t, cents, *f.Money.Cents)
		require.Equal(t, changePage, f.Evidence.Page)
		require.Equal(t, []string{"INVESTISSEMENT", "FONCTIONNEMENT"}[i], f.Money.Category)
		require.Contains(t, f.Evidence.Excerpt, []string{"5 868 €", "51 289 €"}[i])
	}
	// Simulate the remote verdict only. The original, shorter coverage fails.
	short, err := parseFactCheckResponse(factCheckFixtureResponse(original.CriticalFacts))
	require.NoError(t, err)
	require.Error(t, acceptFactCheck(short, r.CriticalFacts))
	calls := mockFavorableReview(t, r)
	require.NoError(t, verifyFactsWithGemini(t.Context(), "fixture-key", pdf, r))
	require.Equal(t, 1, *calls)
	require.True(t, r.SourceFacts.Reviewed())
	r.FactCheckModel, r.FactCheckedAt = "fixture", "2026-01-01T10:00:00Z"
	db := newConcurrentMock(1)
	h := WorkerHandler{ddb: db}
	msg := SQSPayload{CouncilID: "C", PDFURL: "https://example.test/sections.pdf"}
	require.NoError(t, h.processPDF(t.Context(), msg, func(context.Context, SQSPayload) (*GeminiResult, []byte, error) { return r, pdf, nil }))
	require.Equal(t, 1, db.processed)
	d := shared.DeliberationView{ID: "sections.pdf", PDFURL: msg.PDFURL, Counted: isCounted(db.delibs["sections.pdf"]), FactCheckModel: r.FactCheckModel, FactCheckedAt: r.FactCheckedAt, SourceFacts: r.SourceFacts, Title: r.Title, Summary: r.Summary, TopicTag: r.TopicTag, ClimateImpact: r.ClimateImpact, BudgetImpact: r.BudgetImpact, BudgetType: r.BudgetType, AnalysisData: shared.QcAnalysisData{Decision: r.AnalysisData.Decision, Impacts: r.AnalysisData.Impacts}}
	for _, b := range r.BudgetBreakdown {
		d.BudgetBreakdown = append(d.BudgetBreakdown, shared.QcBudgetBreakdownItem(b))
	}
	c := shared.CouncilView{TotalPdfs: 1, ProcessedPdfs: 1, ExpectedPDFIDs: []string{d.ID}, RequireFactCheck: true}
	ds := []shared.DeliberationView{d}
	v := shared.Decide(append(shared.ValidateDeterministic(c, ds), shared.ValidateStatistical(c, ds, shared.Baseline{}, shared.DefaultQcConfig())...))
	require.Equal(t, "APPROVED", v.Status, "%+v", v.Violations)
}

func TestSectionBreakdownRefusals(t *testing.T) {
	for name, mutate := range map[string]func(*GeminiResult){
		"same sum wrong rows": func(r *GeminiResult) { r.BudgetBreakdown[0].Amount++; r.BudgetBreakdown[1].Amount-- },
		"swapped labels": func(r *GeminiResult) {
			r.BudgetBreakdown[0].Label, r.BudgetBreakdown[1].Label = r.BudgetBreakdown[1].Label, r.BudgetBreakdown[0].Label
		},
		"partial":              func(r *GeminiResult) { r.BudgetBreakdown = r.BudgetBreakdown[:1] },
		"duplicate section":    func(r *GeminiResult) { r.BudgetBreakdown[0].Label = r.BudgetBreakdown[1].Label },
		"rounded cents":        func(r *GeminiResult) { *r.CriticalFacts[1].Money.Cents++ },
		"missing source":       func(r *GeminiResult) { r.CriticalFacts[2].Evidence.Excerpt = "" },
		"wrong classification": func(r *GeminiResult) { r.BudgetBreakdown[1].TopicTag = "inconnu" },
		"unrelated period":     func(r *GeminiResult) { r.CriticalFacts[2].Money.Period = "en 2028" },
	} {
		t.Run(name, func(t *testing.T) {
			r := sectionCandidate(1)
			mutate(r)
			wire, err := json.Marshal(r)
			require.NoError(t, err)
			_, err = validatePDFExtraction(t.Context(), factCheckResponse(string(wire)), sectionPDF())
			require.Error(t, err)
		})
	}
}

func TestSectionChangesDoNotBecomePrincipal(t *testing.T) {
	r := sectionCandidate(1)
	pair := []*shared.SourceFact{&r.CriticalFacts[1], &r.CriticalFacts[2]}
	page := changeText + " " + annualText
	for _, bad := range []string{
		strings.Replace(page, "910 277", "910 276", 1), strings.Replace(page, "2027", "2026", 1),
		strings.Replace(page, "5 868 €", "5 868,30 €", 1), strings.Replace(page, "sera majoré", "pourrait être majoré", 1),
		strings.Replace(page, "fonctionnement", "investissement", 1), page + " " + page,
	} {
		require.Empty(t, sectionChanges(bad, 1, pair))
	}
	decrease := sectionChanges(strings.Replace(page, "sera majoré", "sera minoré", 1), 1, pair)
	require.Len(t, decrease, 2)
	require.Equal(t, int64(-586800), *decrease[0].Money.Cents)
	r.CriticalFacts = append(r.CriticalFacts, sectionChanges(page, 1, pair)...)
	require.Len(t, r.CriticalFacts, 5)
	require.True(t, explainedBySeparateAmounts(r))
	r.BudgetBreakdown = nil
	r.BudgetImpact = 5868 + 51289
	require.False(t, explainedBySeparateAmounts(r))
	r.BudgetImpact = 910277 + 51289
	require.False(t, explainedBySeparateAmounts(r))
}

func mockFavorableReview(t *testing.T, r *GeminiResult) *int {
	t.Helper()
	t.Setenv("GOOGLE_GEMINI_BASE_URL", "https://fixture.invalid")
	saved := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = saved })
	calls := 0
	http.DefaultTransport = workerMigrationTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "fixture.invalid", req.URL.Host)
		calls++
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		for _, f := range r.CriticalFacts {
			require.Contains(t, string(body), f.ID)
		}
		report := fundingFixtureResponse(t, r.CriticalFacts, false, []fundingCoverageCheck{})
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":%q}]}}]}`, report)))}, nil
	})
	return &calls
}
