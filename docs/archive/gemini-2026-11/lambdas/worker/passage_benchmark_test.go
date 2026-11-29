package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

const passageBudgetNanoUSD = 550_000_000
const passageCallCap = 12

// Controlled mutations are known independently of the review. Record exact
// matches as diagnostics; a human must adjudicate paraphrases, other findings
// and whether a citation proves the claim before interpreting live scores.
type passageScore struct {
	OmissionDetected int `json:"omission_detected"`
	OmissionMissed   int `json:"omission_missed"`
	ErrorDetected    int `json:"error_detected"`
	ErrorMissed      int `json:"error_missed"`
	ExactRecovery    int `json:"exact_recovery"`
	OtherAdditions   int `json:"other_additions_to_adjudicate"`
	OtherFindings    int `json:"other_findings_to_adjudicate"`
	ControlBlocked   int `json:"control_blocked"`
	Eligible         int `json:"eligible_as_is"`
	Prepared         int `json:"pending_merge"`
	Suspended        int `json:"suspended"`
}

func scorePassageCase(c passageCase, report passageReport, adds []shared.SourceFact, err error) passageScore {
	var s passageScore
	for _, f := range report.Findings {
		switch {
		case c.variant == "omission" && f.Kind == "OMISSION" && f.Evidence != nil && f.Evidence.Page == c.target.Evidence.Page && canonicalQuote(f.Evidence.Excerpt) == canonicalQuote(c.targetQuote()):
			s.OmissionDetected = 1
		case c.variant == "contradiction" && f.Kind == "CONTRADICTION" && f.Field == "summary" && canonicalQuote(f.Claim) == canonicalQuote(c.wrong):
			s.ErrorDetected = 1
		default:
			s.OtherFindings++
		}
	}
	if c.variant == "omission" {
		s.OmissionMissed = 1 - s.OmissionDetected
	}
	if c.variant == "contradiction" {
		s.ErrorMissed = 1 - s.ErrorDetected
	}
	for _, a := range adds {
		if c.variant == "omission" && a.Kind == c.target.Kind && a.Status == c.target.Status && a.FinancialFactID == c.target.FinancialFactID && a.Evidence.Page == c.target.Evidence.Page && canonicalQuote(a.Label) == canonicalQuote(c.targetQuote()) {
			s.ExactRecovery++
		} else {
			s.OtherAdditions++
		}
	}
	switch {
	case err != nil:
		s.Suspended = 1
		if c.variant == "control" {
			s.ControlBlocked = 1
		}
	case len(adds) > 0:
		s.Prepared = 1
	default:
		s.Eligible = 1
	}
	return s
}

func runPassageLot(ctx context.Context, p *inventoryPilot, cases []passageCase) error {
	singleOmission := len(cases) == 1 && p.ledger.limit == 1 && cases[0].variant == "omission"
	if len(cases) != passageCallCap && !singleOmission {
		return fmt.Errorf("incomplete passage benchmark")
	}
	cfg := passageConfig()
	for _, c := range cases {
		contents, err := passageContents(c.sample, c.candidate, c.regions)
		if err != nil {
			return err
		}
		if !inventoryInputFits(contents, cfg.ResponseSchema, c.sample.Pages, experimentPDFInput) {
			return fmt.Errorf("input exceeds reserve for %s", c.sample.ID)
		}
	}
	for _, c := range cases {
		contents, err := passageContents(c.sample, c.candidate, c.regions)
		if err != nil {
			return err
		}
		callCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
		resp, err := p.call(callCtx, c.sample.comparisonDocument, c.variant, "current_verify", contents, cfg)
		cancel()
		if err != nil {
			return errors.Join(err, p.record(map[string]any{"kind": "stop", "calls": p.ledger.calls, "confirmed_nano_usd": p.ledger.spent, "unsettled": p.ledger.awaiting, "reserve_nano_usd": p.ledger.reserve}))
		}
		raw, err := shared.GeminiJSONText(resp)
		if err != nil {
			return err
		}
		var report passageReport
		if err := decodePDFReview(raw, &report); err != nil {
			return err
		}
		adds, decisionErr := previewPassages(ctx, c.sample, c.candidate, c.regions, raw)
		decision := ""
		if decisionErr != nil {
			decision = decisionErr.Error()
		}
		if err := p.record(map[string]any{"kind": "assessment", "pdf": c.sample.ID, "case": c.variant, "score_requires_semantic_adjudication": scorePassageCase(c, report, adds, decisionErr), "reason": decision, "proposals": adds}); err != nil {
			return err
		}
	}
	return p.record(map[string]any{"kind": "end", "calls": p.ledger.calls, "confirmed_nano_usd": p.ledger.spent, "sdk_ms": p.sdkDuration.Milliseconds()})
}

