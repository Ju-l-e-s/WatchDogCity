package main

import (
	"regexp"
	"slices"
	"strings"

	"github.com/watchdog/shared"
)

// Only a closed, legible grant decision can distinguish silence from an
// unresolved obligation. A reviewer cannot enable these exceptions itself.
type grantScope struct {
	award   string
	passage shared.PDFPassage
	first   bool
	tables  map[int]bool
}

const scopeInstructionsGrant = `
Les règles suivantes précisent les exceptions aux consignes générales de financement. Pour cet acte, relis intégralement toutes les pages en A2 et A3, y compris les conditions libres hors articles. Distingue un renvoi exprès (NOT_ESTABLISHED) du silence. NOT_STATED est permis uniquement pour une modalité secondaire non précisée par l'acte et jamais affirmée par le candidat. Cite alors l'article d'attribution dans evidence pour délimiter l'opération et explique ta recherche dans reason. Aucun matches ni finding_indexes pour ce cas. Cela n'établit ni absence d'obligation ni exclusion. Toute ambiguïté matérielle, clause omise ou page illisible reste bloquante. Pour un premier versement expressément voté, PAYMENT_MODE doit être MATCH sur le fait FINANCE correspondant (basis premier versement), sans inventer d'échéancier. Une signature préalable reste un prérequis, jamais un mode ou une date. Le montant accordé ne suffit pas à prouver un plafond. Pour STAGE, relie les faits DECISION publics.`

var awardArticle = regexp.MustCompile(`(?i)^Article (?:1|1er|premier) : D'attribuer une subvention(?: [\p{L}-]+){0,3} de [0-9 ]+(?:,[0-9]{2})? € à l'association [\p{L} '–-]{1,100}\.$`)
var advanceArticle = regexp.MustCompile(`(?i)^(?:DÉCIDE )?Article (?:1|1er|premier) : D'accorder au [\p{L} '–-]{1,100}, établissement public [\p{L} '–-]{1,80}, un (?:1er|premier) versement à valoir sur la subvention [0-9]{4}, de [0-9 ]+(?:,[0-9]{2})? €\.$`)
var adminArticle = regexp.MustCompile(`(?i)^Article [0-9]+ : (?:D'autoriser (?:Monsieur |Madame )?le Maire, ou son représentant, à signer tout acte affér[ae]nt|(?:D'imputer|De prévoir et prélever) [^.;:€]{1,130}(?:chapitre [0-9]+, article [0-9]+)(?: du budget principal [0-9]{4} de la Ville)?)\.$`)
var outstandingClause = regexp.MustCompile(`(?i)€|%|annexe|réserve|condition|subordonn|versement|paiement|acompte|échéan|rembours|décais|justific|facture|délai|sous (?:[0-9]+|huit|quinze)|avant le|après (?:le|la|réception)|au plus tard|exigible|préalable|échelonn|tranche|solde|plafond|(?:^|[^\p{L}]|ir)révis|prévision|devra|obligat|bilan|à défaut|dès (?:que|la)|sauf si|à charge de|à compter|conditionn|contrepartie|suspend|caduc|remise (?:du|des)|présentation (?:du|des)|sous peine|faute de|ne pourra|uniquement|tant que|après obtention|transmett|restitu|doit |exige|tenu de|tenue de|sous huitaine|à réception|sous quinzaine|paiement|mandatement|déblocage`)
var priorGrant = regexp.MustCompile(`(?i)^CONSIDÉRANT le montant de [0-9 ]+(?:,[0-9]{2})? € attribué au [\p{L} ,’'–-]{1,110} lors du Budget Primitif et supplémentaire [0-9]{4}$`)
var pageBoundary = regexp.MustCompile(`(?:^| )2(?: Rapport de présentation \(identité du rapporteur expurgée\)\. COPIE EXPURGÉE POUR TEST DOCUMENTAIRE - NON OFFICIELLE)?(?: |$)`)
var numberedArticle = regexp.MustCompile(`(?i)\bArticle (?:[0-9]+(?:er)?|premier) *:`)
var grantHistory = regexp.MustCompile(`(?i)VU la délibération N° *[0-9_]+ de versement d'une subvention d'équilibre`)
var signatureClause = regexp.MustCompile(`(?i)^CONSIDÉRANT que le versement de cette subvention (?:est|sera) subordonné à la signature (?:préalable )?d'une convention(?: consultable au sein (?:des services municipaux de la Ville|du service municipal Vie associative et citoyenne))?$`)
var fractionProposal = regexp.MustCompile(`(?i)^il vous est proposé de voter un (?:1er|premier) versement qui correspond à un quart du montant de la subvention qui lui a été allouée par délibération au moment du vote du Budget Primitif de l'année ([0-9]{4})\.$`)

