package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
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
	comparisonMaxCalls      = 12
	comparisonInputReserve  = 40_000
	comparisonBudgetNanoUSD = 1_000_000_000
	comparisonHost          = "generativelanguage.googleapis.com"
	frozenReferenceSHA      = "bdb67392e891e5499b870ea098f21168ff1ae62bc4511fc10fbe982d3472889a"
	frozenBaselineSHA       = "1a99a278b0948989b6b48b7884bb34aa4cf669c353d3d96666efd0abd5640db3"
)

type extractionArm struct {
	id, model string
	level     genai.ThinkingLevel
}

var extractionArms = []extractionArm{
	{"A", shared.PDFExtractionModel, genai.ThinkingLevelMinimal},
	{"B", shared.GeminiFlashModel, genai.ThinkingLevelLow},
	{"C", shared.PDFExtractionModel, genai.ThinkingLevelLow},
}

func (a extractionArm) config() *genai.GenerateContentConfig {
	// Use the production wire schema and limit. Override only the reasoning
	// level because the production helper pins Flash-Lite to MINIMAL.
	cfg := shared.GeminiJSONConfig(a.model, a.level, deliberationSchema, pdfExtractionMaxTokens)
	cfg.ThinkingConfig = &genai.ThinkingConfig{ThinkingLevel: a.level}
	return cfg
}

func (a extractionArm) costNanoUSD(input, output int64, now time.Time) int64 {
	if a.model == shared.PDFExtractionModel {
		return input*300 + output*2500
	}
	if now.Before(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		return input*750 + output*3750
	}
	return input*1500 + output*7500
}

type extractionLedger struct {
	now      time.Time
	calls    int
	spent    int64
	reserved int64
	awaiting bool
}

func (l *extractionLedger) begin(arm extractionArm) error {
	if l.awaiting {
		return fmt.Errorf("comparison stopped: previous usage unavailable")
	}
	if l.calls >= comparisonMaxCalls {
		return fmt.Errorf("comparison SDK call cap reached")
	}
	l.reserved = arm.costNanoUSD(comparisonInputReserve, pdfExtractionMaxTokens, l.now)
	if l.spent+l.reserved > comparisonBudgetNanoUSD {
		return fmt.Errorf("comparison budget reserve would exceed 1 USD")
	}
	l.calls++
	l.awaiting = true
	return nil
}

func (l *extractionLedger) settle(arm extractionArm, u *genai.GenerateContentResponseUsageMetadata) (int64, error) {
	if !l.awaiting || u == nil || u.PromptTokenCount <= 0 || u.CandidatesTokenCount < 0 || u.ThoughtsTokenCount < 0 ||
		u.TotalTokenCount <= 0 || u.CachedContentTokenCount < 0 || u.CachedContentTokenCount > u.PromptTokenCount ||
		u.ToolUsePromptTokenCount != 0 {
		return 0, fmt.Errorf("comparison stopped: usage missing or unexpected")
	}
	input := int64(u.PromptTokenCount)
	output := int64(u.CandidatesTokenCount) + int64(u.ThoughtsTokenCount)
	if input+output != int64(u.TotalTokenCount) || input > comparisonInputReserve || output > pdfExtractionMaxTokens {
		return 0, fmt.Errorf("comparison stopped: usage outside evaluated bounds")
	}
	// Charge full input price even in the presence of implicit cache hits.
	cost := arm.costNanoUSD(input, output, l.now)
	if cost > l.reserved || l.spent+cost > comparisonBudgetNanoUSD {
		return 0, fmt.Errorf("comparison stopped: spend exceeds reserve")
	}
	l.spent += cost
	l.awaiting = false
	return cost, nil
}

type extractionTransport struct {
	next http.RoundTripper
	extractionDispatch
}

type extractionDispatch struct {
	path   string
	used   bool
	status int
}

var errComparisonEndpoint = errors.New("comparison denied unexpected HTTP request")

