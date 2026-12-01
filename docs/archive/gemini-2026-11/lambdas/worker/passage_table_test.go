package main

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/watchdog/shared"
	"golang.org/x/text/unicode/norm"
)

// Physical coordinates and printed strings come only from the checked PDF rendering.
// Values stay local; the verifier receives row/column locators, not reference answers.
type tableItem struct {
	row, col                                       int
	subject, header, value, period, category, role string
	cents                                          int64
	decision                                       bool
	basis, equivalentSubject, stage                string
}

var (
	aggregateRow   = regexp.MustCompile("^(?:(?:sous |sous-)?total|ensemble|solde|bilan)(?: |$)")
	changeHeader   = regexp.MustCompile("^(?:variation|revision|reajustement|ajustement|ecart|augmentation|diminution)s?(?: |$)")
	decisionText   = regexp.MustCompile("^(?:approuve|adopte|autorise|attribue|refuse|rejette|decide)(?: |$)")
	decisionHeader = regexp.MustCompile("^(?:decision|deliberation|suite donnee|avis rendu)(?: |$)")
	amountHeader   = regexp.MustCompile("^(?:tarif|prix unitaire|montant (?:accorde|attribue|vote|adopte)|subvention (?:accordee|attribuee)|plafond)(?: |$)")
	yearToken      = regexp.MustCompile(`\b(?:19|20)\d{2}\b`)
	fiscalContext  = regexp.MustCompile(`(?i)(exercice|dm\s*\d+)[ :_-]+((?:19|20)\d{2})\b`)
	tableNumber    = regexp.MustCompile(`^[+-]?(?:[0-9]+|[0-9]{1,3}(?: [0-9]{3})+|[0-9]{1,3}(?:,[0-9]{3})+)(?:[.,][0-9]{1,2})?$`)
	tableWarning   = regexp.MustCompile(`L([0-9]+) C([0-9]+)`)
	scaledUnit     = regexp.MustCompile(`(?i)%|‰|(?:k|m)\s*€|millier|million|pourcent|\b(?:kg|tonnes?|usd|dollars?)\b`)
	tableWords     = regexp.MustCompile(`[a-z0-9]+`)
)

func tableFold(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(s))
	return strings.Join(tableWords.FindAllString(s, -1), " ")
}

func tableCents(s string) (int64, bool) {
	s = canonicalQuote(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "€")))
	s = strings.NewReplacer("−", "-", "- ", "-", "+ ", "+").Replace(s)
	if !tableNumber.MatchString(s) {
		return 0, false
	}
	s = strings.ReplaceAll(s, " ", "")
	// A comma followed by three digits is grouping in the renderer's US amounts.
	frac := "00"
	if i := strings.LastIndexAny(s, ",."); i >= 0 && len(s)-i <= 3 {
		frac = (s[i+1:] + "0")[:2]
		s = s[:i]
	}
	n, err := strconv.ParseInt(strings.ReplaceAll(s, ",", "")+frac, 10, 64)
	return n, err == nil
}

func tableLocators(r sourceRegion) string {
	var b strings.Builder
	last := 0
	for _, a := range r.table {
		if a.col != last {
			fmt.Fprintf(&b, " | C%d %s", a.col, a.header)
			if a.period != "" && !strings.Contains(a.header, a.period) {
				fmt.Fprintf(&b, " (%s)", a.period)
			}
			if strings.Contains(a.value, "€") && !strings.Contains(a.header, "€") {
				b.WriteString(" [€]")
			}
			last = a.col
		}
		fmt.Fprintf(&b, " ; L%d %s", a.row, a.subject)
		if !a.decision && a.cents < 0 {
			b.WriteString(" (−)")
		}
	}
	if r.tableIssue != "" {
		fmt.Fprintf(&b, " | association incertaine (%s)", r.tableIssue)
	}
	return b.String()
}

