package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

const (
	inventoryPilotMaxCalls     = 16
	inventoryPilotLotTimeout   = 42 * time.Minute
	inventoryPilotProbeTimeout = 3 * time.Minute
)

var errInventoryLotDeadline = errors.New("inventory pilot lot deadline")

type inventoryPilotLedger struct {
	now      time.Time
	calls    int
	limit    int
	spent    int64
	budget   int64 // Zero uses the existing pilot's 1 USD cap.
	reserve  int64
	awaiting bool
}

func (l *inventoryPilotLedger) begin(input, output int32) error {
	limit := l.limit
	if limit == 0 {
		limit = inventoryPilotMaxCalls
	}
	if l.awaiting || l.calls >= limit {
		return errors.New("global cap reached or previous consumption unsettled")
	}
	reserve := experimentNanoUSD(l.now, int64(input), int64(output))
	budget := l.budget
	if budget == 0 {
		budget = comparisonBudgetNanoUSD
	}
	if l.spent+reserve > budget {
		return errors.New("next reserve exceeds the global budget cap")
	}
	l.calls++
	l.reserve, l.awaiting = reserve, true
	return nil
}

func (l *inventoryPilotLedger) settle(u *genai.GenerateContentResponseUsageMetadata, inputLimit, outputLimit int32) (int64, error) {
	if !l.awaiting || u == nil || u.PromptTokenCount <= 0 || u.PromptTokenCount > inputLimit ||
		u.CandidatesTokenCount < 0 || u.ThoughtsTokenCount < 0 || u.ToolUsePromptTokenCount != 0 ||
		u.CachedContentTokenCount < 0 || u.CachedContentTokenCount > u.PromptTokenCount {
		return 0, errors.New("usage unavailable or outside bounds")
	}
	in, out := int64(u.PromptTokenCount), int64(u.CandidatesTokenCount)+int64(u.ThoughtsTokenCount)
	cost := experimentNanoUSD(l.now, in, out)
	if in+out != int64(u.TotalTokenCount) || out > int64(outputLimit) || cost > l.reserve {
		return 0, errors.New("usage outside reserve")
	}
	l.awaiting = false
	l.spent += cost
	return cost, nil
}

type inventoryPilot struct {
	ledger         inventoryPilotLedger
	out            *json.Encoder
	gate           *extractionTransport
	send           inventoryGenerate
	secret         string
	sdkDuration    time.Duration
	textInputLimit int32 // Zero preserves the inventory experiment's text envelope.
}

func (p *inventoryPilot) record(row map[string]any) error {
	// Candidate text is kept for scoring. Never persist the known credential
	// even if a malformed upstream reply unexpectedly echoes it.
	raw, err := json.Marshal(row)
	if err != nil {
		return err
	}
	if p.secret != "" {
		raw = []byte(strings.ReplaceAll(string(raw), p.secret, "[REDACTED]"))
	}
	return p.out.Encode(json.RawMessage(raw))
}

