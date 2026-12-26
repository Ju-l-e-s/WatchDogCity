package main

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/watchdog/shared"
)

type sourcePage struct {
	text         string
	visual       bool
	vote         *sourceVote
	footerImages []string // local only, in page object order
}

type sourceVote struct {
	total  int
	counts map[string]int
}

var voteStart = regexp.MustCompile(`VOTANTS\s*:\s*([0-9]+)\s+VOIX\b`)

const rejectionResult = `LA\s+(?:MOTION|DÉLIBÉRATION|PROPOSITION)\s+EST\s+REJETÉE`

var printedRejection = regexp.MustCompile(rejectionResult)
var voteEnd = regexp.MustCompile(`(?:` + rejectionResult + `|ADOPTÉE\s+À\s+(?:LA\s+MAJORITÉ|L['’]UNANIMITÉ))(?:\s|$)`)
var voteCell = regexp.MustCompile(`\b(Pour|Contre|Abstentions|Ne\s+participe(?:nt)?\s+pas\s+au\s+vote)\s+([0-9]+)\b`)
var strayVote = regexp.MustCompile(`[0-9]|\b(?:Pour|Contre|Abstentions|Ne\s+participe(?:nt)?)\b`)

// Require a single coherent table. Keep missing counters absent and never
// subtract non-participations from the printed number of voters.
func readVote(text string, position func(int) (float64, float64, bool)) *sourceVote {
	h, end := voteStart.FindStringSubmatchIndex(text), voteEnd.FindStringIndex(text)
	if h == nil || end == nil || end[0] <= h[1] || strings.Count(text, "VOTANTS") != 1 || strings.Count(text, "ADOPTÉE")+strings.Count(text, "REJETÉE") != 1 {
		return nil
	}
	total, err := strconv.Atoi(text[h[2]:h[3]])
	if err != nil || total < 1 || total > 60 {
		return nil
	}
	section := text[h[1]:end[0]]
	if strayVote.MatchString(voteCell.ReplaceAllString(section, "")) {
		return nil
	}
	counts := map[string]int{}
	_, prev, ok := position(h[0])
	_, bottom, valid := position(end[0])
	if !ok || !valid {
		return nil
	}
	sum := 0
	var col float64
	for _, m := range voteCell.FindAllStringSubmatchIndex(section, -1) {
		label := section[m[2]:m[3]]
		if strings.HasPrefix(label, "Ne") {
			label = "non"
		}
		n, e := strconv.Atoi(section[m[4]:m[5]])
		if _, duplicate := counts[label]; duplicate || e != nil || n > 60 {
			return nil
		}
		x, y, ok := position(h[1] + m[2])
		a, b, valid := position(h[1] + m[4])
		if !ok || !valid || !(x < a && math.Abs(y-b) <= 3 && bottom < y && y < prev) || (len(counts) > 0 && math.Abs(col-a) > 5) {
			return nil
		}
		counts[label] = n
		prev, col = y, a
		if label != "non" {
			sum += n
		}
	}
	if _, ok := counts["Pour"]; !ok || sum != total || total+counts["non"] > 60 || strings.Contains(text[end[0]:end[1]], "UNANIMITÉ") && counts["Contre"] > 0 {
		return nil
	}
	if printedRejection.MatchString(text[end[0]:end[1]]) && counts["Contre"] < counts["Pour"] {
		return nil
	}
	return &sourceVote{total, counts}
}

// nil only in builds without the embedded PDFium runtime. Once installed,
// an inventory error is blocking and never falls back to a partial reading.
var inventoryReader func(context.Context, []byte) ([]sourcePage, error)

// Run inside the extraction deadline, before spending any tokens. The
// standalone replay path uses this same preflight on its pinned PDF.
func (s *pdfSession) indexDocument(ctx context.Context, data []byte) error {
	if s == nil || !s.document || inventoryReader == nil {
		return nil
	}
	sum := digest(data)
	if s.PDFSHA256 != "" && s.PDFSHA256 != sum {
		return inventoryHold("PDF changed since inventory")
	}
	if s.inventory != nil {
		return nil
	}
	pages, err := inventoryReader(ctx, data)
	if err != nil || len(pages) == 0 {
		return inventoryHold("unreadable PDFium inventory")
	}
	n, err := documentPages(data)
	if err != nil || n != len(pages) {
		return inventoryHold("inconsistent page inventory")
	}
	s.PDFSHA256, s.inventory = sum, pages
	return nil
}

