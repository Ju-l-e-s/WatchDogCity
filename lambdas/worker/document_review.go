package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/ledongthuc/pdf"
	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

// The transport supplies the actual model, completion status and request
// identity, never values echoed by a model inside its verdict.
type documentRequest struct {
	Schema                  *genai.Schema
	Model, Revision, Prompt string
	PDF                     []byte
}
type documentReply struct {
	Model, Revision, JSON string
	Complete              bool
}
type documentReviewer func(context.Context, documentRequest) (documentReply, error)

const documentInstructions = `
Contrat v3. checked_fields couvre exactement les clés de candidate. Les chemins sont relatifs à candidate.
Vérifie aussi detail et brief contre le PDF. Contrôle les niveaux BRIEF (dès la brève), ARTICLE et SITE.
Le thème est un classement éditorial. Vérifie sa cohérence avec la décision, sans en déduire une importance. DÉPENSE indique le sens pour la ville au stade documenté. Un compteur null ne vaut pas zéro. « Néant » est un marqueur d'affichage sans impact citoyen renseigné. Recherche tout effet matériel omis, même environnemental. Une imputation comptable ne suffit pas.
Rends exactement six axes avec id, status, pages physiques, facts (identifiants contrôlés), reason (une phrase). Couvre chaque fait sur sa page au moins une fois. Toute objection doit aussi figurer dans findings avec sa preuve selon les règles ci-dessus. Rends financial_checks même vide.
A1 dispositif, bénéficiaires, stade et vote
A2 clauses, délais, conditions et liens
A3 omissions déterminantes recherchées indépendamment dans l'exposé, le dispositif et les annexes
B1 formulations et portée des rendus
B2 contrôles financiers et imputation
B3 cohérence entre champs, formats, tableaux et annexes.`

// Only applied to new requests. The offline bench also reproduces the frozen
// pre-policy revisions, whose receipts are never transferable.
const materialPolicy = `
Le document fourni est une copie expurgée. Ne reconstitue aucune identité masquée.
Pour A3, explique pour chaque omission ce qui change concrètement pour le public, la collectivité ou le bénéficiaire si le fait manque. Vérifie toujours décision, vote et exceptions, accès au service et urgences, bénéficiaires, moyens et continuité, obligations opposables, portée, financement, durée, dates, pièces, échéances et réserves. Une fréquence de réunion, une composition de comité ou un circuit interne sans effet sur ces points ne constitue pas à lui seul une omission. Tout détail affirmé doit rester exact.
Pour B3, distingue l'incertitude de la source de l'exactitude de son compte rendu. Si les deux versions sont fidèlement citées sans arbitrage et qu'aucune conclusion ne dépend de leur équivalence, utilise SOURCE_AMBIGUITY/DISCLOSED et vérifie le fait DISCREPANCY. Laisse l'axe OK seulement si le compte rendu est sûr. Toute incertitude matérielle résiduelle reste bloquante.
Ne présume aucune identité entre deux libellés différents. Contrôle chaque tableau pour son propre exercice, y compris les exceptions au vote. N'attribue jamais un versement ou une exception par analogie.`

var axisIDs = []string{"A1", "A2", "A3", "B1", "B2", "B3"}

type documentAxis struct {
	ID     string   `json:"id"`
	Status string   `json:"status"`
	Reason string   `json:"reason"`
	Pages  []int    `json:"pages"`
	Facts  []string `json:"facts"`
}
type documentReport struct {
	factCheckResult
	Axes []documentAxis `json:"axes"`
}

func documentSchema() *genai.Schema {
	schema := fundingFactCheckSchema()
	schema.Properties["checked_fields"] = &genai.Schema{Type: genai.TypeArray, Items: schemaEnum(documentFields(factCheckFields))}
	schema.Properties["axes"] = &genai.Schema{Type: genai.TypeArray, Items: &genai.Schema{Type: genai.TypeObject,
		Required: []string{"id", "status", "pages", "facts", "reason"}, Properties: map[string]*genai.Schema{
			"id": schemaEnum(axisIDs), "status": schemaEnum([]string{"OK", "ERREUR", "OMISSION", "INCERTAIN"}),
			"reason": {Type: genai.TypeString}, "pages": {Type: genai.TypeArray, Items: &genai.Schema{Type: genai.TypeInteger}},
			"facts": {Type: genai.TypeArray, Items: &genai.Schema{Type: genai.TypeString}},
		}}}
	schema.Required = append(schema.Required, "axes", "financial_checks")
	return schema
}