func tableSubject(row []string) string {
	if row[0] != "" && row[0] != "[fusion]" {
		return row[0]
	}
	// A merged stub sometimes puts the subtotal label in the next column.
	for _, v := range row[1:] {
		if v == "" || v == "[fusion]" {
			continue
		}
		if aggregateRow.MatchString(tableFold(v)) {
			return v
		}
		break
	}
	return row[0]
}

func indexTableItems(regions []sourceRegion) {
	period, stage := "", ""
	budgetContext := false
	for i := range regions {
		r := &regions[i]
		if strings.Contains(r.text, "[Grilles qui se chevauchent") {
			r.tableIssue = "grilles superposées"
		}
		if !strings.HasPrefix(r.Heading, "Tableau ") {
			for _, m := range fiscalContext.FindAllStringSubmatch(r.text, -1) {
				period, stage = m[2], ""
				budgetContext = containsTableWords(r.text, "budget")
				if strings.HasPrefix(strings.ToLower(m[1]), "dm") {
					stage = m[1]
				}
			}
			continue
		}
		var rows [][]string
		for _, line := range strings.Split(r.text, "\n") {
			if !tableRow.MatchString(line) {
				continue
			}
			if strings.Contains(line, `\|`) {
				r.tableIssue = "séparateur dans une cellule"
				continue
			}
			cells := strings.Split(line, "|")
			for j := range cells {
				cells[j] = strings.TrimSpace(cells[j])
			}
			rows = append(rows, cells[1:])
		}
		if len(rows) < 2 && len(rows) > 0 && monetarySignal.MatchString(r.text) {
			r.tableIssue = "tableau monétaire sans corps identifiable"
		}
		if len(rows) < 2 {
			continue
		}
		headers := rows[0]
		warnings := tableWarnings(r.text)
		headerCount := map[string]int{}
		// A sole monetary measure with named rows is useful even under an
		// unfamiliar heading. Accounting breakdowns with aggregates keep their
		// summary rows, rather than promoting every account.
		euroColumns := map[int]bool{}
		hasAggregate := false
		for _, row := range rows[1:] {
			hasAggregate = hasAggregate || aggregateRow.MatchString(tableFold(tableSubject(row)))
			for j, v := range row {
				if j > 0 && strings.Contains(v, "€") {
					euroColumns[j] = true
				}
			}
		}
		for _, h := range headers {
			headerCount[tableFold(h)]++
		}
		indexedRows := map[int]bool{}
		for col, header := range headers {
			h := tableFold(header)
			change := changeHeader.MatchString(h)
			decision := decisionHeader.MatchString(h)
			money := amountHeader.MatchString(h) || h == "montant" || strings.HasPrefix(h, "montant en ") || (strings.HasPrefix(h, "montant ") && strings.Contains(header, "€"))
			selected := change || decision || money || (!hasAggregate && len(euroColumns) == 1 && euroColumns[col])
			start := len(r.table)
			for row, cells := range rows[1:] {
				if len(cells) != len(headers) {
					r.tableIssue = "largeur de ligne irrégulière"
					continue
				}
				subject := tableSubject(cells)
				total := aggregateRow.MatchString(tableFold(subject))
				value := cells[col]
				if col == 0 || value == subject {
					continue
				}
				// In a multi-measure balance sheet, stock and forecast columns give
				// context to the action. A summary alone does not mandate every cell.
				rowDecision := decisionText.MatchString(tableFold(value))
				if !selected && !rowDecision && !(total && (strings.HasPrefix(h, "total") || len(headers) == 2 || len(euroColumns) == 1 && euroColumns[col])) {
					continue
				}
				if subject != "" && subject != "[fusion]" && (value == "[fusion]" || warnings.affects(row+2, col+1)) {
					r.tableIssue = fmt.Sprintf("L%d C%d", row+2, col+1)
					continue
				}
				if value == "" || value == "[fusion]" || value == "- €" {
					continue
				}
				if subject == "" || strings.Contains(subject, "[fusion]") {
					// A repeated subheader interrupts a column; never assign its
					// amounts to the preceding named row by carrying the name down.
					r.tableIssue = fmt.Sprintf("L%d C%d sans libellé", row+2, col+1)
					continue
				}
				a := tableItem{row: row + 2, col: col + 1, subject: subject, header: header, value: value, period: period, stage: stage, decision: decision || rowDecision}
				coord := fmt.Sprintf("L%d C%d", a.row, a.col)
				years := yearToken.FindAllString(strings.ReplaceAll(header+" "+subject, "_", " "), -1)
				years = slices.Compact(years)
				if len(years) > 0 {
					a.period = years[0]
				}
				if h == "" || h == "fusion" || len(years) > 1 || subYearPeriod.MatchString(header+" "+subject) || scaledUnit.MatchString(header+" "+subject+" "+value) ||
					headerCount[h] != 1 || warnings.affects(a.row, a.col) {
					r.tableIssue = coord
					continue
				}
				if !a.decision {
					cents, ok := tableCents(value)
					if !ok || (singleCommaGroup.MatchString(strings.TrimSpace(value)) && !usGrouping.MatchString(r.text)) {
						r.tableIssue = coord
						continue
					}
					if change && cents == 0 && !total {
						continue
					}
					a.cents = cents
					if !strings.Contains(header+value, "€") && !containsTableWords(header, "euros") && !(budgetContext && total && (containsTableWords(subject, "dépenses") || containsTableWords(subject, "recettes"))) {
						r.tableIssue = coord + " unité non établie"
						continue
					}
					switch {
					case total:
						a.role = "TOTAL"
					case strings.HasPrefix(h, "tarif") || strings.HasPrefix(h, "prix unitaire"):
						a.role = "TARIF"
						if m := rateBasis.FindStringSubmatch(header); m != nil {
							a.basis = tableFold(m[1])
						}
					case strings.HasPrefix(h, "plafond"):
						a.role = "PLAFOND"
					case change:
						a.role = "COMPOSANTE"
					default:
						a.role = "MONTANT"
					}
					for _, cat := range sourceMoneyCategories {
						if containsTableWords(subject+" "+header, cat) {
							a.category = cat
						}
					}
				}
				r.table = append(r.table, a)
				indexedRows[a.row] = true
			}
			// A change stated once, repeated identically on the final aggregate,
			// is one change. Multiple printed components must never stand in for it.
			group := r.table[start:]
			if change && len(group) == 2 && group[0].role == "COMPOSANTE" && group[1].role == "TOTAL" && group[0].cents == group[1].cents {
				group[1].equivalentSubject = group[0].subject
			}
		}
		if len(r.table) == 0 && len(euroColumns) > 0 && r.tableIssue == "" {
			r.tableIssue = "colonnes monétaires sans mesure identifiable"
		}
		for i, row := range rows[1:] {
			if aggregateRow.MatchString(tableFold(tableSubject(row))) && !indexedRows[i+2] {
				r.tableIssue = fmt.Sprintf("L%d sans colonne de synthèse identifiable", i+2)
			}
		}
	}
}