func eligibleScope(pages []sourcePage, r *shared.PDFResult) *grantScope {
	if len(pages) < 2 || len(pages) > 3 || r.BudgetType != "DÉPENSE" || len(r.BudgetChanges)+len(r.BudgetBreakdown) > 0 {
		return nil
	}
	var text []string
	var vote *sourceVote
	for _, p := range pages {
		if p.visual || p.text == "" || strings.ContainsAny(p.text, "�\x00") {
			return nil
		}
		text = append(text, p.text)
		if p.vote != nil {
			vote = p.vote
		}
	}
	all := strings.Join(text, " ")
	if vote == nil || strings.Count(all, "VOTANTS") != 1 || strings.Count(all, "DÉCIDE") != 1 || strings.Count(all, "CONSIDÉRANT") != 1 {
		return nil
	}
	var award, prior, signature *shared.SourceFact
	var ratio string
	var articles []string
	_, operative, found := strings.Cut(all, "CONSIDÉRANT")
	if !found {
		return nil
	}
	operative, _, found = strings.Cut(operative, "VOTANTS")
	if !found {
		return nil
	}
	operative = "CONSIDÉRANT" + operative
	for _, f := range r.CriticalFacts {
		if f.Audience == "EXTRACTION" || !anchoredIn(pages, f.Evidence) || f.Evidence.Cell != "" {
			return nil
		}
		q := canonicalQuote(f.Evidence.Excerpt)
		switch {
		case f.Money != nil:
			m := f.Money
			if m.Category != "SUBVENTION" || m.Role != "MONTANT" || !exactMoney(q, *m.Cents) {
				return nil
			}
			if f.Status == "CONSTATE" && prior == nil {
				prior = &f
			} else if f.Status == "ADOPTE" && award == nil && f.Audience == "BRIEF" && (*m.Cents+50)/100 == r.BudgetImpact {
				award = &f
			} else {
				return nil
			}
		case f.Kind == "CONDITION":
			if signature != nil || !signatureClause.MatchString(q) || f.Status != "CONDITIONNEL" || f.Audience != "BRIEF" {
				return nil
			}
			signature = &f
		case adminArticle.MatchString(q):
			if outstandingClause.MatchString(q) {
				return nil
			}
			articles = append(articles, q)
		case fractionProposal.MatchString(q):
			if ratio != "" || f.Audience != "BRIEF" || !strings.Contains(strings.ToLower(f.Label), "quart") {
				return nil
			}
			ratio = q
		}
	}
	if award == nil {
		return nil
	}
	q := canonicalQuote(award.Evidence.Excerpt)
	scope := &grantScope{award: award.ID, passage: award.Evidence}
	if awardArticle.MatchString(q) && !outstandingClause.MatchString(rowAmount.ReplaceAllString(q, " ")) && prior == nil && signature != nil && signature.FinancialFactID == award.ID && ratio == "" {
		operative = strings.Replace(operative, canonicalQuote(signature.Evidence.Excerpt), " ", 1)
		all = strings.Replace(all, canonicalQuote(signature.Evidence.Excerpt), " ", 1)
	} else if advanceArticle.MatchString(q) && prior != nil && signature == nil && ratio != "" && award.Money.Basis == "premier versement" &&
		validInstalment(*prior, *award, pages) && fractionProposal.FindStringSubmatch(ratio)[1] == prior.Money.Period {
		if !priorGrant.MatchString(canonicalQuote(prior.Evidence.Excerpt)) {
			return nil
		}
		operative = strings.Replace(operative, canonicalQuote(prior.Evidence.Excerpt), " ", 1)
		scope.first = true
		all = strings.Replace(all, ratio, " ", 1)
		all = strings.Replace(all, canonicalQuote(prior.Evidence.Excerpt), " ", 1)
		all = grantHistory.ReplaceAllString(all, " ")
		all = strings.Replace(all, "OBJET : 1ER VERSEMENT DE LA SUBVENTION", "OBJET", 1)
	} else {
		return nil
	}
	// Consume all operative clauses. Never erase arbitrary candidate excerpts:
	// each removed clause must have matched an independently recognized form.
	operative = strings.Replace(operative, q, " ", 1)
	operative = strings.Replace(operative, "DÉCIDE", " ", 1)
	all = strings.Replace(all, q, " ", 1)
	for _, a := range articles {
		operative = strings.Replace(operative, a, " ", 1)
		all = strings.Replace(all, a, " ", 1)
	}
	if strings.TrimSpace(pageBoundary.ReplaceAllString(operative, " ")) != "" {
		return nil
	}
	if numberedArticle.MatchString(all) || outstandingClause.MatchString(all) || strings.Contains(all, "CONSIDÉRANT") {
		return nil
	}
	// Check all public surfaces, not just the typed financial facts.
	fields := []string{r.Title, r.Summary, r.BudgetNote}
	fields = append(fields, r.KeyPoints...)
	for _, s := range []*string{r.AnalysisData.Decision, r.AnalysisData.Contexte, r.AnalysisData.Impacts, r.AnalysisData.PointsDebattus, r.Disagreements} {
		if s != nil {
			fields = append(fields, *s)
		}
	}
	for _, f := range r.CriticalFacts {
		fields = append(fields, f.Label)
	}
	for _, s := range fields {
		s = canonicalQuote(s)
		if scope.first {
			s = instalment.ReplaceAllString(s, "")
		} else {
			s = strings.ReplaceAll(s, "Le versement est subordonné à la signature d'une convention", "")
		}
		for _, m := range rowAmount.FindAllStringSubmatch(s, -1) {
			n, e := printedCents(m[1])
			if e != nil || n != *award.Money.Cents {
				return nil
			}
		}
		s = rowAmount.ReplaceAllString(s, " ")
		if outstandingClause.MatchString(s) || transferSignal.MatchString(s) {
			return nil
		}
	}
	return scope
}