const inventoryInstructions = `
Une motion peut demander une mesure à une autre autorité. Distingue l’adoption de la motion, sa transmission décidée et l’effet demandé. Si le texte est rejeté, indique le rejet dans decision et summary, et dans un fait BRIEF CONSTATE citant le résultat imprimé. Conserve les mesures proposées au stade PROPOSE. Une simulation ou une demande ne crée pas de recette ni de dépense votée. N'invente aucun effet matériel.
Pour les votes, distingue les non-participations des abstentions. Conserve dans des faits publics sans noms de particuliers les exceptions par périmètre et leur preuve sur chaque page pertinente.
Pour un tableau de répartition par bénéficiaire, conserve chaque exercice (period) avec un TOTAL et ses COMPOSANTE reliées par total_of. Dans chaque preuve de ligne, cell reprend le libellé et excerpt le libellé suivi du montant exact. Ne rapproche pas des identités incertaines. Si un libellé change, relève pour les deux années le sous-total imprimé de sa fonction comme TOTAL (cell "Total Fonction N", total_of renvoyant aux mêmes composantes du total général dans cette fonction). Signale par un fait DISCREPANCY INCERTAIN BRIEF citant le libellé récent sur sa page : "Fonction N – « ancien libellé » en AAAA et « nouveau libellé » en BBBB. Identité commune non établie."
Sépare le plafond, les aides sollicitées et le coût net CONDITIONNEL. Pour un premier versement, distingue la référence CONSTATE et la part ADOPTE (basis "premier versement"). Cite intégralement les articles et clauses concernés.
Pour une convention de prestation, relève l’effectif et les limites du service, les obligations de continuité, le renouvellement, les échéances de suivi et les conditions de révision. Ventile le coût prévisionnel indépendamment du plan de financement. Identifie le bénéficiaire direct de chaque aide. Lie les conditions de paiement à la dépense de la collectivité, jamais à une recette sollicitée. Garde dès la brève les effectifs déterminants et les réserves au vote publié.`

var exceptionCue = regexp.MustCompile(`(?i)\b(?:ne participe(?:nt|ront|ra)? pas au vote|ne (?:prend|prennent) pas part au vote|non[- ]participations?|n'(?:a|ont) pas pris part au vote)`)
var exceptionCount = regexp.MustCompile(`(?i)(?:\b([0-9]+) non[- ]participations?\b|\bne participe(?:nt)? pas au vote *:? *([0-9]+)\b)`)
var scopedException = regexp.MustCompile(`(?i)(?:pour (?:chacune?|chaque)|par association|selon (?:les|l') ?associations?|pour les associations|pour l'association)`)
var printedVoters = regexp.MustCompile(`(?i)\b([0-9]+) votants?\b`)

func inventoryHold(reason string) error { return fmt.Errorf("%w: %s", errFactCheckReview, reason) }

