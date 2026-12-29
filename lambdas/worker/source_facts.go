package main

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"strings"

	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

const sourceFactsInstructions = `
critical_facts contient les faits essentiels, chacun avec un identifiant unique, un libellé autonome et sa preuve. Les libellés sont publiés tels quels. Inclus valeurs, effectifs, dates et réserves nécessaires. Go ajoute les montants, unités et périodes structurés au libellé.
- BRIEF dès la brève (au moins une DECISION, montant déterminant, période et réserves indispensables), ARTICLE dès l'article, SITE pour les autres faits publics, EXTRACTION pour les éléments de contrôle. Pour chaque effet concret documenté, y compris en annexe, donne un fait public IMPACT avec son stade, son public et ses conditions. Réserve CIVIC_SCOPE aux dispositifs concernant largement les habitants. Si le texte exclut expressément un effet, cite cette exclusion et sa portée en IMPACT. Si le texte est muet, omets le fait. N'affirme jamais une absence par défaut.
- DISAGREEMENT décrit uniquement une position exprimée et citée. EXECUTION distingue travaux, signature et paiement sur preuves propres. CONDITION conserve les clauses matérielles, notamment déclencheur, pièces, délais et point de départ. Relie chaque condition financière au bon montant par financial_fact_id.
- FINANCE indique le référent, money.cents signé et exact en centimes, basis pour l'unité ou l'assiette, period pour la période. Sépare les composantes et les totaux imprimés. total_of uniquement pour une partition exhaustive homogène sans écart. Ne double pas une variation équilibrée en recettes et dépenses. Pour un barème voté, relève une fois chaque cellule de prix, même répétée, avec category et role TARIF, unité dans basis, bornes dans label et audience publique.
- DISCREPANCY signale une divergence interne, avec ses valeurs et colonnes. Si une différence avant/après contredit l'ajustement imprimé dans la même ligne, fournis comparison avec les trois valeurs imprimées. Le texte public indiquera aussi l'écart calculé. Ne corrige aucune colonne, ne donne aucune cause non documentée. Si les valeurs sont illisibles, signale l'incertitude sans les inventer. Préserve aussi les totaux tels qu'imprimés comme faits distincts.
- Chaque fait a une preuve avec le numéro physique de page (première page = 1), un passage du PDF et, pour un tableau, le repère ligne et colonne dans cell. Pour une cellule illisible, cite le libellé lisible et identifie la cellule. Ne simule pas de citation. Si un fait essentiel ne peut être établi, signale l'incertitude explicitement. Seuls FINANCE et DISCREPANCY peuvent utiliser respectivement money et comparison.
- Avant de terminer critical_facts, relis les articles et complète les faits publics manquants :
  * Calendrier même soumis à avis : un fait DATE par public. Dans label, recopie la liste complète des jours et mois avec l'année. Ni le nombre de jours ni la citation ne remplacent cette liste.
  * Deux périodes ayant la même fin mais des débuts différents exigent deux faits DATE. Nomme chaque phase avec ses propres dates dans label. Distingue ouverture au public et préparation.
  * Exonérations : un fait CONDITION par règle avec ses exceptions. Conserve partout les bornes incluses ou exclues. Les bénéficiaires et leurs conditions doivent rester ensemble.
`