func (p *inventoryPilot) call(ctx context.Context, doc comparisonDocument, arm, stage string, contents []*genai.Content, cfg *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	hasPDF := false
	promptHash := make([]string, 0, 3)
	for _, msg := range contents {
		for _, part := range msg.Parts {
			if part.InlineData != nil {
				blob := part.InlineData
				if hasPDF || blob.MIMEType != "application/pdf" || digest(blob.Data) != doc.SHA256 {
					return nil, errors.New("unexpected PDF attachment")
				}
				hasPDF = true
			}
			promptHash = append(promptHash, digest([]byte(part.Text)))
		}
	}
	var inputLimit int32 = experimentTextInput
	pages := 0
	if hasPDF {
		inputLimit, pages = experimentPDFInput, doc.Pages
	} else if p.textInputLimit != 0 {
		inputLimit = p.textInputLimit
	}
	limit := cfg.MaxOutputTokens
	level := cfg.ThinkingConfig.ThinkingLevel
	if (level != genai.ThinkingLevelLow && (stage != "current_verify" || level != genai.ThinkingLevelMedium)) ||
		!inventoryInputFits(contents, cfg.ResponseSchema, pages, inputLimit) {
		return nil, errors.New("unexpected reasoning or estimated input outside reserve")
	}
	if (limit != 4096 && limit != 8192) || cfg.ResponseMIMEType != "application/json" {
		return nil, errors.New("unexpected generation configuration")
	}
	config, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	if err := p.ledger.begin(inputLimit, limit); err != nil {
		return nil, err
	}
	report := map[string]any{"kind": "dispatch", "pdf": doc.ID, "arm": arm, "stage": stage, "call": p.ledger.calls,
		"pdf_sha256": doc.SHA256, "prompt_parts_sha256": promptHash, "config_sha256": digest(config),
		"requested_model": shared.GeminiFlashModel, "thinking": level, "max_output_tokens": limit,
		"input_token_reserve": inputLimit, "reserve_nano_usd": p.ledger.reserve}
	if err := p.record(report); err != nil {
		return nil, err
	}
	if arm == "B" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeoutCause(ctx, experimentCallTimeout, errInventoryCallDeadline)
		defer cancel()
	}
	p.gate.begin(extractionArm{model: shared.GeminiFlashModel})
	ctx, timing := traceInventoryHTTP(ctx)
	resp, sendErr := p.send(ctx, stage, contents, cfg)
	duration := time.Since(timing.start)
	p.sdkDuration += duration
	row := map[string]any{"kind": "response", "pdf": doc.ID, "arm": arm, "stage": stage, "call": p.ledger.calls,
		"duration_ms": duration.Milliseconds(), "http_dispatched": p.gate.used, "http_status": p.gate.status}
	timing.addTo(row, duration)
	if scope := inventoryTimeoutScope(ctx); scope != "" {
		row["context_scope"] = scope
	}
	if sendErr != nil || resp == nil {
		safe := recordComparisonError(row, p.gate.extractionDispatch, sendErr)
		return nil, errors.Join(safe, p.record(row))
	}
	row["model_version"], row["usage"] = resp.ModelVersion, resp.UsageMetadata
	if len(resp.Candidates) > 0 && resp.Candidates[0] != nil {
		row["finish_reason"] = resp.Candidates[0].FinishReason
	}
	cost, usageErr := p.ledger.settle(resp.UsageMetadata, inputLimit, limit)
	if usageErr == nil {
		row["cost_nano_usd"] = cost
		row["cumulative_nano_usd"] = p.ledger.spent
	} else {
		row["error_class"] = "usage_outside_reserve"
	}
	raw, textErr := shared.GeminiJSONText(resp)
	// Keep partial output in the private trace for diagnosis, never as a candidate.
	if textErr != nil && len(resp.Candidates) > 0 && resp.Candidates[0] != nil && resp.Candidates[0].Content != nil {
		for _, part := range resp.Candidates[0].Content.Parts {
			if part != nil && !part.Thought {
				raw += part.Text
			}
		}
	}
	row["raw"] = raw
	if usageErr == nil && resp.ModelVersion != shared.GeminiFlashModel {
		usageErr = errors.New("served model does not match frozen version")
		row["error_class"] = "model_version_mismatch"
	}
	if usageErr == nil && (textErr != nil || len(raw) > experimentMaxResponse || !json.Valid([]byte(raw))) {
		usageErr = errFactCheckIncomplete
		row["error_class"] = "invalid_generation"
	}
	if err := p.record(row); err != nil {
		return nil, err
	}
	if usageErr != nil {
		return nil, usageErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return resp, nil
}