func TestAuthorizedPassageReview(t *testing.T) {
	if os.Getenv("WATCHDOG_AUTHORIZED_PASSAGE_REVIEW") != "1" {
		t.Skip("separate approval required for Gemini")
	}
	cases := makePassageCases(t)
	verifyFrozenPassageWire(t, cases)
	if pdf := os.Getenv("WATCHDOG_PASSAGE_OMISSION_PDF"); pdf != "" {
		cases = slices.DeleteFunc(cases, func(c passageCase) bool { return c.sample.ID != pdf || c.variant != "omission" })
		require.Len(t, cases, 1)
	}
	now := time.Now().UTC()
	reserve := int64(len(cases)) * experimentNanoUSD(now, experimentPDFInput, int64(passageConfig().MaxOutputTokens))
	require.LessOrEqual(t, reserve, int64(passageBudgetNanoUSD))
	p := openPDFReviewPilot(t, os.Getenv("WATCHDOG_PASSAGE_OUTPUT"), os.Getenv("WATCHDOG_PASSAGE_KEY_FILE"), inventoryPilotLedger{now: now, limit: len(cases), budget: reserve}, 0)
	cfg, err := json.Marshal(passageConfig())
	require.NoError(t, err)
	require.NoError(t, p.record(map[string]any{"kind": "manifest", "model": shared.GeminiFlashModel, "config_sha256": digest(cfg), "reference_sha256": frozenReferenceSHA, "text_manifest_sha256": pdfTextFrozenSHA, "call_cap": len(cases), "budget_nano_usd": reserve, "reserved_nano_usd": reserve, "call_timeout_seconds": 90}))
	ctx, cancel := context.WithTimeout(context.Background(), 19*time.Minute)
	defer cancel()
	require.NoError(t, runPassageLot(ctx, p, cases))
}

func TestPassageLotOffline(t *testing.T) {
	cases := makePassageCases(t)
	var log strings.Builder
	p := &inventoryPilot{ledger: inventoryPilotLedger{now: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC), limit: passageCallCap, budget: passageBudgetNanoUSD}, out: json.NewEncoder(&log), gate: &extractionTransport{}}
	i := 0
	p.send = func(ctx context.Context, stage string, _ []*genai.Content, _ *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
		require.Equal(t, "current_verify", stage)
		_, ok := ctx.Deadline()
		require.True(t, ok)
		raw, err := json.Marshal(cases[i].replay(t))
		require.NoError(t, err)
		i++
		resp := factCheckResponse(string(raw))
		resp.ModelVersion = shared.GeminiFlashModel
		resp.UsageMetadata = &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: 100, CandidatesTokenCount: 20, ThoughtsTokenCount: 10, TotalTokenCount: 130}
		return resp, nil
	}
	require.NoError(t, runPassageLot(context.Background(), p, cases))
	require.Equal(t, 12, p.ledger.calls)
	var totals passageScore
	for _, line := range strings.Split(strings.TrimSpace(log.String()), "\n") {
		var row struct {
			Kind  string
			Score passageScore `json:"score_requires_semantic_adjudication"`
		}
		require.NoError(t, json.Unmarshal([]byte(line), &row))
		if row.Kind != "assessment" {
			continue
		}
		s := row.Score
		totals.OmissionDetected += s.OmissionDetected
		totals.OmissionMissed += s.OmissionMissed
		totals.ErrorDetected += s.ErrorDetected
		totals.ErrorMissed += s.ErrorMissed
		totals.ExactRecovery += s.ExactRecovery
		totals.OtherAdditions += s.OtherAdditions
		totals.OtherFindings += s.OtherFindings
		totals.ControlBlocked += s.ControlBlocked
		totals.Eligible += s.Eligible
		totals.Prepared += s.Prepared
		totals.Suspended += s.Suspended
	}
	require.Equal(t, passageScore{OmissionDetected: 4, ErrorDetected: 4, ExactRecovery: 3, Eligible: 4, Prepared: 3, Suspended: 5}, totals)
	require.Error(t, p.ledger.begin(experimentPDFInput, 4096))
	t.Logf("scripted review decisions %+v", totals)
}

// Replay the previously silent response through the same single-call runner
// that the next authorized experiment will use.
func TestPassageSingleOmissionOffline(t *testing.T) {
	cases := slices.DeleteFunc(makePassageCases(t), func(c passageCase) bool { return c.sample.ID != "D10-2026_128.pdf" || c.variant != "omission" })
	require.Len(t, cases, 1)
	raw, err := os.ReadFile("corpus/fixtures/passage-review/D10-omission-report-8192.json")
	require.NoError(t, err)
	var log strings.Builder
	p := &inventoryPilot{ledger: inventoryPilotLedger{now: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC), limit: 1, budget: 60_720_000}, out: json.NewEncoder(&log), gate: &extractionTransport{}}
	calls := 0
	p.send = func(ctx context.Context, stage string, _ []*genai.Content, cfg *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
		calls++
		require.Equal(t, "current_verify", stage)
		require.Equal(t, int32(8192), cfg.MaxOutputTokens)
		require.Equal(t, genai.ThinkingLevelMedium, cfg.ThinkingConfig.ThinkingLevel)
		deadline, ok := ctx.Deadline()
		require.True(t, ok)
		require.WithinDuration(t, time.Now().Add(90*time.Second), deadline, time.Second)
		resp := factCheckResponse(string(raw))
		resp.ModelVersion = shared.GeminiFlashModel
		resp.UsageMetadata = &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: 4844, ThoughtsTokenCount: 3424, CandidatesTokenCount: 1511, TotalTokenCount: 9779}
		return resp, nil
	}
	require.NoError(t, runPassageLot(context.Background(), p, cases))
	require.Equal(t, 1, calls)
	require.Contains(t, log.String(), `"omission_missed":1`)
	require.Contains(t, log.String(), `"suspended":1`)
}
