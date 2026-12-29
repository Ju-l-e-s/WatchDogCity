package main

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/watchdog/shared"
)

func TestLocalReceipt(t *testing.T) {
	raw, err := os.ReadFile(os.Getenv("BENCH_ITEM"))
	if err != nil {
		t.Fatal(err)
	}
	item, err := attributevalue.UnmarshalMapJSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	var d deliberationRec
	if err = attributevalue.UnmarshalMap(item, &d); err != nil {
		t.Fatal(err)
	}
	d.fingerprint = reviewedFingerprint(item, d)
	if d.fingerprint == "" || d.SourceFacts.ResponseSHA256 != os.Getenv("BENCH_VERDICT") || d.FactCheckModel != os.Getenv("BENCH_MODEL") || d.SourceFacts.PDFSHA256 != os.Getenv("BENCH_SOURCE") {
		t.Fatal("unbound proof")
	}
	rows := []deliberationRec{d}
	ids := []string{os.Getenv("BENCH_CASE") + ".pdf"}
	c := &councilRec{CouncilID: "offline", ExpectedPDFIDs: ids, TotalPdfs: 1, ProcessedPdfs: 1}
	v := shared.CouncilView{CouncilID: "offline", ExpectedPDFIDs: ids, TotalPdfs: 1, ProcessedPdfs: 1, RequireFactCheck: true}
	views := toDeliberationViews(rows)
	issues := append(shared.ValidateDeterministic(v, views), shared.ValidateStatistical(v, views, shared.Baseline{}, shared.DefaultQcConfig())...)
	verdict := shared.Decide(issues)
	a, err := siteApproval(c, rows, verdict)
	if err != nil {
		t.Fatal(err)
	}
	var rules []string
	for _, i := range issues {
		rules = append(rules, i.Rule)
	}
	b, err := json.Marshal(map[string]any{"approved": a.Status == "APPROVED" && a.Files[ids[0]] == d.fingerprint, "complete": a.Complete, "rules": rules, "status": verdict.Status})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(os.Getenv("BENCH_RESULT"), b, 0600); err != nil {
		t.Fatal(err)
	}
}