type tableWarningsByCell map[[2]int]bool

func tableWarnings(text string) tableWarningsByCell {
	warnings := tableWarningsByCell{}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "[") {
			for _, m := range tableWarning.FindAllStringSubmatch(line, -1) {
				row, _ := strconv.Atoi(m[1])
				col, _ := strconv.Atoi(m[2])
				warnings[[2]int{row, col}] = true
			}
		}
	}
	return warnings
}
func (w tableWarningsByCell) affects(row, col int) bool {
	return w[[2]int{1, 1}] || w[[2]int{1, col}] || w[[2]int{row, 1}] || w[[2]int{row, col}]
}

func containsTableWords(text, words string) bool {
	return words != "" && strings.Contains(" "+tableFold(text)+" ", " "+tableFold(words)+" ")
}
func (a tableItem) matches(f shared.SourceFact) bool {
	if !a.located(f.Evidence) {
		return false
	}
	if a.decision {
		return f.Kind == "DECISION" && (tableFold(f.Label) == tableFold(a.subject+" "+a.value) || tableFold(f.Label) == tableFold(a.value+" "+a.subject)) && containsTableWords(f.Evidence.Excerpt, a.value)
	}
	m := f.Money
	if f.Kind != "FINANCE" || m == nil || m.Cents == nil || *m.Cents != a.cents || a.role != "" && m.Role != a.role || a.category != "" && m.Category != a.category || a.period != "" && m.Period != a.period {
		return false
	}
	if a.role == "TARIF" && (m.Category != "TARIF" || m.Basis == "" || a.basis != "" && !containsTableWords(m.Basis, a.basis)) {
		return false
	}
	if !a.publishedSubject(f) {
		return false
	}
	for _, clause := range strings.Split(f.Evidence.Excerpt, ";") {
		label, values, ok := strings.Cut(clause, "|")
		if h, v, hasHeader := strings.Cut(values, ":"); hasHeader {
			if tableLocatorName(h) != tableLocatorName(a.header) {
				continue
			}
			values = v
		}
		cents, exact := tableCents(values)
		if ok && tableFold(label) == tableFold(a.subject) && exact && cents == a.cents {
			return true
		}
	}
	return false
}

