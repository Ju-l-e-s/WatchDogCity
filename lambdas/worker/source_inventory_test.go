package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

// Passive benchmark only. Read the source before looking at the candidate.
// Restrict the experiment to explicit AP/CP adjustment totals and labelled
// prices in compact text grids. No inference from gaps or adjacent columns.
type sourceCell struct {
	page        int
	key         string
	cents       int64
	scope, year string
}

var printedTotal = regexp.MustCompile(`(?i)\bTOTAL\b[^€:]{0,60}(?:ajustement|variation)[^€:]{0,50}\b(AP|CP) (20[0-9]{2})[^€:]{0,20}: *([+−-]) *([0-9]+(?:[ ,][0-9]{3})*) *€`)
var printedPrice = regexp.MustCompile(`([^|€:]{1,90}): *([0-9]+)(?:,([0-9]{2}))? *€`)

func inventoryCells(page int, text string) []sourceCell {
	var cells []sourceCell
	for _, m := range printedTotal.FindAllStringSubmatch(text, -1) {
		n, err := strconv.ParseInt(strings.NewReplacer(",", "", " ", "").Replace(m[4]), 10, 48)
		if err != nil {
			continue
		}
		if m[3] != "+" {
			n = -n
		}
		cells = append(cells, sourceCell{page, "TOTAL", n * 100, strings.ToUpper(m[1]), m[2]})
	}
	prices := printedPrice.FindAllStringSubmatch(text, -1)
	if len(prices) >= 2 {
		for _, m := range prices {
			fraction := m[3]
			if fraction == "" {
				fraction = "00"
			}
			n, err := strconv.ParseInt(m[2]+fraction, 10, 64)
			if err != nil {
				continue
			}
			// A line wrap or heading can precede the first cell.
			key := strings.TrimSpace(m[1])
			cells = append(cells, sourceCell{page, key, n, "TARIF", ""})
		}
	}
	return cells
}

func missingCells(cells []sourceCell, facts []shared.SourceFact) []sourceCell {
	var gaps []sourceCell
	used := map[string]bool{}
	for _, c := range cells {
		matched := false
		for _, f := range facts {
			m := f.Money
			if used[f.ID] || f.Audience == "EXTRACTION" || f.Evidence.Page != c.page || m == nil || m.Cents == nil || m.Category != c.scope || *m.Cents != c.cents {
				continue
			}
			if c.scope == "TARIF" {
				left, _, ok := strings.Cut(canonicalQuote(f.Evidence.Excerpt), ":")
				key := strings.TrimSpace(left)
				if !ok || key == "" || !strings.HasSuffix(c.key, key) || m.Role != "TARIF" || m.Basis == "" {
					continue
				}
			} else if m.Role != "TOTAL" || m.Period != c.year || !strings.Contains(strings.ToUpper(f.Evidence.Excerpt), "TOTAL") {
				continue
			}
			used[f.ID], matched = true, true
			break
		}
		if !matched {
			gaps = append(gaps, c)
		}
	}
	return gaps
}

func TestIndependentSourceInventory(t *testing.T) {
	replays := replayNativeResponses(t)
	for _, tc := range []struct {
		prefix      string
		page, count int
	}{{"D07", 3, 5}, {"D10", 4, 1}} {
		doc := findPilotDocument(t, tc.prefix)
		page, err := fundingPageText(t.Context(), readPilotPDF(t, doc), tc.page)
		require.NoError(t, err)
		cells := inventoryCells(tc.page, page)
		require.Len(t, cells, tc.count)
		for _, arm := range []string{"A", "B"} {
			r, err := parseGeminiResponse(replays[doc.ID+"/"+arm])
			require.NoError(t, err)
			require.Empty(t, missingCells(cells, r.CriticalFacts))
			for _, cell := range cells {
				var mutated []shared.SourceFact
				for _, f := range r.CriticalFacts {
					if f.Money == nil || *f.Money.Cents != cell.cents {
						mutated = append(mutated, f)
					}
				}
				// Full favorable coverage on the remaining facts misses this.
				report, err := parseFactCheckResponse(factCheckFixtureResponse(mutated))
				require.NoError(t, err)
				require.NoError(t, acceptFactCheck(report, mutated))
				require.Equal(t, []sourceCell{cell}, missingCells(cells, mutated))
			}
		}
		if tc.prefix == "D10" {
			r, err := parseGeminiResponse(pilotTwoReply(t, readPilotTwo(t), doc.ID, "pdf_extract").Text)
			require.NoError(t, err)
			require.Equal(t, []sourceCell{{4, "TOTAL", -120000000, "CP", "2026"}}, missingCells(cells, r.CriticalFacts))
		}
	}
}