func (s *pdfSession) geminiReviewer(client *genai.Client) documentReviewer {
	return func(ctx context.Context, q documentRequest) (documentReply, error) {
		cfg := shared.GeminiJSONConfig(q.Model, genai.ThinkingLevelMedium, q.Schema, 8192)
		resp, err := s.generate(ctx, client, "pdf_verify", q.Model, []*genai.Content{{Role: "user", Parts: []*genai.Part{
			{InlineData: &genai.Blob{MIMEType: "application/pdf", Data: q.PDF}}, {Text: q.Prompt},
		}}}, cfg)
		if err != nil {
			return documentReply{}, err
		}
		raw, err := shared.GeminiJSONText(resp)
		if err != nil || len(resp.Candidates) != 1 || resp.ResponseID == "" {
			return documentReply{}, errFactCheckIncomplete
		}
		return documentReply{Model: resp.ModelVersion, Revision: q.Revision, JSON: raw, Complete: true}, nil
	}
}

func newDocumentRequest(policy, model string, original []byte, r *shared.PDFResult, targets map[string]financialTarget, scope *grantScope) (documentRequest, error) {
	content, err := r.DocumentContent()
	if err != nil {
		return documentRequest{}, err
	}
	if r.SourceFacts.PDFSHA256 != digest(original) || strings.TrimSpace(model) == "" {
		return documentRequest{}, errFactCheckReview
	}
	blocks, err := reviewBlocks(content, targets, r.BudgetNoteBeforeProjection)
	if err != nil {
		return documentRequest{}, err
	}
	if policy != "" && privateCue.MatchString(canonicalQuote(strings.Join(blocks, " "))) {
		return documentRequest{}, inventoryHold("potential private data in candidate")
	}
	schema := documentSchema()
	instructions := documentInstructions + policy
	if slices.ContainsFunc(r.CriticalFacts, func(f shared.SourceFact) bool {
		return f.Money != nil && f.Money.Category == "DEPENSE" && f.Money.Role == "PLAFOND"
	}) {
		instructions += `
Pour une prestation de service à plafond municipal, examine les cinq catégories de financement. PAYMENT_MODE, PREREQUISITES et DEADLINE doivent citer exclusivement des faits CONDITION liés au plafond de la prestation et un extrait littéral d’une même page recouvrant au moins une preuve de ces faits. Vérifie séparément les dates de la convention et les cofinancements. Pour CEILING et STAGE cite les preuves exactes des faits correspondants. Chaque citation doit rester continue. Garde des motifs courts sans omettre de contrôle.`
	}
	if scope != nil {
		status := schema.Properties["funding_coverage"].Properties["checks"].Items.Properties["status"]
		status.Enum = append(status.Enum, "NOT_STATED")
		if scope.tables != nil {
			instructions += distributionInstructions
		} else {
			instructions += scopeInstructionsGrant
		}
	}
	prompt := factCheckPrompt + "\n" + fundingCoveragePrompt + instructions + "\n" + strings.Join(blocks, "\n")
	key, err := json.Marshal([]any{model, prompt, schema})
	if err != nil {
		return documentRequest{}, err
	}
	return documentRequest{Schema: schema, Model: model, PDF: original, Prompt: prompt, Revision: digest(key)}, nil
}

func documentPages(data []byte) (pages int, err error) {
	defer func() {
		if recover() != nil {
			pages, err = 0, errFactCheckReview
		}
	}()
	reader, e := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil {
		return 0, errFactCheckReview
	}
	return reader.NumPage(), nil
}