var sourceFactKinds = []string{"DECISION", "EXECUTION", "FINANCE", "CONDITION", "DATE", "VOTE", "IMPACT", "CIVIC_SCOPE", "DISAGREEMENT", "DISCREPANCY", "OTHER"}
var sourceFactAudiences = []string{"EXTRACTION", "SITE", "ARTICLE", "BRIEF"}
var sourceFactStatuses = []string{"PROPOSE", "ADOPTE", "AUTORISE", "ENGAGE", "SIGNE", "PREVU", "CONDITIONNEL", "REALISE", "PAYE", "RECU", "CONSTATE", "INCERTAIN"}
var sourceMoneyCategories = []string{"AP", "CP", "INVESTISSEMENT", "FONCTIONNEMENT", "SUBVENTION", "DEPENSE", "RECETTE", "CAUTION", "TARIF", "COUT_ELIGIBLE", "AUTRE"}
var sourceMoneyRoles = []string{"TOTAL", "COMPOSANTE", "PLAFOND", "TARIF", "MONTANT"}
var sourceFactID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,48}$`)

func schemaEnum(values []string) *genai.Schema {
	return &genai.Schema{Type: genai.TypeString, Format: "enum", Enum: values}
}

func passageSchema() *genai.Schema {
	return &genai.Schema{Type: genai.TypeObject, Required: []string{"page", "excerpt"}, Properties: map[string]*genai.Schema{
		"page": {Type: genai.TypeInteger}, "excerpt": {Type: genai.TypeString}, "cell": {Type: genai.TypeString},
	}}
}

func criticalFactsSchema() *genai.Schema {
	return &genai.Schema{Type: genai.TypeArray, Items: &genai.Schema{Type: genai.TypeObject,
		Required: []string{"id", "kind", "audience", "label", "status", "evidence"},
		Properties: map[string]*genai.Schema{
			"id": {Type: genai.TypeString}, "kind": schemaEnum(sourceFactKinds), "audience": schemaEnum(sourceFactAudiences),
			"label": {Type: genai.TypeString}, "status": schemaEnum(sourceFactStatuses), "evidence": passageSchema(),
			"money": {Type: genai.TypeObject, Required: []string{"cents", "category", "role"}, Properties: map[string]*genai.Schema{
				"cents":    {Type: genai.TypeInteger, Format: "int64"},
				"category": schemaEnum(sourceMoneyCategories), "role": schemaEnum(sourceMoneyRoles),
				"basis": {Type: genai.TypeString}, "period": {Type: genai.TypeString},
				"total_of": {Type: genai.TypeArray, Items: &genai.Schema{Type: genai.TypeString}},
			}},
			"vote": {Type: genai.TypeObject, Required: []string{"for", "against", "abstain"}, Properties: map[string]*genai.Schema{
				"for": {Type: genai.TypeInteger, Nullable: ptrBool(true)}, "against": {Type: genai.TypeInteger, Nullable: ptrBool(true)},
				"abstain": {Type: genai.TypeInteger, Nullable: ptrBool(true)},
			}},
			"comparison": {Type: genai.TypeObject, Required: []string{"before_cents", "after_cents", "printed_delta_cents"}, Properties: map[string]*genai.Schema{
				"before_cents": {Type: genai.TypeInteger, Format: "int64"}, "after_cents": {Type: genai.TypeInteger, Format: "int64"},
				"printed_delta_cents": {Type: genai.TypeInteger, Format: "int64"},
			}},
		},
	}}
}

func deliberationFactsSchema() *genai.Schema {
	schema := criticalFactsSchema()
	schema.Items.Properties["financial_fact_id"] = &genai.Schema{Type: genai.TypeString}
	return schema
}

func digest(data []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func validPassage(p shared.PDFPassage) bool {
	return p.Page > 0 && strings.TrimSpace(p.Excerpt) != "" && len(p.Excerpt) <= 1600 && len(p.Cell) <= 360
}

func validCents(c *int64) bool {
	// Keeps subtraction and the sum of all components safe in int64.
	const limit int64 = 1_000_000_000_000_000
	return c != nil && *c >= -limit && *c <= limit
}

func isCredit(category string) bool {
	return category == "AP" || category == "CP"
}

func validMoneyStage(category, role, stage string) bool {
	switch stage {
	case "PAYE", "RECU":
		return !isCredit(category) && role != "PLAFOND"
	case "REALISE":
		return !isCredit(category)
	}
	return true
}

func containsValue(values []string, value string) bool {
	for _, v := range values {
		if value == v {
			return true
		}
	}
	return false
}

func sameCount(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func validateCriticalFacts(r *GeminiResult) error {
	return validateFacts(r, r.SourceFacts == nil || r.SourceFacts.Version != shared.DocumentReviewVersion)
}

const maxSourceFacts = 100

func validateFacts(r *GeminiResult, legacy bool) error {
	if len(r.CriticalFacts) == 0 || len(r.CriticalFacts) > maxSourceFacts {
		return fmt.Errorf("critical_facts requires 1–%d facts", maxSourceFacts)
	}
	byID := make(map[string]*shared.SourceFact, len(r.CriticalFacts))
	var decisions, publicDecisions, votes int
	for i := range r.CriticalFacts {
		f := &r.CriticalFacts[i]
		if !sourceFactID.MatchString(f.ID) || byID[f.ID] != nil || !validPassage(f.Evidence) ||
			strings.TrimSpace(f.Label) == "" || len(f.Label) > 540 || !containsValue(sourceFactKinds, f.Kind) ||
			!containsValue(sourceFactAudiences, f.Audience) || (legacy || f.Status != "") && !containsValue(sourceFactStatuses, f.Status) {
			return fmt.Errorf("critical_facts: invalid ID, classification or passage for %q", f.ID)
		}
		if (f.Money != nil) != (f.Kind == "FINANCE") || (f.Vote != nil) != (f.Kind == "VOTE") ||
			(f.Comparison != nil && f.Kind != "DISCREPANCY") {
			return fmt.Errorf("critical_facts %q: structured details do not match kind", f.ID)
		}
		if f.Kind == "DECISION" {
			decisions++
			if f.Audience == "BRIEF" {
				publicDecisions++
			}
		}
		if m := f.Money; m != nil {
			if !validCents(m.Cents) || !containsValue(sourceMoneyCategories, m.Category) || !containsValue(sourceMoneyRoles, m.Role) ||
				len(m.Basis) > 160 || len(m.Period) > 160 || len(m.TotalOf) > maxSourceFacts ||
				(m.Role == "TARIF" && strings.TrimSpace(m.Basis) == "") {
				return fmt.Errorf("critical_facts %q: invalid financial amount, unit or stage", f.ID)
			}
			if !validMoneyStage(m.Category, m.Role, f.Status) {
				return fmt.Errorf("%w: critical_facts %q: incompatible financial stage", errFactCheckReview, f.ID)
			}
		}
		if v := f.Vote; v != nil {
			votes++
			nonUnanimous := (v.Against != nil && *v.Against > 0) || (v.Abstain != nil && *v.Abstain > 0)
			if !r.Vote.HasVote || !sameCount(v.For, r.Vote.Pour) ||
				!sameCount(v.Against, r.Vote.Contre) || !sameCount(v.Abstain, r.Vote.Abstention) {
				return fmt.Errorf("critical_facts %q: vote differs from public vote", f.ID)
			}
			switch {
			case nonUnanimous:
				f.Audience = "BRIEF"
			case f.Audience == "EXTRACTION":
				f.Audience = "SITE"
			}
		}
		if c := f.Comparison; c != nil {
			if f.Audience == "EXTRACTION" || !validCents(c.Before) || !validCents(c.After) || !validCents(c.Printed) ||
				*c.After-*c.Before == *c.Printed || strings.TrimSpace(f.Evidence.Cell) == "" {
				return fmt.Errorf("critical_facts %q: invalid documentary discrepancy", f.ID)
			}
		} else if f.Kind == "DISCREPANCY" && f.Status != "INCERTAIN" {
			return fmt.Errorf("%w: critical_facts %q: documentary discrepancy asserted without comparable values", errFactCheckReview, f.ID)
		}
		byID[f.ID] = f
	}
	if r.Vote.HasVote && votes != 1 {
		return fmt.Errorf("critical_facts: exactly one fact per documented vote required")
	}
	if publicDecisions == 0 {
		if decisions != 1 {
			return fmt.Errorf("%w: critical_facts: diffusion level requires an identifiable main decision", errFactCheckReview)
		}
		for i := range r.CriticalFacts {
			if r.CriticalFacts[i].Kind == "DECISION" {
				r.CriticalFacts[i].Audience = "BRIEF"
			}
		}
	}
	for i := range r.CriticalFacts {
		f := &r.CriticalFacts[i]
		if f.FinancialFactID != "" {
			amount := byID[f.FinancialFactID]
			if (!containsValue(clauseKinds, f.Kind) || legacy && f.Kind != "CONDITION") || amount == nil || amount.Money == nil {
				return fmt.Errorf("critical_facts %q: financial_fact_id must link a clause to an existing amount", f.ID)
			}
			if f.Audience == "EXTRACTION" {
				f.Audience = "SITE"
			}
			if amount.Audience == "EXTRACTION" {
				amount.Audience = "SITE"
			}
		}
		m := f.Money
		if m == nil || len(m.TotalOf) == 0 {
			continue
		}
		if m.Role != "TOTAL" {
			return fmt.Errorf("critical_facts %q: only totals can have components", f.ID)
		}
		seen := make(map[string]bool, len(m.TotalOf))
		var sum int64
		for _, id := range m.TotalOf {
			part := byID[id]
			if seen[id] || part == nil || part.Money == nil || part.Money.Role != "COMPOSANTE" || m.Category != part.Money.Category ||
				m.Period != part.Money.Period || m.Basis != part.Money.Basis || f.Status != part.Status {
				return fmt.Errorf("critical_facts %q: duplicate or incomparable component %q", f.ID, id)
			}
			seen[id] = true
			sum += *part.Money.Cents
		}
		if sum != *m.Cents {
			return fmt.Errorf("critical_facts %q: components do not match the stated total", f.ID)
		}
	}
	return nil
}

// Restore a missing count only when the entire noun phrase (including any
// date or qualifier) matches. Never copy a free-form passage into the label.
// This changes the candidate before review, never a stored or approved fact.
var countLabel = regexp.MustCompile(`(?i)^nombre(?: total)? (?:de |d')(.+)$`)
var countQuote = regexp.MustCompile(`^([0-9]{1,3}(?: [0-9]{3})*|[0-9]+) (.+)$`)

func projectCounts(facts []shared.SourceFact) {
	for i := range facts {
		f := &facts[i]
		if f.Money != nil || f.Vote != nil || f.Comparison != nil || f.Evidence.Cell != "" {
			continue
		}
		label := countLabel.FindStringSubmatch(strings.TrimSuffix(canonicalQuote(f.Label), "."))
		if label == nil {
			continue
		}
		quote := countQuote.FindStringSubmatch(strings.TrimSuffix(canonicalQuote(f.Evidence.Excerpt), "."))
		if quote != nil && strings.EqualFold(label[1], quote[2]) {
			f.Label = strings.TrimSuffix(strings.TrimSpace(f.Label), ".") + " : " + quote[1]
		}
	}
}