func TestIndependentTariffGrid(t *testing.T) {
	// Synthetic, two activities sharing some prices. No inferred family brackets.
	var rows []string
	var facts []shared.SourceFact
	for i := 1; i <= 8; i++ {
		for j, unit := range []string{"sortie", "journée"} {
			key := fmt.Sprintf("T%d / %s", i, unit)
			price := int64(i + j + 1)
			row := fmt.Sprintf("%s : %d,00 €", key, price)
			rows = append(rows, row)
			facts = append(facts, shared.SourceFact{ID: fmt.Sprint(len(rows)), Audience: "SITE", Label: key, Kind: "FINANCE",
				Evidence: shared.PDFPassage{Page: 2, Excerpt: row}, Money: &shared.SourceMoney{Role: "TARIF", Category: "TARIF", Basis: unit, Cents: new(price * 100)}})
		}
	}
	cells := inventoryCells(2, strings.Join(rows, " | "))
	require.Len(t, cells, 16)
	require.Empty(t, missingCells(cells, facts))
	require.Len(t, missingCells(cells, facts[:2]), 14)
	facts[0].Money.Cents, facts[1].Money.Cents = facts[1].Money.Cents, facts[0].Money.Cents
	require.Equal(t, cells[:2], missingCells(cells, facts))
}

func TestTieredTariffCoverage(t *testing.T) {
	// Synthetic text layer. Each threshold precedes its tier. Two cells
	// intentionally have the same price, and one excerpt spans every row.
	const grid = "Tarifs par tranche\nSortie et journée\nMoins de 500 € T1 2,00 € 4 €\nDe 500 € à 900 € T2 2,50€ 5,00 €\nPlus de 900 € T3 4 € 8 €\nAutre forfait de 2,50 €"
	pdf := syntheticTextPDF(grid)
	page, err := fundingPageText(t.Context(), pdf, 1)
	require.NoError(t, err)
	table := readTariffGrid(page)
	prices := table.prices
	require.Equal(t, []int64{200, 400, 250, 500, 400, 800}, prices)
	for _, bad := range []string{
		strings.Replace(page, "T2", "T4", 1),
		strings.Replace(page, "4 € 8 €", "4 €", 1),
		strings.Replace(page, "Tarifs", "Logements", 1),
		page + " " + page,
	} {
		require.Empty(t, readTariffGrid(bad).prices)
	}

	r := &GeminiResult{Title: "Tarifs des activités", SourceFacts: &shared.SourceFacts{
		Version: shared.SourceFactsVersion, PDFSHA256: digest(pdf),
	}}
	r.CriticalFacts = []shared.SourceFact{{ID: "decision", Kind: "DECISION", Audience: "BRIEF", Evidence: shared.PDFPassage{Page: 1, Excerpt: page}}}
	require.ErrorIs(t, checkTariffCoverage(t.Context(), pdf, r), errFactCheckReview)
	for i, cents := range prices {
		r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{
			ID: fmt.Sprint(i), Kind: "FINANCE", Audience: "SITE",
			Label: fmt.Sprintf("T%d", 1+i/2), Evidence: shared.PDFPassage{Page: 1, Excerpt: page},
			Money: &shared.SourceMoney{Role: "TARIF", Category: "TARIF", Cents: new(cents), Basis: []string{"sortie", "journée"}[i%2]},
		})
	}
	require.NoError(t, checkTariffCoverage(t.Context(), pdf, r))
	for i := 1; i < len(r.CriticalFacts); i++ {
		f := &r.CriticalFacts[i]
		f.Audience = "EXTRACTION"
		require.Equal(t, 1, table.missingPrices(page, 1, r.CriticalFacts))
		f.Audience = "SITE"
		f.Evidence.Page = 2
		require.Equal(t, 1, table.missingPrices(page, 1, r.CriticalFacts))
		f.Evidence.Page = 1
	}
	fee := r.CriticalFacts[3]
	fee.Evidence.Excerpt = "Autre forfait de 2,50 €"
	r.CriticalFacts = append(r.CriticalFacts[:3], fee)
	// The full excerpt is still present. Only two prices would be displayed.
	t.Setenv("GOOGLE_GEMINI_BASE_URL", "https://fixture.invalid")
	err = verifyFactsWithGemini(t.Context(), "fixture", pdf, r)
	require.ErrorIs(t, err, errFactCheckReview)
	require.ErrorContains(t, err, "missing at least 4 of 6")
	require.Empty(t, r.FactCheckModel)
}