// An article can be quoted with or without the separate operative heading.
// All other characters of the complete, locally anchored article must match.
func (s *grantScope) sameAward(p *shared.PDFPassage) bool {
	if s == nil || p == nil || p.Page != s.passage.Page || p.Cell != "" {
		return false
	}
	a, b := canonicalQuote(s.passage.Excerpt), canonicalQuote(p.Excerpt)
	return b == a || b == strings.TrimPrefix(a, "DÉCIDE ")
}

func (s *grantScope) accepts(row fundingCoverageCheck) bool {
	if !s.sameAward(row.Evidence) || len(row.FindingIndexes) != 0 {
		return false
	}
	if s.tables != nil && row.Category != "DEADLINE" && row.Category != "CEILING" {
		return false
	}
	switch row.Category {
	case "PAYMENT_MODE":
		if s.first {
			return false
		}
	case "PREREQUISITES":
		if !s.first {
			return false
		}
	case "DEADLINE", "CEILING":
	default:
		return false
	}
	return row.Status == "NOT_STATED" && strings.TrimSpace(row.Reason) != "" && len(row.Matches) == 0
}

func allPagesReviewed(axes []documentAxis, n int) bool {
	seen := map[string]bool{}
	for _, a := range axes {
		if a.ID != "A2" && a.ID != "A3" {
			continue
		}
		seen[a.ID] = true
		pages := map[int]bool{}
		for _, p := range a.Pages {
			if p < 1 || p > n {
				return false
			}
			pages[p] = true
		}
		if len(pages) != n {
			return false
		}
	}
	return seen["A2"] && seen["A3"]
}