func newExtractionComparisonHTTPTransport() *http.Transport {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	// Keep the HTTP handler and TLS ALPN in agreement. Fresh connections
	// also prevent net/http from replaying requests on recycled connections.
	return &http.Transport{
		DialContext:           dialer.DialContext,
		Protocols:             protocols,
		TLSClientConfig:       &tls.Config{NextProtos: []string{"http/1.1"}},
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
		DisableKeepAlives:     true,
	}
}

func (g *extractionTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if g.used || r.Method != http.MethodPost || r.URL.Scheme != "https" || r.URL.Host != comparisonHost ||
		r.URL.Path != g.path || g.path == "" || r.URL.User != nil {
		return nil, errComparisonEndpoint
	}
	g.used = true
	resp, err := g.next.RoundTrip(r)
	if resp != nil {
		g.status = resp.StatusCode
	}
	return resp, err
}

func (g *extractionTransport) begin(arm extractionArm) {
	g.extractionDispatch = extractionDispatch{path: "/v1beta/models/" + arm.model + ":generateContent"}
}

func runExtractionComparisonCall(ctx context.Context, log *json.Encoder, ledger *extractionLedger, gate *extractionTransport,
	client *genai.Client, arm extractionArm, doc comparisonDocument) error {
	if err := ledger.begin(arm); err != nil {
		return err
	}
	gate.begin(arm)
	row := map[string]any{"case": doc.ID, "pdf_sha256": doc.SHA256, "arm": arm.id,
		"requested_model": arm.model, "thinking_level": arm.level, "sdk_call": ledger.calls}
	if err := log.Encode(map[string]any{"kind": "dispatch", "request": row}); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	start := time.Now()
	resp, callErr := client.Models.GenerateContent(ctx, arm.model, pdfExtractionContents(doc.pdf), arm.config())
	row["kind"], row["http_dispatched"] = "response", gate.used
	row["duration_ms"] = time.Since(start).Milliseconds()
	if gate.status != 0 {
		row["http_status"] = gate.status
	}
	if callErr != nil || resp == nil {
		err := recordComparisonError(row, gate.extractionDispatch, callErr)
		if logErr := log.Encode(row); logErr != nil {
			return errors.Join(err, logErr)
		}
		return err
	}

	row["model_version"], row["usage"] = resp.ModelVersion, resp.UsageMetadata
	var text string
	if len(resp.Candidates) > 0 && resp.Candidates[0] != nil {
		candidate := resp.Candidates[0]
		row["finish_reason"] = candidate.FinishReason
		if candidate.Content != nil {
			for _, part := range candidate.Content.Parts {
				if part != nil && !part.Thought {
					text += part.Text
				}
			}
		}
		row["raw_text"] = text
		row["json_valid"] = json.Valid([]byte(text))
	}
	switch {
	case strings.TrimSpace(text) == "":
		row["error_class"] = "empty_generation"
	case !json.Valid([]byte(text)):
		row["error_class"] = "invalid_generation_json"
	}
	cost, usageErr := ledger.settle(arm, resp.UsageMetadata)
	var stopErr error
	if usageErr != nil {
		row["budget_error"] = "usage_unavailable_or_outside_envelope"
		stopErr = usageErr
	} else {
		row["cost_estimated_usd"] = float64(cost) / 1e9
		row["cumulative_estimated_usd"] = float64(ledger.spent) / 1e9
	}
	if resp.ModelVersion != arm.model {
		row["model_error"] = "unconfirmed_model_version"
		stopErr = errors.Join(stopErr, errors.New("comparison stopped: model version could not be attributed"))
	}
	return errors.Join(stopErr, log.Encode(row))
}

type comparisonDocument struct {
	pilotDocument
	pdf []byte
}