var singleCommaGroup = regexp.MustCompile(`^[−+-]?\s*\d{1,3},\d{3}\s*€?$`)
var usGrouping = regexp.MustCompile(`\d,\d{3}(?:,\d{3}|\.\d{2})`)
var subYearPeriod = regexp.MustCompile(`(?i)\b(?:[ts][1-4]|trimestre|semestre|janvier|février|mars|avril|mai|juin|juillet|août|septembre|octobre|novembre|décembre)\b|[0-9]{1,2}/[0-9]{1,2}`)

var rateBasis = regexp.MustCompile(`(?i)(?:/|\bpar\s+)\s*([\p{L}]+)`)

func (a tableItem) publishedSubject(f shared.SourceFact) bool {
	published := f.Label + " " + f.Money.Basis
	if a.role == "TOTAL" {
		// Distinguish both sides of a balanced budget even at the same value.
		for _, side := range []string{"dépenses", "recettes"} {
			if containsTableWords(a.subject, side) && !containsTableWords(published, side) {
				return false
			}
		}
		if tableFold(a.subject) == "total" {
			return containsTableWords(published, "total") || containsTableWords(published, "global") || containsTableWords(published, "ensemble")
		}
	}
	for _, w := range strings.Fields(tableFold(a.subject)) {
		if len(w) > 2 && !slices.Contains([]string{"total", "sous", "ensemble", "des", "une", "pour", "creation", "depenses", "recettes"}, w) && containsTableWords(published, w) {
			return true
		}
	}
	return containsTableWords(published, a.subject)
}

// A cell locator can list several rows (one balanced budget fact) followed by
// the common column. Exact parts keep a component or an adjacent year distinct.
func (a tableItem) located(e shared.PDFPassage) bool {
	cell := strings.ReplaceAll(e.Cell, " — ", " / ")
	for _, header := range []string{a.header, strings.TrimSpace(a.header + " " + a.stage)} {
		// Try each separator because the column name may itself contain a slash.
		parts := strings.Split(cell, " / ")
		for i := 1; i < len(parts); i++ {
			if tableLocatorName(strings.Join(parts[i:], " / ")) == tableLocatorName(header) && slices.ContainsFunc(parts[:i], func(v string) bool { return tableFold(v) == tableFold(a.subject) }) {
				return true
			}
		}
	}
	return false
}

func tableLocatorName(s string) string {
	return tableFold(strings.NewReplacer("€", " euro ", "%", " pourcent ", "/", " par ").Replace(s))
}

var excerptNumber = regexp.MustCompile(`[+−-]?\s*[0-9]+(?:[ ,\.][0-9]+)*\s*€?`)

func (a tableItem) printedIn(s string) bool {
	if a.decision {
		return containsTableWords(s, a.value)
	}
	for _, v := range excerptNumber.FindAllString(s, -1) {
		if n, ok := tableCents(v); ok && n == a.cents {
			return true
		}
	}
	return false
}

