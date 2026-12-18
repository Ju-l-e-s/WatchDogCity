package shared

import "encoding/json"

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
	return json.Marshal(map[string]any{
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
	})
}
