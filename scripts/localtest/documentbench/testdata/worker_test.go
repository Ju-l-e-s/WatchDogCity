// Loaded only by the offline bench via go test -overlay.
package main

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

func TestLocalGrantDraft(t *testing.T) {
	read := func(key string) []byte {
		b, e := os.ReadFile(os.Getenv(key))
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	pdf := read("BENCH_PDF")
	var packet struct {
		SHA256    string
		Candidate json.RawMessage
	}
	if e := json.Unmarshal(read("BENCH_PACKET"), &packet); e != nil || packet.SHA256 != digest(pdf) {
		t.Fatal("different document")
	}
	// Exercise the same parser and projections, with a local input wrapper.
	ctx := t.Context()
	resp := &genai.GenerateContentResponse{Candidates: []*genai.Candidate{{FinishReason: genai.FinishReasonStop, Content: &genai.Content{Parts: []*genai.Part{{Text: string(packet.Candidate)}}}}}}
	if _, err := validatePDFExtraction(ctx, resp, pdf); err == nil || !strings.Contains(err.Error(), "climate_impact") {
		t.Fatal("expected native schema rejection", err)
	}
	// Exercise all the remaining legacy controls on a separate test copy.
	// Neither legacy enum nor sentinel is evidence or part of the v3 draft.
	var legacy map[string]any
	if err := json.Unmarshal(packet.Candidate, &legacy); err != nil {
		t.Fatal(err)
	}
	analysis := legacy["analysis_data"].(map[string]any)
	if analysis["impacts"] != nil {
		t.Fatal("unexpected citizen effect")
	}
	legacy["climate_impact"], analysis["impacts"] = "neutre", "Néant"
	input, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	resp.Candidates[0].Content.Parts[0].Text = string(input)
	r, e := validatePDFExtraction(ctx, resp, pdf)
	if e != nil {
		t.Fatal(e)
	}
	for _, err := range []error{
		shared.ValidateChangeEvidence(r.BudgetChanges, r.CriticalFacts), checkTariffCoverage(ctx, pdf, r),
		checkPublicDates(ctx, pdf, r), checkScopeFacts(r, financialTargets(r)),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if r.SourceFacts.ProofStatus != shared.ProofStructural || r.SourceFacts.Reviewed() {
		t.Fatal("unexpected proof")
	}
	if !errors.Is((&WorkerHandler{}).handleRecord(ctx, SQSPayload{}, r, ""), errFactCheckReview) {
		t.Fatal("unreviewed write not refused")
	}
	targets := financialTargets(r)
	pending, err := pendingFinancialChecks(targets, nil)
	if err != nil || len(targets) == 0 || len(pending) != len(targets) {
		t.Fatal("missing financial checks silently accepted")
	}
	if _, err := parseFundingFactCheckResponse(`{"checks":[]}`, r.CriticalFacts); err == nil {
		t.Fatal("AB accepted as native review")
	}
	if validateFundingCheck(fundingCoverageCheck{Category: "DEADLINE", Status: "NOT_ESTABLISHED", Reason: "silence"}, nil, r.CriticalFacts) == nil {
		t.Fatal("missing documentary support")
	}
	for i, f := range r.CriticalFacts {
		if f.Kind == "FINANCE" && f.Status == "ADOPTE" {
			r.CriticalFacts[i].Status = "PAYE"
			found := false
			for _, target := range financialTargets(r) {
				found = found || target.Mode == "TRANSFER"
			}
			if !found {
				t.Fatal("payment did not trigger a transfer check")
			}
			r.CriticalFacts[i] = f
		}
	}
	native, e := factCheckPayload(r)
	if e != nil {
		t.Fatal(e)
	}
	var projection map[string]json.RawMessage
	if err := json.Unmarshal(native, &projection); err != nil {
		t.Fatal(err)
	}
	delete(projection, "climate_impact")
	delete(projection, "is_substantial")
	r.AnalysisData.Impacts = nil
	projection["analysis_data"], e = json.Marshal(r.AnalysisData)
	if e != nil {
		t.Fatal(e)
	}
	payload, e := json.Marshal(projection)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(os.Getenv("BENCH_PAYLOAD"), payload, 0600); e != nil {
		t.Fatal(e)
	}
}
