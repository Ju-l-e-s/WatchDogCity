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

// Use the full public tuple as the join key so neither a second identifier
// nor a separately editable project name can drift from the reviewed fact.
func ValidateChangeEvidence(changes []BudgetChange, facts []SourceFact) error {
	used := make(map[string]bool)
	for i, c := range changes {
		var id string
		for _, f := range facts {
			m := f.Money
			if f.Kind != "FINANCE" || m == nil || m.Cents == nil || f.Audience == "EXTRACTION" ||
				(f.Status != "ADOPTE" && f.Status != "AUTORISE") ||
				(m.Role != "TOTAL" && m.Role != "COMPOSANTE" && m.Role != "MONTANT") ||
				(c.Scope != "AP" && c.Scope != "CP") || m.Category != c.Scope ||
				m.Period != c.Period || f.Label != c.Label || strings.TrimSpace(m.Basis) != "" ||
				c.Amount <= 0 || *m.Cents%100 != 0 {
				continue
			}
			euros := *m.Cents / 100
			if c.Direction == "BAISSE" {
				euros = -euros
			}
			if euros != c.Amount || !explicitChange(f.Evidence, c) {
				continue
			}
			if id != "" {
				return fmt.Errorf("budget_changes[%d]: ambiguous variation", i)
			}
			id = f.ID
		}
		if id == "" || used[id] {
			return fmt.Errorf("budget_changes[%d]: missing or reused explicit variation", i)
		}
		used[id] = true
	}
	return nil
}