// Before the single review, remove only invented zero counters, and add
// a missing public non-participation fact only for one unambiguous row.
// Never copy the names, edit a reviewed record or infer a missing count.
func projectVoteInventory(pages []sourcePage, r *shared.PDFResult) error {
	if r.SourceFacts == nil || r.SourceFacts.ProofStatus != shared.ProofStructural {
		return errFactCheckReview
	}
	n, table := soleTable(pages)
	if table == nil || !r.Vote.HasVote {
		return nil
	}
	var v *shared.SourceVote
	audience := "SITE"
	covered := false
	for _, f := range r.CriticalFacts {
		if f.Kind == "VOTE" && f.Evidence.Page == n {
			v = f.Vote
			if f.Audience == "BRIEF" {
				audience = "BRIEF"
			}
		}
		if exceptionCue.MatchString(canonicalQuote(f.Label)) {
			covered = true
		}
	}
	if v == nil {
		return nil
	}
	for key, pair := range map[string][2]**int{"Pour": {&v.For, &r.Vote.Pour}, "Contre": {&v.Against, &r.Vote.Contre}, "Abstentions": {&v.Abstain, &r.Vote.Abstention}} {
		if _, printed := table.counts[key]; !printed && *pair[0] != nil && **pair[0] == 0 && *pair[1] != nil && **pair[1] == 0 {
			*pair[0], *pair[1] = nil, nil
		}
	}
	if count := table.counts["non"]; count > 0 && !covered {
		matches := exceptionCount.FindAllString(pages[n-1].text, 2)
		if len(matches) == 1 && len(exceptionCue.FindAllString(pages[n-1].text, 2)) == 1 {
			label := fmt.Sprintf("%d non-participations au vote", count)
			if count == 1 {
				label = "1 non-participation au vote"
			}
			r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{ID: "vote_non_participation", Kind: "OTHER", Status: "CONSTATE", Audience: audience, Label: label, Evidence: shared.PDFPassage{Page: n, Excerpt: matches[0]}})
		}
	}
	// A brief reporting the vote must keep its participation caveat.
	if audience == "BRIEF" {
		for i := range r.CriticalFacts {
			f := &r.CriticalFacts[i]
			if f.Audience != "EXTRACTION" && exceptionCue.MatchString(canonicalQuote(f.Label)) && anchoredIn(pages, f.Evidence) {
				f.Audience = audience
			}
		}
	}
	if err := validateCriticalFacts(r); err != nil {
		return inventoryHold("vote projection conflicts with facts")
	}
	return checkVoteInventory(pages, r)
}

func soleTable(pages []sourcePage) (int, *sourceVote) {
	var table *sourceVote
	page, headers := 0, 0
	for i, p := range pages {
		headers += strings.Count(p.text, "VOTANTS")
		if p.vote != nil {
			table = p.vote
			page = i + 1
		}
	}
	if headers != 1 {
		return 0, nil
	}
	return page, table
}

func checkVoteInventory(pages []sourcePage, r *shared.PDFResult) error {
	page, table := soleTable(pages)
	required := map[int]bool{}
	for i, p := range pages {
		if exceptionCue.MatchString(p.text) {
			required[i+1] = scopedException.MatchString(p.text)
		}
	}
	if table != nil {
		if printedRejection.MatchString(pages[page-1].text) {
			if err := checkRejection(pages, page, r); err != nil {
				return err
			}
		}
		if !r.Vote.HasVote {
			return inventoryHold("omitted vote")
		}
		for key, actual := range map[string]*int{"Pour": r.Vote.Pour, "Contre": r.Vote.Contre, "Abstentions": r.Vote.Abstention} {
			n, present := table.counts[key]
			if present != (actual != nil) || present && *actual != n {
				return inventoryHold("vote counter differs from table")
			}
		}
	}
	if len(required) == 0 && table == nil {
		return nil
	}
	for _, f := range r.CriticalFacts {
		if f.Audience == "EXTRACTION" {
			continue
		}
		if table != nil && f.Kind == "VOTE" && f.Evidence.Page != page {
			return inventoryHold("wrong vote page")
		}
		if table != nil {
			for _, m := range printedVoters.FindAllStringSubmatch(f.Label, -1) {
				if m[1] != strconv.Itoa(table.total) {
					return inventoryHold("wrong number of voters")
				}
			}
		}
		if !exceptionCue.MatchString(canonicalQuote(f.Label)) {
			continue
		}
		e := f.Evidence
		q := canonicalQuote(e.Excerpt)
		if e.Page < 1 || e.Page > len(pages) || !exceptionCue.MatchString(q) || !strings.Contains(pages[e.Page-1].text, q) {
			return inventoryHold("unsupported non-participation")
		}
		if required[e.Page] {
			if !scopedException.MatchString(canonicalQuote(f.Label)) || !scopedException.MatchString(q) {
				continue
			}
		} else if table != nil && e.Page == page && table.counts["non"] > 0 {
			want := strconv.Itoa(table.counts["non"])
			for _, s := range []string{q, canonicalQuote(f.Label)} {
				m := exceptionCount.FindStringSubmatch(s)
				if m == nil || m[1]+m[2] != want {
					return inventoryHold("wrong non-participation count")
				}
			}
		}
		delete(required, e.Page)
	}
	if len(required) > 0 {
		return inventoryHold("missing public vote exception")
	}
	return nil
}