const distributionInstructions = `
Pour une répartition de premiers versements, contrôle sur toutes les pages A2 et A3, notamment les notes, tableaux et annexes. En B2 cite les pages des deux tableaux et vérifie chaque cellule, libellé, montant, sous-total et total par exercice. Toute illisibilité ou ambiguïté matérielle bloque. Pour PAYMENT_MODE relie la CONDITION de calcul du premier versement, pour PREREQUISITES celle de signature et pour STAGE la DECISION. Pour DEADLINE ou CEILING uniquement, si après lecture intégrale aucune modalité de cette catégorie n'est précisée ni affirmée, utilise NOT_STATED avec reason motivé et evidence reprenant exactement l'article d'attribution, sans matches ni finding_indexes. Le but de continuité avant un vote ne fixe pas une date de paiement. Un montant ou une fraction ne constitue pas à lui seul un plafond. Une clause présente mais omise impose MISSING. Ne déduis aucune absence d'obligation.`

var paymentLimit = regexp.MustCompile(`(?i)plafon|maximum|maximal|limite de|excéd|dépass|réduct|minoration|révisable|échéan|délai|au plus tard|à compter|sous [0-9]|avant le [0-9]|après (la|le|réception)|[0-9]+ (jours?|semaines?|mois)|(?:versé|payé|versement|paiement|mandaté)[^.;]{0,45} (?:le [0-9]|en (?:janvier|février|mars|avril|mai|juin|juillet|août|septembre|octobre|novembre|décembre)|avant|après|dès)`)

// Called only after checkMoneyInventory has reconciled both years and the rows.
func distributionScope(pages []sourcePage, r *shared.PDFResult) *grantScope {
	var article shared.PDFPassage
	tables := map[int]bool{}
	ratio := false
	for _, f := range r.CriticalFacts {
		if f.Audience == "EXTRACTION" {
			continue
		}
		if f.Kind == "DECISION" && distribution.MatchString(f.Evidence.Excerpt) && instalment.MatchString(f.Evidence.Excerpt) && anchoredIn(pages, f.Evidence) {
			if article.Page != 0 {
				return nil
			}
			article = f.Evidence
		}
		if f.Money != nil && f.Money.Category == "SUBVENTION" && f.Money.Role == "COMPOSANTE" {
			tables[f.Evidence.Page] = true
		}
		if f.Kind == "CONDITION" && fraction.MatchString(f.Evidence.Excerpt) && anchoredIn(pages, f.Evidence) {
			ratio = true
		}
	}
	if !ratio || article.Page == 0 || len(tables) < 2 {
		return nil
	}
	// Session dates and legal references are not payment terms.
	for i, p := range pages {
		if p.text == "" || p.visual && !tables[i+1] {
			return nil
		}
		if paymentLimit.MatchString(p.text) {
			return nil
		}
	}
	for _, s := range append([]string{r.Title, r.Summary, r.BudgetNote}, r.KeyPoints...) {
		if paymentLimit.MatchString(s) {
			return nil
		}
	}
	for _, v := range []*string{r.AnalysisData.Decision, r.AnalysisData.Contexte, r.AnalysisData.Impacts, r.AnalysisData.PointsDebattus, r.Disagreements} {
		if v != nil && paymentLimit.MatchString(*v) {
			return nil
		}
	}
	for _, f := range r.CriticalFacts {
		if f.Kind != "DATE" && paymentLimit.MatchString(f.Label) {
			return nil
		}
	}
	return &grantScope{passage: article, tables: tables}
}

func (s *grantScope) tablesReviewed(axes []documentAxis) bool {
	if s.tables == nil {
		return true
	}
	for _, a := range axes {
		if a.ID == "B2" {
			for page := range s.tables {
				if !slices.Contains(a.Pages, page) {
					return false
				}
			}
			return true
		}
	}
	return false
}
