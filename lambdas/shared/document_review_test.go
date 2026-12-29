package shared

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDocumentAudit(t *testing.T) {
	old := ColdDeliberation{ID: "old", ClimateImpact: "neutre", IsSubstantial: true}
	doc := ColdDeliberation{ID: "doc", TopicTag: "Budget", SourceFacts: &SourceFacts{Version: DocumentReviewVersion, ProofStatus: ProofStructural,
		PDFSHA256: strings.Repeat("b", 64), Facts: []SourceFact{{ID: "d", Kind: "DECISION", Audience: "BRIEF", Label: "Aide votée"}}}}
	r := PDFResult{CriticalFacts: doc.SourceFacts.Facts, SourceFacts: doc.SourceFacts}
	body, err := r.DocumentContent()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reviewedBrief(doc); ok {
		t.Fatal("draft accepted")
	}
	doc.SourceFacts.ProofStatus = ProofModelReviewed
	doc.SourceFacts.ReviewedPayloadSHA256 = strings.Repeat("c", 64)
	if doc.SourceFacts.Reviewed() {
		t.Fatal("missing response binding")
	}
	doc.SourceFacts.ResponseSHA256 = strings.Repeat("d", 64)
	brief, ok := reviewedBrief(doc)
	if !ok || !strings.Contains(string(body), `"brief":"`+brief+`"`) {
		t.Fatal("review and newsletter diverged")
	}
	raw, err := newsletterAuditSources([]ColdDeliberation{old, doc})
	var rows []map[string]any
	if err != nil || json.Unmarshal(raw, &rows) != nil || len(rows) != 2 {
		t.Fatal("audit serialization")
	}
	for _, field := range []string{"ClimateImpact", "IsSubstantial"} {
		if _, ok := rows[1][field]; ok || rows[0][field] == nil {
			t.Fatal("wrong audit version", field)
		}
	}
	if rows[1]["TopicTag"] != "Budget" || rows[1]["SourceFacts"] == nil {
		t.Fatal("lost reviewed input")
	}
}