func reviewDocument(ctx context.Context, policy, model string, data []byte, r *shared.PDFResult, targets map[string]financialTarget, indexed []sourcePage, call documentReviewer) (factCheckResult, string, error) {
	var empty factCheckResult
	pages := len(indexed)
	var err error
	if indexed == nil {
		pages, err = documentPages(data)
	}
	if err != nil || pages < 1 || call == nil || r.SourceFacts.ProofStatus != shared.ProofStructural {
		return empty, "", errFactCheckReview
	}
	for _, f := range r.CriticalFacts {
		if f.Evidence.Page < 1 || f.Evidence.Page > pages {
			return empty, "", fmt.Errorf("%w: invalid fact page", errFactCheckReview)
		}
	}
	var scope *grantScope
	if indexed != nil {
		if e := checkVoteInventory(indexed, r); e != nil {
			return empty, "", e
		}
		if e := checkMoneyInventory(indexed, r); e != nil {
			return empty, "", e
		}
		scope = eligibleScope(indexed, r)
		if scope == nil && policy != "" {
			scope = distributionScope(indexed, r)
		}
	}
	q, err := newDocumentRequest(policy, model, data, r, targets, scope)
	if err != nil {
		return empty, "", err
	}
	reply, err := call(ctx, q)
	if err != nil {
		return empty, "", err
	}
	if !reply.Complete || reply.Model != q.Model || reply.Revision != q.Revision {
		return empty, "", errFactCheckIncomplete
	}
	if !uniqueKeys(reply.JSON) {
		return empty, "", errFactCheckIncomplete
	}
	// The transport must never be able to change what will be stamped.
	current, e := newDocumentRequest(policy, model, data, r, financialTargets(r), scope)
	if e != nil || current.Revision != q.Revision {
		return empty, "", errFactCheckReview
	}
	var report documentReport
	if err := decodePDFReview(reply.JSON, &report); err != nil {
		return empty, "", err
	}
	checked, err := validateReport(report.factCheckResult, documentFields(factCheckFields))
	if err != nil {
		return empty, "", fmt.Errorf("%w: %v", errFactCheckIncomplete, err)
	}
	if scope != nil && (!allPagesReviewed(report.Axes, pages) || !scope.tablesReviewed(report.Axes)) {
		return empty, "", errFactCheckIncomplete
	}
	expense, err := scheduledExpense(indexed, r.CriticalFacts)
	if err != nil {
		return empty, "", err
	}
	if err := validateScopedCoverage(&checked, r.CriticalFacts, scope, expense); err != nil {
		return empty, "", err
	}
	// Only the existing literal, anchored funding repair may consume a
	// negative report. It gets no receipt, even if all axes say OK.
	repair := *checked.Funding.Applies && len(checked.Findings) > 0
	for _, f := range checked.Findings {
		repair = repair && f.Kind == "OMISSION" && f.fundingCategory != "" && f.FinancialFactID != ""
	}
	if err := validateAxes(report.Axes, r.CriticalFacts, pages, repair); err != nil {
		return empty, "", err
	}
	if checked.Financial == nil {
		return empty, "", errFactCheckIncomplete
	}
	pending, err := pendingFinancialChecks(targets, checked.Financial)
	if err != nil {
		return empty, "", err
	}
	if len(pending) > 0 {
		return empty, "", fmt.Errorf("%w: unresolved financial fields", errFactCheckReview)
	}
	for _, check := range checked.Financial {
		for _, p := range check.Evidence {
			if p.Page > pages {
				return empty, "", errFactCheckReview
			}
		}
	}
	for _, row := range checked.Funding.Checks {
		if row.Evidence != nil && row.Evidence.Page > pages {
			return empty, "", errFactCheckReview
		}
	}
	for _, f := range checked.Findings {
		if f.Evidence != nil && f.Evidence.Page > pages {
			return empty, "", errFactCheckReview
		}
	}
	if repair {
		return checked, "", nil
	}
	if err := acceptFactCheck(checked, r.CriticalFacts); err != nil {
		return empty, "", fmt.Errorf("%w: %v", errFactCheckReview, err)
	}
	return checked, digest([]byte(reply.JSON)), nil
}

// encoding/json otherwise replaces the first verdict with the last one,
// including case aliases. The typed decoder still checks shape and trailing data.
func uniqueKeys(raw string) bool {
	d := json.NewDecoder(strings.NewReader(raw))
	var value func() bool
	value = func() bool {
		token, err := d.Token()
		if err != nil {
			return false
		}
		open, container := token.(json.Delim)
		if !container {
			return true
		}
		keys := map[string]bool{}
		for d.More() {
			if open == '{' {
				k, err := d.Token()
				name, ok := k.(string)
				name = strings.ToLower(name)
				if err != nil || !ok || keys[name] {
					return false
				}
				keys[name] = true
			}
			if !value() {
				return false
			}
		}
		_, err = d.Token()
		return err == nil
	}
	return value()
}

func validateAxes(axes []documentAxis, facts []shared.SourceFact, pages int, repair bool) error {
	seen := map[string]bool{}
	covered := map[string]bool{}
	proof := map[string]int{}
	for _, f := range facts {
		proof[f.ID] = f.Evidence.Page
	}
	for _, a := range axes {
		if !containsValue(axisIDs, a.ID) || seen[a.ID] || len(a.Pages) == 0 || a.Facts == nil || strings.TrimSpace(a.Reason) == "" {
			return errFactCheckIncomplete
		}
		seen[a.ID] = true
		if a.Status != "OK" && !(repair && a.Status == "OMISSION") {
			return fmt.Errorf("%w: objection on %s", errFactCheckReview, a.ID)
		}
		cited := map[int]bool{}
		for _, p := range a.Pages {
			if p < 1 || p > pages {
				return errFactCheckIncomplete
			}
			cited[p] = true
		}
		used := map[string]bool{}
		for _, id := range a.Facts {
			if used[id] || proof[id] == 0 {
				return errFactCheckIncomplete
			}
			used[id] = true
			if cited[proof[id]] {
				covered[id] = true
			}
		}
	}
	if len(seen) != len(axisIDs) || len(covered) != len(facts) {
		return errFactCheckIncomplete
	}
	return nil
}

func sealDocument(r *shared.PDFResult, model, receipt string) error {
	if receipt == "" {
		return errFactCheckReview
	}
	packet := *r.SourceFacts
	packet.Facts = r.CriticalFacts
	packet.ResponseSHA256 = receipt
	r.SourceFacts = &packet
	r.FactCheckModel = model
	hash, err := r.ReviewDigest()
	if err != nil {
		return err
	}
	packet.ReviewedPayloadSHA256 = hash
	packet.ProofStatus = shared.ProofModelReviewed
	return nil
}