func (p *inventoryPilot) current(ctx context.Context, doc comparisonDocument) (*GeminiResult, error) {
	const arm = "B"
	extract := extractionArm{model: shared.GeminiFlashModel, level: genai.ThinkingLevelLow}
	resp, err := p.call(ctx, doc, arm, "current_extract", pdfExtractionContents(doc.pdf), extract.config())
	if err != nil {
		return nil, err
	}
	result, err := validatePDFExtraction(resp, doc.pdf)
	if err != nil {
		return nil, err
	}
	payload, err := factCheckPayload(result)
	if err != nil {
		return nil, err
	}
	if err := p.record(map[string]any{"kind": "go_candidate", "arm": arm, "pdf": doc.ID, "candidate": json.RawMessage(payload)}); err != nil {
		return nil, err
	}
	// Mirror the production request assembly and use its validation functions.
	// All SDK dispatches pass through the pilot ledger, bypassing retries.
	candidate := "\nJSON À VÉRIFIER :\n" + string(payload)
	targets := financialTargets(result)
	if len(targets) > 0 {
		controls, err := json.Marshal(targets)
		if err != nil {
			return nil, err
		}
		candidate += "\nCONTROLES FINANCIERS :\n" + string(controls) + "\n" + financialCheckInstructions
	}
	contents := experimentPDFContents(doc.pdf, factCheckPrompt)
	contents[0].Parts = append(contents[0].Parts, &genai.Part{Text: candidate})
	cfg := shared.GeminiJSONConfig(shared.GeminiFlashModel, genai.ThinkingLevelMedium, factCheckSchema, 4096)
	resp, err = p.call(ctx, doc, arm, "current_verify", contents, cfg)
	if err != nil {
		return nil, err
	}
	raw, err := shared.GeminiJSONText(resp)
	if err != nil {
		return nil, err
	}
	report, err := parseFactCheckResponse(raw)
	if err != nil {
		return nil, err
	}
	if err := acceptFactCheck(report, result.CriticalFacts); err != nil && !isSubstantiveFactCheckRejection(err) {
		return nil, err
	}
	if err := validateFindingPaths(payload, report.Findings); err != nil {
		return nil, err
	}
	targeted := false
	err = completePDFReview(ctx, report, result.CriticalFacts, targets, func(ctx context.Context, prompt string, schema *genai.Schema) (string, error) {
		if targeted {
			return "", errors.New("targeted-call cap reached")
		}
		targeted = true
		cfg := shared.GeminiJSONConfig(shared.GeminiFlashModel, genai.ThinkingLevelLow, schema, 4096)
		reply, err := p.call(ctx, doc, arm, "current_targeted", experimentPDFContents(doc.pdf, prompt), cfg)
		if err != nil {
			return "", err
		}
		return shared.GeminiJSONText(reply)
	})
	if err != nil {
		return nil, err
	}
	result.SourceFacts.Facts = result.CriticalFacts
	result.SourceFacts.ProofStatus = shared.ProofModelReviewed
	result.SourceFacts.ReviewedPayloadSHA256 = digest(payload)
	return result, nil
}

func (p *inventoryPilot) inventoryRunner(doc comparisonDocument) inventoryExperiment {
	return inventoryExperiment{now: p.ledger.now, budget: comparisonBudgetNanoUSD,
		generate: func(ctx context.Context, stage string, messages []*genai.Content, cfg *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
			return p.call(ctx, doc, "C", stage, messages, cfg)
		}}
}

func (p *inventoryPilot) experiment(ctx context.Context, doc comparisonDocument) (*GeminiResult, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, experimentMaxDuration, errInventoryDocumentDeadline)
	defer cancel()
	e := p.inventoryRunner(doc)
	sealed, err := e.verifyInventory(ctx, doc.pdf, doc.Pages)
	if err != nil {
		return nil, err
	}
	if err := p.record(map[string]any{"kind": "verified_inventory", "arm": "C", "pdf": doc.ID,
		"sealed_sha256": sealed.hash, "data": json.RawMessage(sealed.data)}); err != nil {
		return nil, err
	}
	return e.renderInventory(ctx, doc.SHA256, sealed)
}

func (p *inventoryPilot) probe(ctx context.Context, doc comparisonDocument) error {
	ctx, cancel := context.WithTimeoutCause(ctx, inventoryPilotProbeTimeout, errInventoryLotDeadline)
	defer cancel()
	e := p.inventoryRunner(doc)
	reading, err := e.readFirst(ctx, doc.pdf, doc.Pages)
	if err != nil || len(reading.Facts) == 0 {
		row := map[string]any{"kind": "decision", "pdf": doc.ID, "arm": "C", "state": "technical_stop", "calls": p.ledger.calls}
		if err == nil {
			row["reason"] = "empty inventory for the reference document"
		}
		if p.ledger.awaiting {
			row["unsettled_reserve_nano_usd"] = p.ledger.reserve
		}
		recordErr := p.record(row)
		return errors.Join(errors.New("isolated inventory probe did not complete; see private trace"), recordErr)
	}
	return p.record(map[string]any{"kind": "decision", "pdf": doc.ID, "arm": "C", "state": "inventory_returned", "calls": p.ledger.calls,
		"fact_count": len(reading.Facts), "profiles": reading.Profiles})
}