func extractionComparisonCorpus(t *testing.T) []comparisonDocument {
	t.Helper()
	raw, err := os.ReadFile("corpus/pilot_2026-11.json")
	require.NoError(t, err)
	require.Equal(t, frozenReferenceSHA, digest(raw))
	var manifest struct{ Documents []pilotDocument }
	require.NoError(t, json.Unmarshal(raw, &manifest))
	require.Len(t, manifest.Documents, 4)
	var docs []comparisonDocument
	var groups, secondary int
	schema, err := json.Marshal(deliberationSchema)
	require.NoError(t, err)
	for _, spec := range manifest.Documents {
		pdf, err := os.ReadFile(filepath.Join("corpus/fixtures/pilot-2026-11", spec.ID))
		require.NoError(t, err)
		require.Equal(t, spec.SHA256, digest(pdf))
		docs = append(docs, comparisonDocument{pilotDocument: spec, pdf: pdf})
		groups += len(spec.Facts)
		secondary += len(spec.Discrepancies) + len(spec.Secondary)
		require.LessOrEqual(t, spec.Pages*1120+len(deliberationPrompt)+len(schema)+1024, comparisonInputReserve,
			"%s exceeds the estimated input envelope", spec.ID)
	}
	require.Equal(t, 20, groups)
	require.Equal(t, 2, secondary)
	return docs
}

// This is an opt-in test entry point for the separately authorized live lot.
// The default test suite exercises only the offline checks below.
func TestAuthorizedExtractionComparison(t *testing.T) {
	if os.Getenv("WATCHDOG_AUTHORIZED_EXTRACTION_ABC") != "1" {
		t.Skip("explicit authorization required for the live extraction comparison")
	}
	apiKey := os.Getenv("GEMINI_API_KEY")
	require.NotEmpty(t, apiKey, "set the credential outside the conversation")
	path := os.Getenv("WATCHDOG_EXTRACTION_COMPARISON_OUTPUT")
	require.True(t, filepath.IsAbs(path), "set an absolute path to a new private output file")
	docs := extractionComparisonCorpus(t)

	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	require.NoError(t, err)
	defer func() { require.NoError(t, out.Close()) }()
	log := json.NewEncoder(out)
	schema, err := json.Marshal(deliberationSchema)
	require.NoError(t, err)
	ledger := extractionLedger{now: time.Now().UTC()}
	require.NoError(t, log.Encode(map[string]any{
		"kind": "comparison", "date": ledger.now, "prompt_sha256": digest([]byte(deliberationPrompt)),
		"schema_sha256": digest(schema), "reference_sha256": frozenReferenceSHA,
		"max_sdk_calls": comparisonMaxCalls, "budget_usd": 1, "input_reserve": comparisonInputReserve,
		"max_output_tokens": pdfExtractionMaxTokens,
	}))

	transport := newExtractionComparisonHTTPTransport()
	defer transport.CloseIdleConnections()
	gate := &extractionTransport{next: transport}
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey: apiKey, Backend: genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{APIVersion: "v1beta", BaseURL: "https://" + comparisonHost},
		HTTPClient: &http.Client{Transport: gate, Timeout: 120 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
	})
	if err != nil {
		row := map[string]any{"kind": "error", "stage": "client_init"}
		safe := recordComparisonError(row, extractionDispatch{}, err)
		require.NoError(t, log.Encode(row))
		t.Fatal(safe)
	}
	for i, doc := range docs {
		for j := range extractionArms {
			arm := extractionArms[(i+j)%len(extractionArms)]
			// Print only the safe error summary. Testify can display the
			// wrapped SDK error with its free-form message.
			if err := runExtractionComparisonCall(context.Background(), log, &ledger, gate, client, arm, doc); err != nil {
				t.Fatal(err.Error())
			}
		}
	}
}

