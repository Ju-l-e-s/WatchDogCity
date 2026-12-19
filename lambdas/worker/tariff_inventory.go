package main

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/watchdog/shared"
)

// Only for amounts already matched with optional groups of three digits
// and either no fractional part or exactly two decimal places.
func printedCents(raw string) (int64, error) {
	v := strings.ReplaceAll(raw, " ", "")
	if !strings.Contains(v, ",") {
		v += ",00"
	}
	return strconv.ParseInt(strings.Replace(v, ",", "", 1), 10, 64)
}

// Count only explicit prices immediately following a numbered tier. Income
// thresholds before the tier and amounts in the surrounding prose are not prices.
var tariffRow = regexp.MustCompile(`\bT([1-9][0-9]?)((?: [0-9]{1,6}(?:,[0-9]{2})? ?€)+)`)

type tariffGrid struct {
	prices     []int64
	start, end int
}

func readTariffGrid(page string) tariffGrid {
	lower := strings.ToLower(page)
	if !strings.Contains(lower, "tranche") || !strings.Contains(lower, "tarif") {
		return tariffGrid{}
	}
	rows := tariffRow.FindAllStringSubmatchIndex(page, 100)
	if len(rows) < 3 {
		return tariffGrid{}
	}
	var prices []int64
	width := 0
	for i, row := range rows {
		// Irregular, split or competing tables require the normal PDF review.
		cells := strings.Split(strings.TrimSuffix(page[row[4]:row[5]], "€"), "€")
		if page[row[2]:row[3]] != strconv.Itoa(i+1) || (i > 0 && len(cells) != width) {
			return tariffGrid{}
		}
		width = len(cells)
		for _, cell := range cells {
			n, err := printedCents(cell)
			if err != nil {
				return tariffGrid{}
			}
			prices = append(prices, n)
		}
	}
	return tariffGrid{prices, rows[0][0], rows[len(rows)-1][1]}
}

// A lower bound only. A matching multiset cannot prove that the correct units
// and thresholds were used. Never issue an approval or fill a gap from it.
func checkTariffCoverage(ctx context.Context, pdf []byte, r *GeminiResult) error {
	pages := make(map[int]bool)
	for _, f := range r.CriticalFacts {
		if (f.Money != nil && (f.Money.Category == "TARIF" || f.Money.Role == "TARIF")) ||
			(f.Kind == "DECISION" && strings.Contains(strings.ToLower(r.Title+" "+f.Label), "tarif")) {
			pages[f.Evidence.Page] = true
		}
	}
	for n := range pages {
		text, err := fundingPageText(ctx, pdf, n)
		if err != nil {
			continue
		}
		grid := readTariffGrid(text)
		if missing := grid.missingPrices(text, n, r.CriticalFacts); missing > 0 {
			return fmt.Errorf("%w: tariff grid p. %d missing at least %d of %d public prices", errFactCheckReview, n, missing, len(grid.prices))
		}
	}
	return nil
}

func (g tariffGrid) missingPrices(text string, page int, facts []shared.SourceFact) int {
	if len(g.prices) == 0 {
		return 0
	}
	available := make(map[int64]int)
	for _, f := range facts {
		m := f.Money
		if f.Audience != "EXTRACTION" && f.Evidence.Page == page && m != nil && m.Role == "TARIF" && m.Cents != nil {
			// An unrelated flat fee may equal a tier price. Exclude it only
			// if the exact quotation occurs entirely outside the table.
			q := strings.TrimSuffix(canonicalQuote(f.Evidence.Excerpt), ".")
			if pos := strings.Index(text, q); q != "" && pos >= 0 && (pos >= g.end || strings.LastIndex(text, q)+len(q) <= g.start) {
				continue
			}
			available[*m.Cents]++
		}
	}
	missing := 0
	for _, price := range g.prices {
		if available[price] == 0 {
			missing++
		} else {
			available[price]--
		}
	}
	return missing
}