func (p *inventoryPilot) runDocument(ctx context.Context, doc comparisonDocument, arm string, run func(context.Context, comparisonDocument) (*GeminiResult, error)) error {
	start, first, sdkBefore := time.Now(), p.ledger.calls, p.sdkDuration
	result, err := run(ctx, doc)
	duration := time.Since(start)
	row := map[string]any{"kind": "decision", "pdf": doc.ID, "arm": arm, "state": "accepted",
		"calls": p.ledger.calls - first, "duration_ms": duration.Milliseconds(), "local_overhead_ms": (duration - (p.sdkDuration - sdkBefore)).Milliseconds()}
	switch {
	case p.ledger.awaiting:
		// A failure without trusted usage always wins over any content decision.
		row["state"] = "technical_stop"
		row["unsettled_reserve_nano_usd"] = p.ledger.reserve
	case errors.Is(err, errFactCheckRejected):
		row["state"], row["reason"] = "blocked", err.Error()
	case errors.Is(err, errFactCheckReview):
		row["state"], row["reason"] = "review", err.Error()
		if pending, ok := errors.AsType[*inventoryReviewRequired](err); ok {
			row["pending_coverage"] = pending.Coverage
		}
	case err != nil:
		row["state"], row["reason"] = "technical_stop", err.Error()
	default:
		row["result"], row["source_facts"] = result, result.SourceFacts
	}
	if scope := inventoryTimeoutScope(ctx); scope != "" {
		row["context_scope"] = scope
	}
	if err := p.record(row); err != nil {
		return err
	}
	if row["state"] == "technical_stop" {
		return fmt.Errorf("technical stop at %s/%s; see private trace", doc.ID, arm)
	}
	return nil
}

func (p *inventoryPilot) run(ctx context.Context, docs []comparisonDocument) error {
	for _, doc := range docs {
		if err := p.runDocument(ctx, doc, "B", p.current); err != nil {
			return err
		}
		if err := p.runDocument(ctx, doc, "C", p.experiment); err != nil {
			return err
		}
	}
	return nil
}

func TestAuthorizedInventoryComparison(t *testing.T) {
	if os.Getenv("WATCHDOG_AUTHORIZED_INVENTORY_BC") != "1" {
		t.Skip("the authorized pilot requires an explicit local opt in")
	}
	path := os.Getenv("WATCHDOG_INVENTORY_BC_OUTPUT")
	require.True(t, filepath.IsAbs(path), "use a new private absolute output path")
	mode := os.Getenv("WATCHDOG_INVENTORY_BC_MODE")
	require.Contains(t, []string{"d23_c_read", "d23_c_full", "d09_bc", "compare"}, mode, "select the specifically authorized scope")
	var docs []comparisonDocument
	if mode != "d09_bc" {
		docs = append(docs, inventoryDocument(t, "D23"))
	}
	if mode == "compare" || mode == "d09_bc" {
		docs = append(docs, inventoryDocument(t, "D09"))
	}
	key := readLocalPilotKey(t, "/private/tmp/watchdog-gemini-bc-key")
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	require.NoError(t, err)
	defer func() { require.NoError(t, out.Close()) }()
	transport := newExtractionComparisonHTTPTransport()
	defer transport.CloseIdleConnections()
	p := &inventoryPilot{ledger: inventoryPilotLedger{now: time.Now().UTC()}, out: json.NewEncoder(out),
		gate: &extractionTransport{next: inventoryTimingTransport{transport}}, secret: key}
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey: key, Backend: genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{APIVersion: "v1beta", BaseURL: "https://" + comparisonHost},
		HTTPClient: &http.Client{Transport: p.gate,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	})
	if err != nil {
		t.Fatal("Gemini client configuration failed")
	}
	p.send = func(ctx context.Context, _ string, contents []*genai.Content, cfg *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
		return client.Models.GenerateContent(ctx, shared.GeminiFlashModel, contents, cfg)
	}
	frozenFiles := map[string]string{}
	for _, file := range []string{"go.mod", "go.sum", "gemini.go", "factcheck.go", "financial_review.go", "budget_note.go", "source_facts.go",
		"inventory_experiment.go", "inventory_review.go", "inventory_render.go", "inventory_comparison_test.go", "inventory_timing_test.go", "extraction_comparison_test.go",
		"../shared/gemini_response.go", "../shared/source_facts.go"} {
		body, err := os.ReadFile(file)
		require.NoError(t, err)
		frozenFiles[file] = digest(body)
	}
	docHashes := make(map[string]string, len(docs))
	for _, doc := range docs {
		docHashes[doc.ID] = doc.SHA256
	}
	callCap, lotTimeout := inventoryPilotMaxCalls, inventoryPilotLotTimeout
	switch mode {
	case "d23_c_read":
		callCap, lotTimeout = 1, inventoryPilotProbeTimeout
	case "d23_c_full":
		callCap, lotTimeout = experimentMaxCalls, experimentMaxDuration+10*time.Second
	case "d09_bc":
		callCap, lotTimeout = 8, 22*time.Minute
	}
	p.ledger.limit = callCap
	require.NoError(t, p.record(map[string]any{"kind": "manifest", "date": p.ledger.now, "max_calls": callCap,
		"max_nano_usd": comparisonBudgetNanoUSD, "reference_sha256": frozenReferenceSHA, "model": shared.GeminiFlashModel,
		"api": "v1beta", "sdk": "google.golang.org/genai v1.52.1", "transport": "direct HTTPS HTTP/1.1 only",
		"files_sha256": frozenFiles, "docs": docHashes, "mode": mode,
		"call_timeout_ms": experimentCallTimeout.Milliseconds(), "lot_timeout_ms": lotTimeout.Milliseconds()}))
	ctx, cancel := context.WithTimeoutCause(context.Background(), lotTimeout, errInventoryLotDeadline)
	defer cancel()
	if mode == "d23_c_read" {
		require.NoError(t, p.probe(ctx, docs[0]))
		return
	}
	if mode == "d23_c_full" {
		require.NoError(t, p.runDocument(ctx, docs[0], "C", p.experiment))
		return
	}
	if err := p.run(ctx, docs); err != nil {
		t.Fatal(err)
	}
}

