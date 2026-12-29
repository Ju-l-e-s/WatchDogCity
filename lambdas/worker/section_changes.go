package main

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/watchdog/shared"
)

// Only explicit changes expressed in whole euros. Never derive a change by
// subtracting figures, or infer a section from the ordering of two amounts.
var sectionChange = regexp.MustCompile(`(?i)\b(investissement|fonctionnement)\b(?: \(([a-z]{2,10})\))?[^.;!?€0-9]{0,80}? sera (majoré|augmenté|minoré|diminué)e?(?: sur l'exercice (20[0-9 ]{2,3}))? de ([0-9]{1,3}(?: [0-9]{3})*|[0-9]+) €`)
var sectionYear = regexp.MustCompile(`\b20[0-9]{2}\b`)
var printedYear = regexp.MustCompile(`\b20[0-9] ?[0-9]\b`)

// Recover before the normal PDF review so coverage, evidence and the payload
// digest refer to the same candidate. Only inspect the cited page and the
// preceding page, where an explanation may precede the operative decision.
func recoverSectionChanges(ctx context.Context, pdf []byte, r *GeminiResult) error {
	pair := sectionAmounts(r, false)
	if len(pair) != 2 || !sameSectionBasis(pair[0], pair[1]) || pair[0].Evidence.Page != pair[1].Evidence.Page ||
		*pair[0].Money.Cents%100 != 0 || *pair[1].Money.Cents%100 != 0 {
		return nil
	}
	var additions []shared.SourceFact
	for n := pair[0].Evidence.Page; n > 0 && n >= pair[0].Evidence.Page-1; n-- {
		page, err := fundingPageText(ctx, pdf, n)
		if err != nil {
			continue
		}
		changes := sectionChanges(page, n, pair)
		if len(changes) == 0 {
			continue
		}
		if len(additions) > 0 {
			return fmt.Errorf("%w: ambiguous section changes", errFactCheckReview)
		}
		additions = changes
	}
	if len(additions) == 0 {
		return nil
	}
	r.CriticalFacts = append(r.CriticalFacts, additions...)
	if err := validateCriticalFacts(r); err != nil {
		return fmt.Errorf("%w: %v", errFactCheckReview, err)
	}
	return nil
}

func sectionChanges(page string, n int, pair []*shared.SourceFact) []shared.SourceFact {
	// Both changes must refer to the same exercise, with their corresponding
	// annual amounts explicitly restated in the following sentence.
	sentences := strings.Split(page, ". ")
	var changes []shared.SourceFact
	for i, sentence := range sentences[:len(sentences)-1] {
		hits := sectionChange.FindAllStringSubmatch(sentence, 3)
		if len(hits) != 2 {
			continue
		}
		quote := strings.TrimSpace(sentence) + "."
		rest := sentences[i+1]
		year := sectionYear.FindString(pair[0].Money.Period)
		if year == "" || len(sectionYear.FindAllString(pair[0].Money.Period, 2)) != 1 || !strings.Contains(rest, year) {
			return nil
		}
		for _, value := range printedYear.FindAllString(quote+" "+rest, -1) {
			if strings.ReplaceAll(value, " ", "") != year {
				return nil
			}
		}
		if len(changes) != 0 || len(quote) > 1600 || strings.ContainsAny(quote+rest, "�;!?") || strings.Count(quote, "€") != 2 || strings.Count(rest, "€") != 2 {
			return nil
		}
		for _, hit := range hits {
			category := strings.ToUpper(hit[1])
			annual := pair[0]
			if annual.Money.Category != category {
				annual = pair[1]
			}
			m := annual.Money
			if m.Category != category || (hit[4] != "" && strings.ReplaceAll(hit[4], " ", "") != year) ||
				len(changes) > 0 && changes[0].Money.Category == category {
				return nil
			}
			name := hit[2]
			if name == "" {
				name = hit[1]
			}
			reference := regexp.MustCompile(`(?i)\b`+regexp.QuoteMeta(name)+`\b[^€.;]{0,100}? à ([0-9 ]+) €`).FindAllStringSubmatch(rest, 2)
			if len(reference) != 1 || strings.ReplaceAll(reference[0][1], " ", "") != strconv.FormatInt(*m.Cents/100, 10) {
				return nil
			}
			euros, err := strconv.ParseInt(strings.ReplaceAll(hit[5], " ", ""), 10, 64)
			if err != nil || euros <= 0 || euros > 10_000_000_000_000 {
				return nil
			}
			direction := "Hausse"
			if strings.EqualFold(hit[3], "minoré") || strings.EqualFold(hit[3], "diminué") {
				direction = "Baisse"
				euros = -euros
			}
			changes = append(changes, shared.SourceFact{
				ID: "variation_" + strings.ToLower(category), Kind: "FINANCE", Audience: "ARTICLE", Status: "PREVU",
				Label: direction + " en " + strings.ToLower(category), Evidence: shared.PDFPassage{Page: n, Excerpt: quote},
				Money: &shared.SourceMoney{Category: category, Role: "MONTANT", Cents: new(euros * 100), Period: m.Period},
			})
		}
	}
	return changes
}

// A single total column, a complete labelled row and two section totals.
// Treat an internal transfer as a component, never as municipal revenue.
var transferRow = regexp.MustCompile(`(?i)\bLibellé chapitre Total (023 Virement à la section d'investissement ([0-9]+(?: [0-9]{3})*,[0-9]{2}))(?: |$)`)

func (d *factDraft) recoverTransfer(pages []sourcePage) error {
	sections := map[string]bool{}
	for _, f := range d.Facts {
		if f.Money != nil && f.Money.Role == "TOTAL" {
			sections[f.Money.Category] = true
		}
	}
	if !sections["FONCTIONNEMENT"] || !sections["INVESTISSEMENT"] {
		return nil
	}
	var row *shared.SourceFact
	for i, p := range pages {
		for _, m := range transferRow.FindAllStringSubmatch(p.text, -1) {
			n, e := printedCents(m[2])
			if e != nil || row != nil {
				return inventoryHold("ambiguous section transfer")
			}
			row = &shared.SourceFact{ID: "section_transfer", Kind: "FINANCE", Status: "CONSTATE", Audience: "ARTICLE", Label: "Virement du fonctionnement vers l’investissement", Money: &shared.SourceMoney{Cents: &n, Category: "FONCTIONNEMENT", Role: "COMPOSANTE"}, Evidence: shared.PDFPassage{Page: i + 1, Excerpt: m[1], Cell: "023 / Total"}}
		}
	}
	if row == nil {
		return nil
	}
	for _, f := range d.Facts {
		if f.Money != nil && strings.Contains(strings.ToLower(f.Label+" "+f.Evidence.Excerpt), "virement") {
			if !validCents(f.Money.Cents) || *f.Money.Cents != *row.Money.Cents || f.Audience == "EXTRACTION" {
				return inventoryHold("conflicting section transfer")
			}
			return nil
		}
	}
	d.Facts = append(d.Facts, *row)
	return nil
}
