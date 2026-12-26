package shared

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
)

// PDFResult is shared by extraction and the Validator so the exact reviewed
// bytes can be reconstructed from a stored document before approval.
type PDFResult struct {
	Title         string            `json:"title" dynamodbav:"title"`
	Summary       string            `json:"summary" dynamodbav:"summary"`
	TopicTag      string            `json:"topic_tag" dynamodbav:"topic_tag"`
	IsSubstantial bool              `json:"is_substantial" dynamodbav:"is_substantial"`
	Acronyms      map[string]string `json:"acronyms" dynamodbav:"acronyms"`
	AnalysisData  struct {
		Contexte       *string `json:"contexte"`
		Decision       *string `json:"decision"`
		Impacts        *string `json:"impacts"`
		PointsDebattus *string `json:"points_debattus"`
	} `json:"analysis_data" dynamodbav:"analysis_data"`
	BudgetImpact    int64                   `json:"budget_impact" dynamodbav:"budget_impact"`
	BudgetType      string                  `json:"budget_type" dynamodbav:"budget_type"`
	BudgetNote      string                  `json:"budget_note" dynamodbav:"budget_note"`
	BudgetBreakdown []QcBudgetBreakdownItem `json:"budget_breakdown" dynamodbav:"budget_breakdown"`
	BudgetChanges   []BudgetChange          `json:"budget_changes" dynamodbav:"budget_changes"`
	ClimateImpact   string                  `json:"climate_impact" dynamodbav:"climate_impact"`
	KeyPoints       []string                `json:"key_points" dynamodbav:"key_points"`
	Vote            struct {
		HasVote    bool `json:"has_vote"`
		Pour       *int `json:"pour"`
		Contre     *int `json:"contre"`
		Abstention *int `json:"abstention"`
	} `json:"vote"`
	Disagreements *string      `json:"disagreements" dynamodbav:"disagreements"`
	CriticalFacts []SourceFact `json:"critical_facts,omitempty" dynamodbav:"critical_facts"`
	SourceFacts   *SourceFacts `json:"-" dynamodbav:"-"`

	// Consumption metadata (populated post-call)
	InputTokens  int32 `json:"input_tokens" dynamodbav:"input_tokens"`
	OutputTokens int32 `json:"output_tokens" dynamodbav:"output_tokens"`
	// Set only after the separate PDF fact-check has accepted the public fields.
	FactCheckModel string `json:"-" dynamodbav:"-"`
	FactCheckedAt  string `json:"-" dynamodbav:"-"`
	// In-memory clue for locating a possible omission in the original PDF.
	BudgetNoteBeforeProjection string `json:"-" dynamodbav:"-"`
}

func (result *PDFResult) FactCheckPayload() ([]byte, error) {
	fields := map[string]any{
		"title":            result.Title,
		"summary":          result.Summary,
		"topic_tag":        result.TopicTag,
		"is_substantial":   result.IsSubstantial,
		"acronyms":         result.Acronyms,
		"analysis_data":    result.AnalysisData,
		"budget_impact":    result.BudgetImpact,
		"budget_type":      result.BudgetType,
		"budget_note":      result.BudgetNote,
		"budget_breakdown": result.BudgetBreakdown,
		"budget_changes":   result.BudgetChanges,
		"climate_impact":   result.ClimateImpact,
		"key_points":       result.KeyPoints,
		"vote":             result.Vote,
		"disagreements":    result.Disagreements,
		"critical_facts":   result.CriticalFacts,
	}
	if result.SourceFacts != nil && result.SourceFacts.Version == DocumentReviewVersion {
		if result.ClimateImpact != "" || result.IsSubstantial {
			return nil, fmt.Errorf("unexpected legacy classification")
		}
		delete(fields, "climate_impact")
		delete(fields, "is_substantial")
	}
	return json.Marshal(fields)
}

// DocumentContent binds the exact review candidate, including the two derived
// renderings. Constructing it never grants permission to use a draft.
func (r *PDFResult) DocumentContent() ([]byte, error) {
	s := r.SourceFacts
	if s == nil || s.Version != DocumentReviewVersion || !isSHA256(s.PDFSHA256) {
		return nil, fmt.Errorf("invalid document version or source")
	}
	candidate, err := r.FactCheckPayload()
	if err != nil {
		return nil, err
	}
	multiple := r.BudgetImpact == 0 && len(r.BudgetChanges) == 0 && multipleAmounts(r.CriticalFacts)
	brief, ok := briefText(r.CriticalFacts, multiple)
	if !ok {
		return nil, fmt.Errorf("missing brief decision")
	}
	var detail []string
	for _, f := range r.CriticalFacts {
		if f.Audience != "EXTRACTION" {
			detail = append(detail, f.Text())
		}
	}
	return json.Marshal(struct {
		Version   int             `json:"version"`
		PDF       string          `json:"pdf_sha256"`
		Candidate json.RawMessage `json:"candidate"`
		Detail    []string        `json:"detail"`
		Brief     string          `json:"brief"`
	}{s.Version, s.PDFSHA256, candidate, detail, brief})
}

// ReviewDigest is recomputed independently before writing and before approval.
// Preserve the exact v2 digest for existing approvals. No version fallback.
func (r *PDFResult) ReviewDigest() (string, error) {
	s := r.SourceFacts
	if s == nil {
		return "", fmt.Errorf("missing source facts")
	}
	var data []byte
	var err error
	switch s.Version {
	case SourceFactsVersion:
		data, err = r.FactCheckPayload()
	case DocumentReviewVersion:
		if strings.TrimSpace(r.FactCheckModel) == "" || !isSHA256(s.ResponseSHA256) {
			return "", fmt.Errorf("incomplete document receipt")
		}
		content, e := r.DocumentContent()
		if e != nil {
			return "", e
		}
		receipt := []any{json.RawMessage(content), r.FactCheckModel, s.ResponseSHA256}
		if s.OriginalSHA256 != "" {
			if !isSHA256(s.OriginalSHA256) || s.OriginalSHA256 == s.PDFSHA256 {
				return "", fmt.Errorf("invalid original fingerprint")
			}
			receipt = append(receipt, s.OriginalSHA256)
		}
		data, err = json.Marshal(receipt)
	default:
		return "", fmt.Errorf("unknown review version")
	}
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}