// Only a printed rejection establishes the outcome. A majority of votes
// against is not an independent authorization to invent the disposition.
var rejectionWord = regexp.MustCompile(`(?i)\b(?:rejet(?:ée?s?|te|s)?|repoussée?s?|refusée?s?|non[- ]adoptée?s?|pas (?:été )?adoptée?s?)(?:\P{L}|$)`)

func checkRejection(pages []sourcePage, page int, r *shared.PDFResult) error {
	if r.BudgetImpact != 0 || len(r.BudgetChanges)+len(r.BudgetBreakdown) > 0 {
		return inventoryHold("rejected proposal attributed to municipal budget")
	}
	if r.AnalysisData.Decision == nil || !rejectionWord.MatchString(*r.AnalysisData.Decision) || !rejectionWord.MatchString(r.Summary) {
		return inventoryHold("missing rejection in decision or summary")
	}
	proved := false
	for _, f := range r.CriticalFacts {
		if f.Kind == "DECISION" && f.Status == "ADOPTE" {
			return inventoryHold("rejected proposal marked adopted")
		}
		if f.Audience == "BRIEF" && f.Evidence.Page == page && printedRejection.MatchString(f.Evidence.Excerpt) &&
			anchoredIn(pages, f.Evidence) && rejectionWord.MatchString(f.Label) {
			proved = true
		}
	}
	if !proved {
		return inventoryHold("missing public rejection evidence")
	}
	return nil
}

var rowAmount = regexp.MustCompile(`(?:^|[^0-9.,+−-])([0-9]+(?: [0-9]{3})*(?:,[0-9]{2})?) *€`)
var distribution = regexp.MustCompile(`(?i)tableau de répartition`)
var fraction = regexp.MustCompile(`(?i)\bun quart du montant\b`)
var instalment = regexp.MustCompile(`(?i)\b(?:premier|1er) (?:versement|acompte)\b`)

func exactMoney(s string, cents int64) bool {
	for _, m := range rowAmount.FindAllStringSubmatch(canonicalQuote(s), -1) {
		if n, err := printedCents(m[1]); err == nil && n == cents {
			return true
		}
	}
	return false
}

