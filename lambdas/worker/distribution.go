package main

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/watchdog/shared"
)

var functionCell = regexp.MustCompile(`(?i)^Total Fonction ([0-9]{1,6})$`)

func quarterOf(n, v int64) bool { return n > 0 && v > 0 && 4*v-n >= -2 && 4*v-n <= 2 }

// A printed function subtotal is a second partition of the same rows, not
// another expense. Require two independently evidenced partitions. At most
// one residual per function and period. Never alias beneficiaries or votes.
type functionGroup struct {
	members  map[string]bool
	total    int64
	residual shared.SourceFact
}

func groupedRows(pages []sourcePage, totals []shared.SourceFact, rows, other map[string]shared.SourceFact, year int) (map[string]functionGroup, error) {
	groups := map[string]functionGroup{}
	seen := map[string]bool{}
	cells := map[string]string{}
	for k, row := range rows {
		cells[row.ID] = k
	}
	for _, f := range totals {
		m, p := f.Money, f.Evidence
		if m.Period != fmt.Sprint(year) {
			continue
		}
		code := functionCell.FindStringSubmatch(p.Cell)[1]
		amount, prefix := strings.CutPrefix(canonicalQuote(p.Excerpt), p.Cell+" ")
		if _, ok := groups[code]; ok || len(m.TotalOf) < 2 || p.Page < 1 || p.Page > len(pages) || !prefix ||
			len(rowAmount.FindAllString(amount, 2)) != 1 || !exactMoney(amount, *m.Cents) ||
			(!pages[p.Page-1].visual && !anchoredIn(pages, p)) {
			return nil, inventoryHold("unproven function subtotal")
		}
		g := functionGroup{members: map[string]bool{}, total: *m.Cents}
		var sum int64
		for _, id := range m.TotalOf {
			// validateCriticalFacts has already checked periods, status and arithmetic.
			key := cells[id]
			row := rows[key]
			if key == "" || seen[key] || row.Evidence.Page != p.Page {
				return nil, inventoryHold("overlapping or misplaced function rows")
			}
			seen[key] = true
			sum += *row.Money.Cents
			if _, same := other[key]; same {
				g.members[key] = true
				continue
			}
			if g.residual.ID != "" {
				return nil, inventoryHold("multiple unresolved beneficiaries")
			}
			g.residual = row
		}
		if sum != g.total {
			return nil, inventoryHold("inconsistent subtotal")
		}
		groups[code] = g
	}
	for key := range rows {
		if _, same := other[key]; !same && !seen[key] {
			return nil, inventoryHold("unmatched distribution row")
		}
	}
	return groups, nil
}

func checkFunctions(pages []sourcePage, facts, subtotals []shared.SourceFact, prior, current map[string]shared.SourceFact, year int) error {
	a, e := groupedRows(pages, subtotals, prior, current, year)
	if e != nil {
		return e
	}
	b, e := groupedRows(pages, subtotals, current, prior, year+1)
	if e != nil {
		return e
	}
	if len(a) != len(b) {
		return inventoryHold("incomplete function tables")
	}
	for code, old := range a {
		now, ok := b[code]
		if !ok || len(old.members) != len(now.members) || !quarterOf(old.total, now.total) {
			return inventoryHold("inconsistent function totals")
		}
		for k := range old.members {
			if !now.members[k] {
				return inventoryHold("changed function membership")
			}
		}
		x, y := old.residual, now.residual
		if x.ID == "" && y.ID == "" {
			continue
		}
		if x.ID == "" || y.ID == "" || !quarterOf(*x.Money.Cents, *y.Money.Cents) {
			return inventoryHold("inconsistent function remainder")
		}
		// Residual arithmetic cannot establish identity. Keep both names and
		// periods visible even in the shortest output.
		found := false
		for _, f := range facts {
			// Require both references and explicit uncertainty. Sol must confirm
			// the actual reservation and the absence of an unsupported attribution.
			label := strings.ToLower(canonicalQuote(f.Label))
			if f.Kind == "DISCREPANCY" && f.Status == "INCERTAIN" && f.Audience == "BRIEF" &&
				(strings.Contains(label, "incertain") || strings.Contains(label, "non établi") || strings.Contains(label, "impossible de confirmer") || strings.Contains(label, "non confirmé")) &&
				f.Evidence.Page == y.Evidence.Page && strings.Contains(canonicalQuote(f.Evidence.Excerpt), canonicalQuote(y.Evidence.Cell)) &&
				strings.Contains(label, strings.ToLower(canonicalQuote(x.Evidence.Cell))) && strings.Contains(label, strings.ToLower(canonicalQuote(y.Evidence.Cell))) &&
				strings.Contains(label, fmt.Sprint(year)) && strings.Contains(label, fmt.Sprint(year+1)) {
				found = true
			}
		}
		if !found {
			return inventoryHold("undisclosed difference in beneficiary labels")
		}
	}
	return nil
}