// A separately cited prose disposition may establish the same printed change.
// Require the full project identifier/name in that paragraph and the signed value
// in its actual citation. A coincident amount elsewhere on the page is insufficient.
func (a tableItem) proseMatch(f shared.SourceFact, region sourceRegion) bool {
	if a.role != "COMPOSANTE" && a.equivalentSubject == "" {
		return false
	}
	subject := a.subject
	if a.equivalentSubject != "" {
		subject = a.equivalentSubject
	}
	if f.Money == nil || f.Money.Role != "COMPOSANTE" || f.Money.Cents == nil || *f.Money.Cents != a.cents || a.category == "" || f.Money.Category != a.category || f.Money.Period != a.period || f.Evidence.Cell != "" {
		return false
	}
	if f.Evidence.Page != region.Page {
		return false
	}
	strip := func(s string) string {
		words := strings.Fields(tableFold(s))
		return strings.Join(slices.DeleteFunc(words, func(w string) bool { return slices.Contains([]string{"du", "de", "des", "la", "le", "l", "d"}, w) }), " ")
	}
	for _, paragraph := range strings.Split(region.text, "\n\n") {
		categoryInProse := containsTableWords(paragraph, a.category) || a.category == "AP" && containsTableWords(paragraph, "autorisation de programme") || a.category == "CP" && containsTableWords(paragraph, "crédits de paiement")
		if !categoryInProse || !a.publishedSubjectForAlias(f, subject) || !containsTableWords(strip(paragraph), strip(subject)) || !strings.Contains(canonicalQuote(paragraph), canonicalQuote(f.Evidence.Excerpt)) {
			continue
		}
		for _, m := range signedProseMoney.FindAllString(f.Evidence.Excerpt, -1) {
			v := strings.NewReplacer("moins", "-", "plus", "+", "euros", "€", "euro", "€").Replace(strings.ToLower(m))
			if n, ok := tableCents(v); ok && n == a.cents {
				return true
			}
		}
	}
	return false
}

func (a tableItem) publishedSubjectForAlias(f shared.SourceFact, subject string) bool {
	a.subject = subject
	a.role = "COMPOSANTE"
	return a.publishedSubject(f)
}

var signedProseMoney = regexp.MustCompile(`(?i)(?:moins |plus |[−+-]\s*)?[0-9][0-9 ,.]*(?:€|euros?)`)

func checkTableCoverage(regions []sourceRegion, report passageReport, facts map[string]shared.SourceFact) error {
	for _, p := range report.Passages {
		r := regions[*p.Region]
		if r.tableIssue != "" {
			return fmt.Errorf("%w: ambiguous table p%d %s", errFactCheckReview, r.Page, r.tableIssue)
		}
		for _, a := range r.table {
			if slices.ContainsFunc(p.FactIDs, func(id string) bool {
				if a.matches(facts[id]) {
					return true
				}
				if a.equivalentSubject == "" {
					return false
				}
				item := a
				item.role, item.subject = "COMPOSANTE", a.equivalentSubject
				return item.matches(facts[id])
			}) {
				continue
			}
			found := false
			for _, other := range report.Passages {
				for _, id := range other.FactIDs {
					if a.proseMatch(facts[id], regions[*other.Region]) {
						found = true
						break
					}
				}
				if found {
					break
				}
			}
			if !found {
				for _, idx := range p.Findings {
					f := report.Findings[idx]
					if f.Kind == "OMISSION" && f.Evidence != nil && f.Evidence.Page == r.Page && a.located(*f.Evidence) && a.printedIn(f.Evidence.Excerpt) {
						return fmt.Errorf("%w: reported table omission p%d L%d C%d", errFactCheckReview, r.Page, a.row, a.col)
					}
				}
				return fmt.Errorf("%w: table p%d L%d C%d (%s / %s) lacks a compatible fact", errFactCheckReview, r.Page, a.row, a.col, a.subject, a.header)
			}
		}
	}
	return nil
}