// validateCriticalFacts already checks component sums, roles, periods,
// category, basis and status. Here also check distinct source cells and
// compare corresponding rows across periods, never by position alone.
func checkMoneyInventory(pages []sourcePage, r *shared.PDFResult) error {
	distributionTable, quarter := false, false
	for _, p := range pages {
		distributionTable = distributionTable || distribution.MatchString(p.text)
		quarter = quarter || fraction.MatchString(p.text)
	}
	facts := map[string]shared.SourceFact{}
	var totals, subtotals []shared.SourceFact
	var first, base *shared.SourceFact
	for _, f := range r.CriticalFacts {
		facts[f.ID] = f
		m := f.Money
		if m == nil || f.Audience == "EXTRACTION" {
			continue
		}
		if m.Category == "SUBVENTION" && m.Role == "TOTAL" {
			if functionCell.MatchString(f.Evidence.Cell) {
				subtotals = append(subtotals, f)
			} else {
				totals = append(totals, f)
			}
		}
		if m.Category == "SUBVENTION" && m.Role == "MONTANT" && quarter {
			if f.Status == "CONSTATE" {
				if base != nil {
					return inventoryHold("multiple reference amounts")
				}
				base = &f
			} else if instalment.MatchString(m.Basis + " " + f.Evidence.Excerpt) {
				if first != nil {
					return inventoryHold("multiple first instalments")
				}
				first = &f
			}
		}
	}
	if quarter && !distributionTable && first == nil && base != nil {
		return inventoryHold("missing first instalment")
	}
	if quarter && first != nil {
		if base == nil || !validInstalment(*base, *first, pages) {
			return inventoryHold("unresolved instalment and reference")
		}
	}
	if err := checkPaymentSchedule(pages, r.CriticalFacts); err != nil {
		return err
	}
	if err := checkConditionalNet(pages, r.CriticalFacts); err != nil {
		return err
	}
	if !distributionTable {
		return nil
	}
	if len(totals) == 0 {
		if quarter {
			return inventoryHold("missing distribution totals")
		}
		return nil
	}
	// Financial grants itemized by beneficiary require a complete projection.
	rows := map[int]map[string]shared.SourceFact{}
	for _, f := range totals {
		m := f.Money
		year, e := strconv.Atoi(m.Period)
		if e != nil || year < 1000 || year > 9999 || rows[year] != nil || len(m.TotalOf) == 0 || !exactMoney(f.Evidence.Excerpt, *m.Cents) {
			return inventoryHold("incomplete distribution total")
		}
		if f.Evidence.Page < 1 || f.Evidence.Page > len(pages) || (!pages[f.Evidence.Page-1].visual && !anchoredIn(pages, f.Evidence)) {
			return inventoryHold("unlocated distribution total")
		}
		rows[year] = map[string]shared.SourceFact{}
		for _, id := range m.TotalOf {
			part := facts[id]
			cell := strings.ToLower(canonicalQuote(part.Evidence.Cell))
			if part.Evidence.Page < 1 || part.Evidence.Page > len(pages) {
				return inventoryHold("invalid distribution page")
			}
			if !pages[part.Evidence.Page-1].visual && !anchoredIn(pages, part.Evidence) {
				return inventoryHold("unlocated distribution row")
			}
			if part.Money == nil || part.Money.Role != "COMPOSANTE" || part.Audience == "EXTRACTION" || cell == "" || len(rowAmount.FindAllString(part.Evidence.Excerpt, 2)) != 1 || !strings.HasPrefix(strings.ToLower(canonicalQuote(part.Evidence.Excerpt)), cell+" ") || !exactMoney(part.Evidence.Excerpt, *part.Money.Cents) {
				return inventoryHold("missing row or cell evidence")
			}
			if _, exists := rows[year][cell]; exists {
				return inventoryHold("duplicate distribution row")
			}
			rows[year][cell] = part
		}
	}
	if quarter {
		if len(rows) != 2 {
			return inventoryHold("missing reference table")
		}
		for year, prior := range rows {
			current, ok := rows[year+1]
			if !ok {
				continue
			}
			if len(current) != len(prior) {
				return inventoryHold("different table sizes")
			}
			for key, row := range prior {
				if v, ok := current[key]; ok && !quarterOf(*row.Money.Cents, *v.Money.Cents) {
					return inventoryHold("inconsistent distribution row")
				}
			}
			return checkFunctions(pages, r.CriticalFacts, subtotals, prior, current, year)
		}
		return inventoryHold("nonconsecutive reference periods")
	}
	return nil
}

var priorParty = regexp.MustCompile(`(?i)attribué au (.+?) lors du budget`)
var currentParty = regexp.MustCompile(`(?i)accorder au (.+?), établissement public`)

func validInstalment(base, first shared.SourceFact, pages []sourcePage) bool {
	year, err := strconv.Atoi(base.Money.Period)
	if err != nil || year < 1000 || year > 9998 || first.Money.Period != strconv.Itoa(year+1) || *first.Money.Cents <= 0 || *base.Money.Cents != 4*(*first.Money.Cents) {
		return false
	}
	for _, f := range []shared.SourceFact{base, first} {
		q := canonicalQuote(f.Evidence.Excerpt)
		if !anchoredIn(pages, f.Evidence) || !strings.Contains(q, f.Money.Period) || !exactMoney(q, *f.Money.Cents) {
			return false
		}
	}
	a, b := priorParty.FindStringSubmatch(canonicalQuote(base.Evidence.Excerpt)), currentParty.FindStringSubmatch(canonicalQuote(first.Evidence.Excerpt))
	return a != nil && b != nil && strings.EqualFold(strings.ReplaceAll(a[1], ", ", " "), b[1])
}