func readLocalPilotKey(t *testing.T, path string) string {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatal("test credential must be a private regular file (0600)")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal("could not open test credential")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		t.Fatal("test credential file changed during open")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 1024))
	key := strings.TrimSpace(string(raw))
	if err != nil || key == "" || len(raw) == 1024 || strings.ContainsAny(key, " \r\n\t") {
		t.Fatal("test credential is empty or malformed")
	}
	return key
}

func TestInventoryPilotLedger(t *testing.T) {
	now := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
	makeUse := func(input, text, thinking int32) *genai.GenerateContentResponseUsageMetadata {
		return &genai.GenerateContentResponseUsageMetadata{PromptTokenCount: input, CandidatesTokenCount: text,
			ThoughtsTokenCount: thinking, TotalTokenCount: input + text + thinking}
	}
	t.Run("global cap across arms", func(t *testing.T) {
		l := inventoryPilotLedger{now: now}
		for i := range inventoryPilotMaxCalls {
			require.NoError(t, l.begin(experimentPDFInput, 8192))
			cost, err := l.settle(makeUse(100, 90, 10), experimentPDFInput, 8192)
			require.NoError(t, err)
			require.Equal(t, int64(450_000), cost, i)
		}
		require.Error(t, l.begin(experimentTextInput, 4096))
		require.Equal(t, int64(7_200_000), l.spent)
	})
	t.Run("missing and excessive consumption are terminal", func(t *testing.T) {
		l := inventoryPilotLedger{now: now}
		require.NoError(t, l.begin(experimentPDFInput, 8192))
		_, err := l.settle(nil, experimentPDFInput, 8192)
		require.Error(t, err)
		_, err = l.settle(makeUse(experimentPDFInput+1, 20, 0), experimentPDFInput, 8192)
		require.Error(t, err)
		require.Error(t, l.begin(experimentTextInput, 4096))
		require.Equal(t, 1, l.calls)
	})
	t.Run("upfront next-call budget", func(t *testing.T) {
		l := inventoryPilotLedger{now: now, calls: 7, spent: comparisonBudgetNanoUSD - 60_719_999}
		require.Error(t, l.begin(experimentPDFInput, 8192))
		require.Equal(t, 7, l.calls)
		require.NoError(t, l.begin(experimentTextInput, 4096))
	})
}