func TestExtractionArmsSerializedBySDK(t *testing.T) {
	var requests []map[string]json.RawMessage
	gate := extractionTransport{next: workerMigrationTransport(func(req *http.Request) (*http.Response, error) {
		var body map[string]json.RawMessage
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			return nil, err
		}
		requests = append(requests, body)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"modelVersion":"fixture"}`))}, nil
	})}
	ctx := context.Background()
	client, err := genai.NewClient(ctx, &genai.ClientConfig{APIKey: "fixture",
		Backend: genai.BackendGeminiAPI, HTTPOptions: genai.HTTPOptions{APIVersion: "v1beta", BaseURL: "https://" + comparisonHost},
		HTTPClient: &http.Client{Transport: &gate}})
	require.NoError(t, err)
	for _, a := range extractionArms {
		gate.begin(a)
		_, err := client.Models.GenerateContent(ctx, a.model, pdfExtractionContents([]byte("%PDF-test")), a.config())
		require.NoError(t, err)
	}
	require.Len(t, requests, 3)
	for i, expected := range []string{"MINIMAL", "LOW", "LOW"} {
		var cfg map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(requests[i]["generationConfig"], &cfg))
		require.JSONEq(t, fmt.Sprintf(`{"thinkingLevel":%q}`, expected), string(cfg["thinkingConfig"]))
		require.NotContains(t, cfg, "temperature")
		require.JSONEq(t, "8192", string(cfg["maxOutputTokens"]))
		delete(cfg, "thinkingConfig")
		rest, err := json.Marshal(cfg)
		require.NoError(t, err)
		requests[i]["generationConfig"] = rest
		require.Equal(t, requests[0], requests[i], "only model and reasoning may differ")
	}
}

func TestExtractionComparisonOffline(t *testing.T) {
	docs := extractionComparisonCorpus(t)
	want := extractionArms[0].config()
	for _, arm := range extractionArms {
		cfg := arm.config()
		require.Equal(t, arm.level, cfg.ThinkingConfig.ThinkingLevel)
		cfg.ThinkingConfig = want.ThinkingConfig
		require.Equal(t, want, cfg)
		require.Equal(t, deliberationPrompt, pdfExtractionContents(docs[0].pdf)[0].Parts[1].Text)
	}
	now := time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)
	require.EqualValues(t, 502_720_000, 4*(2*extractionArms[0].costNanoUSD(comparisonInputReserve, pdfExtractionMaxTokens, now)+
		extractionArms[1].costNanoUSD(comparisonInputReserve, pdfExtractionMaxTokens, now)))
	ledger := extractionLedger{now: now}
	for i := 0; i < comparisonMaxCalls; i++ {
		arm := extractionArms[i%3]
		require.NoError(t, ledger.begin(arm))
		_, err := ledger.settle(arm, &genai.GenerateContentResponseUsageMetadata{
			PromptTokenCount: 40000, CandidatesTokenCount: 3192, ThoughtsTokenCount: 5000, TotalTokenCount: 48192,
		})
		require.NoError(t, err)
	}
	require.ErrorContains(t, ledger.begin(extractionArms[0]), "cap")
	ledger = extractionLedger{now: now, spent: comparisonBudgetNanoUSD - 1}
	require.ErrorContains(t, ledger.begin(extractionArms[0]), "budget")
	ledger = extractionLedger{now: now}
	require.NoError(t, ledger.begin(extractionArms[0]))
	_, err := ledger.settle(extractionArms[0], nil)
	require.ErrorContains(t, err, "usage")
	require.ErrorContains(t, ledger.begin(extractionArms[0]), "previous usage")

	calls := 0
	gate := extractionTransport{next: workerMigrationTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 429}, nil
	})}
	gate.begin(extractionArms[1])
	blocked, err := http.NewRequest(http.MethodPost, "https://api.brevo.com"+gate.path, nil)
	require.NoError(t, err)
	_, err = gate.RoundTrip(blocked)
	require.Error(t, err)
	allowed, err := http.NewRequest(http.MethodPost, "https://"+comparisonHost+gate.path, nil)
	require.NoError(t, err)
	_, err = gate.RoundTrip(allowed)
	require.NoError(t, err)
	_, err = gate.RoundTrip(allowed)
	require.Error(t, err)
	require.Equal(t, 1, calls)
}
