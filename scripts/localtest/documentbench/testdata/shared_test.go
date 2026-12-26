package shared

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestLocalGrantDraft(t *testing.T) {
	raw, e := os.ReadFile(os.Getenv("BENCH_PAYLOAD"))
	if e != nil {
		t.Fatal(e)
	}
	var r PDFResult
	if e = json.Unmarshal(raw, &r); e != nil {
		t.Fatal(e)
	}
	var lines []string
	d := ColdDeliberation{Title: r.Title, TopicTag: r.TopicTag, BudgetImpact: r.BudgetImpact,
		BudgetType: r.BudgetType, BudgetNote: r.BudgetNote, HasVote: true, Pour: r.Vote.Pour,
		Summary: r.Summary, Decision: *r.AnalysisData.Decision}
	prompt := func(d ColdDeliberation) string {
		rows := []ColdDeliberation{d}
		return buildColdNewsletterPrompt("offline", "", rows, computeColdNewsletterStats(rows), "", 1, 1)
	}
	changed := d
	changed.ClimateImpact, changed.IsSubstantial = "positif", true
	before, _ := json.Marshal(d)
	after, _ := json.Marshal(changed)
	if prompt(d) != prompt(changed) || civicPriority(changed) || string(before) == string(after) {
		t.Fatal("unexpected editorial dependencies in generation or audit")
	}
	var facts []map[string]any
	for _, f := range r.CriticalFacts {
		if requiredInBrief(f, false) {
			lines = append(lines, f.Text())
		}
		if f.Audience != "EXTRACTION" {
			facts = append(facts, map[string]any{"text": f.Text(), "page": f.Evidence.Page, "passage": f.Evidence.Excerpt})
		}
	}
	// This draft has one grant, no grouping and no repeated lines.
	if _, ok := reviewedBrief(ColdDeliberation{SourceFacts: &SourceFacts{Facts: r.CriticalFacts, ProofStatus: ProofStructural}}); ok {
		t.Fatal("unreviewed brief accepted")
	}
	preview := map[string]any{"brief": strings.Join(lines, ". ") + ".", "essential_facts": facts}
	b, e := json.Marshal(preview)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(os.Getenv("BENCH_PREVIEW"), b, 0600); e != nil {
		t.Fatal(e)
	}
}