func anchoredIn(pages []sourcePage, p shared.PDFPassage) bool {
	q := canonicalQuote(p.Excerpt)
	return p.Page >= 1 && p.Page <= len(pages) && q != "" && strings.Contains(pages[p.Page-1].text, q)
}

// A percentage and the balance are different obligations. Neither can
// discharge the other, or be linked to an unrelated projected receipt.
var stagedPayments = regexp.MustCompile(`(?i)\b(?:paiement|règlement|versement) (?:s'effectuera|sera effectué|se fera) en (?:deux|2) (?:versements|fois)`)
var percentage = regexp.MustCompile(`(?:^|[^0-9.,])([0-9]+) *%`)
var firstPayment = regexp.MustCompile(`(?i)\bpremier versement de ([0-9]{1,2}) *%[^;.]{0,180}?\b(janvier|février|mars|avril|mai|juin|juillet|août|septembre|octobre|novembre|décembre) ([0-9]{4})[^;.]{0,95}facture`)
var balancePayment = regexp.MustCompile(`(?i)\bversement du solde [^.;]{1,450}`)

func checkPaymentSchedule(pages []sourcePage, facts []shared.SourceFact) error {
	_, err := scheduledExpense(pages, facts)
	return err
}

// Only the principal of a fully anchored schedule can qualify as a service
// expense. A requested subsidy or net cost on the same page cannot replace it.
func scheduledExpense(pages []sourcePage, facts []shared.SourceFact) (string, error) {
	var principal string
	for i, p := range pages {
		if !stagedPayments.MatchString(p.text) {
			continue
		}
		first, balance := firstPayment.FindStringSubmatch(p.text), balancePayment.FindString(p.text)
		if first == nil || balance == "" {
			continue
		} // Unknown structure stays with full semantic review.
		var start, end string
		for _, f := range facts {
			if f.Kind != "CONDITION" || f.Status != "CONDITIONNEL" || f.Audience == "EXTRACTION" || f.Evidence.Page != i+1 || !anchoredIn(pages, f.Evidence) {
				continue
			}
			q, label := canonicalQuote(f.Evidence.Excerpt), strings.ToLower(canonicalQuote(f.Label))
			rates := percentage.FindAllStringSubmatch(label, 2)
			if strings.Contains(q, first[0]) && len(rates) == 1 && rates[0][1] == first[1] && strings.Contains(label, strings.ToLower(first[2])+" "+first[3]) && strings.Contains(label, "facture") {
				start = f.FinancialFactID
			}
			if strings.Contains(q, balance) && strings.Contains(label, "solde") {
				ok := true
				for _, word := range []string{"facture", "bilan financier", "définitif", "dépenses", "recettes", first[3]} {
					if strings.Contains(strings.ToLower(balance), word) && !strings.Contains(label, word) {
						ok = false
					}
				}
				if ok {
					end = f.FinancialFactID
				}
			}
		}
		if start == "" || start != end {
			return "", inventoryHold("two payment conditions missing or unlinked")
		}
		linked := false
		for _, f := range facts {
			if f.ID == start && f.Money != nil && f.Audience != "EXTRACTION" && f.Money.Category != "RECETTE" && f.Status != "CONSTATE" &&
				(f.Money.Role == "PLAFOND" || f.Money.Role == "MONTANT") && anchoredIn(pages, f.Evidence) && exactMoney(f.Evidence.Excerpt, *f.Money.Cents) {
				linked = true
				if f.Money.Category == "DEPENSE" && f.Money.Role == "PLAFOND" && (f.Status == "PREVU" || f.Status == "ADOPTE") {
					if principal != "" && principal != start {
						return "", inventoryHold("ambiguous schedule")
					}
					principal = start
				}
			}
		}
		if !linked {
			return "", inventoryHold("payment schedule lacks a supported principal")
		}
	}
	return principal, nil
}

