package main

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/watchdog/shared"
)

var errUnmatchedBudget = fmt.Errorf("%w: no corresponding structured principal amount for budget_note", errFactCheckReview)

// projectBudgetNote replaces the editable copy for new extractions before it
// is checked against the PDF. The historic amount stays in whole euros.
func projectBudgetNote(r *GeminiResult) error {
	if r.BudgetImpact <= 0 {
		r.BudgetNote = ""
		return nil
	}
	budgetType, ok := shared.MatchBudgetType(r.BudgetType)
	if !ok || budgetType == "AUCUN" {
		return nil // validateGeminiResult reports the inconsistent legacy fields.
	}
	var primary *shared.SourceFact
	var amountMatches, roleMatches int
	for i := range r.CriticalFacts {
		f := &r.CriticalFacts[i]
		m := f.Money
		if m == nil || *m.Cents < 0 || (*m.Cents+50)/100 != r.BudgetImpact {
			continue
		}
		amountMatches++
		if !containsValue([]string{"MONTANT", "PLAFOND", "TOTAL"}, m.Role) {
			continue
		}
		roleMatches++
		if !matchesBudgetType(m.Category, budgetType) {
			continue
		}
		if primary != nil {
			return fmt.Errorf("%w: budget_note has several possible principal amounts (%s)", errFactCheckReview, budgetMismatchDetails(r, budgetType))
		}
		primary = f
	}
	if primary == nil {
		if amountMatches == 0 && budgetType == "DÉPENSE" && explainedBySeparateAmounts(r) {
			r.BudgetImpact, r.BudgetType, r.BudgetNote = 0, "AUCUN", ""
			return nil
		}
		return fmt.Errorf("%w (amount matches=%d, eligible roles=%d, matching types=0, %s)", errUnmatchedBudget, amountMatches, roleMatches, budgetMismatchDetails(r, budgetType))
	}
	label := map[string]string{"DÉPENSE": "Dépense", "RECETTE": "Recette", "CAUTION": "Garantie"}[budgetType]
	switch primary.Money.Category {
	case "SUBVENTION":
		label = "Subvention"
	case "CAUTION":
		label = "Garantie"
	case "AUTRE":
		label = "Montant"
	}
	// Use the linked fact's exact amount, period and basis. Conditions and
	// components retain their own facts and evidence.
	fact := *primary
	fact.Label = label
	r.BudgetNote = fact.Text() + "."
	return nil
}

func matchesBudgetType(category, budgetType string) bool {
	switch category {
	case "RECETTE":
		return budgetType == "RECETTE"
	case "DEPENSE":
		return budgetType == "DÉPENSE"
	case "CAUTION":
		return budgetType == "CAUTION"
	case "SUBVENTION", "AUTRE":
		return budgetType == "RECETTE" || budgetType == "DÉPENSE"
	default:
		return false
	}
}

// validateCriticalFacts has already checked IDs, evidence and links. Never infer
// a missing total. Only discard a positive scalar explained by exactly one
// investment/operating pair on the same basis, at the same stage and period.
func explainedBySeparateAmounts(r *GeminiResult) bool {
	if len(r.BudgetChanges) != 0 {
		return false
	}
	amounts := sectionAmounts(r, true)
	matches := 0
	for i, a := range amounts {
		for _, b := range amounts[:i] {
			if !sameSectionBasis(a, b) {
				continue
			}
			x, y := a.Money, b.Money
			if (*x.Cents+*y.Cents+50)/100 == r.BudgetImpact {
				if len(r.BudgetBreakdown) > 0 && !exactSectionBreakdown(r.BudgetBreakdown, a, b) {
					return false
				}
				matches++
			}
		}
	}
	return matches == 1
}

// For recovery, an existing variation rules out adding another pair.
func sectionAmounts(r *GeminiResult, allowVariations bool) []*shared.SourceFact {
	var amounts []*shared.SourceFact
	for i := range r.CriticalFacts {
		a := &r.CriticalFacts[i]
		if a.Kind == "DISCREPANCY" || a.Status == "INCERTAIN" {
			return nil
		}
		x := a.Money
		if x == nil {
			continue
		}
		if !validPassage(a.Evidence) || a.Audience == "EXTRACTION" || !validCents(x.Cents) || *x.Cents == 0 ||
			!containsValue([]string{"MONTANT", "TOTAL"}, x.Role) || len(x.TotalOf) > 0 ||
			!containsValue([]string{"INVESTISSEMENT", "FONCTIONNEMENT"}, x.Category) {
			return nil
		}
		// A signed variation is evidence, never a component of the annual sum.
		if variationLabel.MatchString(a.Label) || *x.Cents < 0 {
			if !allowVariations {
				return nil
			}
			continue
		}
		amounts = append(amounts, a)
	}
	return amounts
}

func sameSectionBasis(a, b *shared.SourceFact) bool {
	x, y := a.Money, b.Money
	return x.Category != y.Category && x.Role == y.Role && a.Status == b.Status &&
		!strings.EqualFold(strings.TrimSpace(a.Label), strings.TrimSpace(b.Label)) &&
		strings.TrimSpace(x.Period) != "" && x.Period == y.Period && x.Basis == y.Basis
}

var variationLabel = regexp.MustCompile(`(?i)\b(?:hausse|baisse|variation|augmentation|diminution|majoration|minoration|réduction|écart)s?\b`)

// A breakdown is retained for review, not added to the two documented amounts.
// Each named section must occur exactly once, in either order, without rounding.
func exactSectionBreakdown(rows []BudgetBreakdownItem, a, b *shared.SourceFact) bool {
	if len(rows) != 2 {
		return false
	}
	matches := func(row BudgetBreakdownItem, f *shared.SourceFact) bool {
		label := strings.ToUpper(row.Label)
		other := "INVESTISSEMENT"
		if f.Money.Category == other {
			other = "FONCTIONNEMENT"
		}
		return strings.Contains(label, f.Money.Category) && !strings.Contains(label, other) && !variationLabel.MatchString(row.Label) &&
			*f.Money.Cents%100 == 0 && row.Amount == *f.Money.Cents/100
	}
	return matches(rows[0], a) && matches(rows[1], b) || matches(rows[0], b) && matches(rows[1], a)
}

// Keep the numeric comparison in the existing rejection reason. Free text
// (including period, basis and label) is represented only by equality groups.
func budgetMismatchDetails(r *GeminiResult, budgetType string) string {
	var details strings.Builder
	fmt.Fprintf(&details, "impact_eur=%d %s breakdown=%d changes=%d", r.BudgetImpact, budgetType, len(r.BudgetBreakdown), len(r.BudgetChanges))
	groups := map[string]int{"": 0}
	group := func(value string) int {
		if _, ok := groups[value]; !ok {
			groups[value] = len(groups)
		}
		return groups[value]
	}
	for _, f := range r.CriticalFacts {
		if f.Kind == "DISCREPANCY" || f.Status == "INCERTAIN" {
			details.WriteString(" uncertain")
		}
		if m := f.Money; m != nil && m.Cents != nil {
			fmt.Fprintf(&details, " [%dc %s %s %s %s p%d b%d l%d parts=%d]", *m.Cents, m.Category, m.Role, f.Status, f.Audience, group(m.Period), group(m.Basis), group(strings.ToLower(strings.TrimSpace(f.Label))), len(m.TotalOf))
		}
	}
	return details.String()
}
