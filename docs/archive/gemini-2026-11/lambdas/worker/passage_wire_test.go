package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

// Inspect the SDK's HTTP representation. The fake recipient has no network transport.
func inspectPassageWire(t *testing.T, cases []passageCase, outputLimit int32) map[string]string {
	t.Helper()
	hashes := map[string]string{}
	var current passageCase
	gate := extractionTransport{next: workerMigrationTransport(func(req *http.Request) (*http.Response, error) {
		raw, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		var envelope map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &envelope))
		require.Len(t, envelope, 2)
		var contents []genai.Content
		require.NoError(t, json.Unmarshal(envelope["contents"], &contents))
		require.Len(t, contents, 1)
		parts := contents[0].Parts
		require.GreaterOrEqual(t, len(parts), 3)
		require.Equal(t, current.sample.SHA256, digest(parts[0].InlineData.Data))
		require.Equal(t, "application/pdf", parts[0].InlineData.MIMEType)
		var text strings.Builder
		for _, p := range parts[1:] {
			require.Nil(t, p.InlineData)
			text.WriteString(p.Text)
		}
		outsidePDF := canonicalQuote(text.String())
		for _, group := range [][]pilotAnnotation{current.sample.Facts, current.sample.Discrepancies, current.sample.Secondary} {
			for _, a := range group {
				for _, e := range a.Evidence {
					if e.Passage != "" {
						require.NotContains(t, outsidePDF, canonicalQuote(e.Passage))
					}
				}
			}
		}
		if current.variant == "omission" {
			pat := map[string]string{"D07": `(?i)(?:21.{0,16}22|22)\s*(?:janvier|/0?1)\b`, "D09": `(?i)16\s*(?:novembre|/11)[ /]+2026`, "D10": `(?i)1[ ,.  ]?200[ ,.  ]?000|120000000|1[,.]2\s*(?:m€|million)`, "D23": `(?i)(?:six|6)\s+mois`}[current.sample.ID[:3]]
			require.False(t, regexp.MustCompile(pat).MatchString(outsidePDF), "removed answer in HTTP text for %s", current.sample.ID)
		}
		var normalized any
		require.NoError(t, json.Unmarshal(raw, &normalized))
		canonical, err := json.Marshal(normalized)
		require.NoError(t, err)
		key := current.sample.ID + "/" + current.variant
		hashes[key] = digest(canonical)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"modelVersion":"fixture"}`))}, nil
	})}
	ctx := context.Background()
	client, err := genai.NewClient(ctx, &genai.ClientConfig{APIKey: "fixture", Backend: genai.BackendGeminiAPI, HTTPOptions: genai.HTTPOptions{APIVersion: "v1beta", BaseURL: "https://" + comparisonHost}, HTTPClient: &http.Client{Transport: &gate}})
	require.NoError(t, err)
	for _, c := range cases {
		current = c
		parts, err := passageContents(c.sample, c.candidate, c.regions)
		require.NoError(t, err)
		gate.begin(extractionArm{model: shared.GeminiFlashModel})
		cfg := passageConfig()
		cfg.MaxOutputTokens = outputLimit
		_, err = client.Models.GenerateContent(ctx, shared.GeminiFlashModel, parts, cfg)
		require.NoError(t, err)
	}
	return hashes
}
func verifyFrozenPassageWire(t *testing.T, cases []passageCase) {
	t.Helper()
	check := func(name string, cases []passageCase, limit int32) {
		got := inspectPassageWire(t, cases, limit)
		data, err := os.ReadFile("corpus/fixtures/passage-review/" + name)
		require.NoError(t, err)
		var want map[string]string
		require.NoError(t, json.Unmarshal(data, &want))
		require.Len(t, want, 12)
		require.Equal(t, want, got)
	}
	check("wire-table-sha256.json", cases, passageConfig().MaxOutputTokens)
	baseline := slices.Clone(cases)
	for i, c := range baseline {
		baseline[i].regions = slices.Clone(c.regions)
		for j := range baseline[i].regions {
			r := &baseline[i].regions[j]
			r.table = nil
			r.tableIssue = ""
		}
	}
	check("wire-sha256.json", baseline, 4096)
}
func TestPassageWireNoContamination(t *testing.T) { verifyFrozenPassageWire(t, makePassageCases(t)) }