// A projection net of a requested grant is not the voted spending ceiling.
// Only attempt the subtraction when all three roles occur in one passage
// and each can be bound to one amount. Other formulas need semantic review.
var requestedAid = regexp.MustCompile(`(?i)\bsollicite\b[^.;€]{1,140}€`)
var conditionalNet = regexp.MustCompile(`(?i)sous réserve [^€]{1,240}?(?:coût|reste à charge)(?: prévisionnel)? net\b[^.;€]{1,90}€`)
var spendingCap = regexp.MustCompile(`(?i)\bplafond (?:de |fixé à )[0-9 ,]+€`)

func checkConditionalNet(pages []sourcePage, facts []shared.SourceFact) error {
	for i, p := range pages {
		net := conditionalNet.FindAllString(p.text, 2)
		if len(net) != 1 {
			continue
		}
		aid, cap := requestedAid.FindAllString(p.text, 2), spendingCap.FindAllString(p.text, 2)
		if len(aid) != 1 || len(cap) != 1 {
			continue
		}
		var values [3]int64
		for j, excerpt := range []string{cap[0], aid[0], net[0]} {
			amounts := rowAmount.FindAllStringSubmatch(excerpt, 2)
			if len(amounts) != 1 {
				return inventoryHold("unresolved conditional amount")
			}
			n, err := printedCents(amounts[0][1])
			if err != nil || n < 0 {
				return inventoryHold("invalid conditional amount")
			}
			values[j] = n
			found := false
			for _, f := range facts {
				m := f.Money
				if m == nil || *m.Cents != n || f.Audience == "EXTRACTION" || !anchoredIn(pages, f.Evidence) || !exactMoney(f.Evidence.Excerpt, n) {
					continue
				}
				switch j {
				case 0:
					found = m.Role == "PLAFOND" && m.Category != "RECETTE" && f.Status != "PAYE"
				case 1:
					found = m.Role == "MONTANT" && (m.Category == "SUBVENTION" || m.Category == "RECETTE") && (f.Status == "PREVU" || f.Status == "CONDITIONNEL" || f.Status == "PROPOSE") && strings.Contains(strings.ToLower(f.Label), "sollicit")
				case 2:
					found = m.Role == "MONTANT" && m.Category != "RECETTE" && f.Status == "CONDITIONNEL" && f.Evidence.Page == i+1 && strings.Contains(canonicalQuote(f.Evidence.Excerpt), excerpt) && strings.Contains(strings.ToLower(f.Label), "net")
				}
				if found {
					break
				}
			}
			if !found {
				return inventoryHold("missing ceiling, requested aid or conditional net")
			}
		}
		if values[0]-values[1] != values[2] {
			return inventoryHold("conditional net differs from ceiling minus aid")
		}
	}
	return nil
}

// On a new extraction only, project an independently corroborated session
// date before the review. Do not equate it with an effective or payment date.
const sessionDay = "(" + dayNumber + " " + monthName + " 20[0-9]{2})"

var sessionHeader = regexp.MustCompile("(?i)SÉANCE DU " + sessionDay + "\\b")
var deliberatedOn = regexp.MustCompile("(?i)Fait et délibéré le " + sessionDay + "\\b")

func projectSessionDate(pages []sourcePage, r *shared.PDFResult) error {
	page, table := soleTable(pages)
	if table == nil || !r.Vote.HasVote {
		return nil
	}
	heads := sessionHeader.FindAllStringSubmatch(pages[0].text, -1)
	dates := deliberatedOn.FindAllStringSubmatch(pages[page-1].text, 2)
	if len(heads) == 0 || len(dates) != 1 {
		return nil
	}
	day := strings.ToLower(dates[0][1])
	for _, head := range heads {
		if !strings.EqualFold(head[1], day) {
			return inventoryHold("conflicting session dates")
		}
	}
	for _, f := range r.CriticalFacts {
		if f.Kind == "DATE" && f.Audience != "EXTRACTION" && strings.Contains(dateText(f.Label), dateText(day)) && anchoredIn(pages, f.Evidence) {
			return nil
		}
	}
	r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{ID: "session_date", Kind: "DATE", Status: "CONSTATE", Audience: "SITE", Label: "Séance du " + day, Evidence: shared.PDFPassage{Page: page, Excerpt: dates[0][0]}})
	return nil
}
