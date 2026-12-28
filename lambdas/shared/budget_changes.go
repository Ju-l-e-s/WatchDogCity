package shared

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// A limit or an annual amount cannot support a change. Require a directional
// expression immediately attached to the amount, or a signed adjustment cell.
// This is a necessary check on the supplied evidence. PDF review is still
// responsible for its authenticity, the column headings and the operation.
var changeAmount = regexp.MustCompile(`(?:^|[^\p{L}\p{N}])((?:hausse|augmentation|majoration|augmentée?|majorée?|baisse|diminution|minoration|diminuée?|minorée?)(?: de)?|moins|plus|[+−-]) *([0-9]+|[0-9]{1,3}(?: [0-9]{3})+|[0-9]{1,3}(?:,[0-9]{3})+)(?:[.,]00)? *(?:€|euros?\b)`)
var revisionVerb = regexp.MustCompile(`(?i)révis|ajust|modifi`)
var adjustmentColumn = regexp.MustCompile(`(?i)ajustement|variation|écart|évolution|modification|révision`)
var limitOrDenial = regexp.MustCompile(`(?i)plafond|limite|maximum|au plus|au moins|\bpas\b|\bsans\b|\baucun`)

func explicitChange(p PDFPassage, c BudgetChange) bool {
	text := strings.Join(strings.Fields(p.Excerpt), " ")
	if p.Page <= 0 || limitOrDenial.MatchString(text+" "+p.Cell) {
		return false
	}
	hits := changeAmount.FindAllStringSubmatch(strings.ToLower(text), 2)
	if len(hits) != 1 {
		return false
	}
	sign, number := strings.TrimSuffix(hits[0][1], " de"), hits[0][2]
	if (sign == "plus" || sign == "moins") && !revisionVerb.MatchString(text) {
		return false
	}
	if strings.NewReplacer(" ", "", ",", "").Replace(number) != strconv.FormatInt(c.Amount, 10) {
		return false
	}
	if sign == "+" || sign == "-" || sign == "−" {
		if !adjustmentColumn.MatchString(p.Cell) {
			return false
		}
	}
	switch sign {
	case "baisse", "diminution", "minoration", "diminué", "diminuée", "minoré", "minorée", "moins", "−", "-":
		return c.Direction == "BAISSE"
	default:
		return c.Direction == "HAUSSE"
	}
}

// A change is a view of one signed fact, never a second model assertion.
// Keep unsupported projections out of the indicator, not out of the facts.
func ProjectChanges(facts []SourceFact) []BudgetChange {
	changes := []BudgetChange{}
	for _, f := range facts {
		m := f.Money
		if f.ID == "" || f.Kind != "FINANCE" || m == nil || m.Cents == nil || f.Audience == "EXTRACTION" ||
			(f.Status != "ADOPTE" && f.Status != "AUTORISE") ||
			(m.Role != "TOTAL" && m.Role != "COMPOSANTE" && m.Role != "MONTANT") ||
			(m.Category != "AP" && m.Category != "CP") || strings.TrimSpace(m.Basis) != "" ||
			*m.Cents == 0 || *m.Cents%100 != 0 {
			continue
		}
		c := BudgetChange{Scope: m.Category, Label: f.Label, Period: m.Period, Amount: *m.Cents / 100, Direction: "HAUSSE"}
		if c.Amount < 0 {
			c.Amount, c.Direction = -c.Amount, "BAISSE"
		}
		if explicitChange(f.Evidence, c) {
			changes = append(changes, c)
		}
	}
	return changes
}

// Historical records may contain only a subset. Each published tuple must
// still have one unique source, checked again by the Validator.
func ValidateChangeEvidence(changes []BudgetChange, facts []SourceFact) error {
	counts := map[BudgetChange]int{}
	for _, c := range ProjectChanges(facts) {
		counts[c]++
	}
	for i, c := range changes {
		if counts[c] > 1 {
			return fmt.Errorf("budget_changes[%d]: ambiguous variation", i)
		}
		if counts[c] != 1 {
			return fmt.Errorf("budget_changes[%d]: missing or reused explicit variation", i)
		}
		delete(counts, c)
	}
	return nil
}