func TestInventoryPilotOffline(t *testing.T) {
	docs := []comparisonDocument{inventoryDocument(t, "D23"), inventoryDocument(t, "D09")}
	for _, stop := range []string{"", "inventory_blind_read"} {
		t.Run("stop_"+stop, func(t *testing.T) {
			var trace strings.Builder
			p := &inventoryPilot{ledger: inventoryPilotLedger{now: time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)},
				out: json.NewEncoder(&trace), gate: &extractionTransport{}}
			var called []string
			fixture := newInventoryFixture(t, docs[0])
			p.send = func(ctx context.Context, stage string, messages []*genai.Content, cfg *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
				called = append(called, stage)
				if stage == "current_extract" {
					docSHA := digest(messages[0].Parts[0].InlineData.Data)
					for _, doc := range docs {
						if doc.SHA256 == docSHA {
							fixture = newInventoryFixture(t, doc)
						}
					}
				}
				stages := fixture.stages()
				if stage == "current_extract" || stage == "current_verify" {
					candidates, profiles, err := inventoryCandidates(fixture.first, fixture.second, fixture.doc.Pages)
					require.NoError(t, err)
					sealed, err := reconcileInventory(fixture.doc.SHA256, fixture.doc.Pages, candidates, profiles, fixture.review)
					require.NoError(t, err)
					body, err := sealed.open(fixture.doc.SHA256)
					require.NoError(t, err)
					result, err := assembleInventoryDraft(body, fixture.draft)
					require.NoError(t, err)
					stages["current_extract"] = result
					raw := factCheckFixtureResponse(result.CriticalFacts)
					var report factCheckResult
					require.NoError(t, json.Unmarshal([]byte(raw), &report))
					for field := range financialTargets(result) {
						report.Financial = append(report.Financial, financialCheck{Field: field, Status: "SUPPORTED",
							Evidence: []shared.PDFPassage{result.CriticalFacts[0].Evidence}})
					}
					stages["current_verify"] = report
				}
				resp, err := inventorySimulation(t, stages)(ctx, stage, messages, cfg)
				if stage == stop {
					resp.UsageMetadata = nil
				}
				return resp, err
			}
			err := p.run(context.Background(), docs)
			one := []string{"current_extract", "current_verify", "inventory_read", "inventory_blind_read", "inventory_source_review", "inventory_write", "inventory_final_review"}
			if stop == "" {
				require.NoError(t, err)
				require.Equal(t, append(append([]string{}, one...), one...), called)
				require.Equal(t, 14, p.ledger.calls)
				require.Equal(t, int64(6_300_000), p.ledger.spent)
			} else {
				require.ErrorContains(t, err, "technical stop")
				require.Equal(t, one[:4], called)
				require.NotContains(t, trace.String(), docs[1].ID)
			}
		})
	}
}

func TestInventoryPilotProbeOffline(t *testing.T) {
	doc := inventoryDocument(t, "D23")
	f := newInventoryFixture(t, doc)
	for _, timeout := range []bool{false, true} {
		t.Run(fmt.Sprintf("timeout_%t", timeout), func(t *testing.T) {
			var trace strings.Builder
			p := &inventoryPilot{ledger: inventoryPilotLedger{now: time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC), limit: 1},
				out: json.NewEncoder(&trace), gate: &extractionTransport{}}
			p.send = func(ctx context.Context, stage string, messages []*genai.Content, cfg *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
				require.Equal(t, "inventory_read", stage)
				deadline, ok := ctx.Deadline()
				require.True(t, ok)
				require.Greater(t, time.Until(deadline), 140*time.Second)
				require.LessOrEqual(t, time.Until(deadline), experimentCallTimeout)
				if timeout {
					return nil, context.DeadlineExceeded
				}
				return inventorySimulation(t, f.stages())(ctx, stage, messages, cfg)
			}
			err := p.probe(context.Background(), doc)
			require.Equal(t, 1, p.ledger.calls)
			require.NotContains(t, trace.String(), "inventory_blind_read")
			if timeout {
				require.Error(t, err)
				require.True(t, p.ledger.awaiting)
				require.Contains(t, trace.String(), "\"unsettled_reserve_nano_usd\":60720000")
				require.Zero(t, p.ledger.spent)
			} else {
				require.NoError(t, err)
				require.Contains(t, trace.String(), "inventory_returned")
			}
			require.Error(t, p.ledger.begin(experimentPDFInput, 8192))
		})
	}
}
