package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

// Overlay only. Replay an independently pinned response with no live client.
func TestLocalReceipt(t *testing.T) {
	t.Setenv("DOCUMENT_REVIEW_CONTRACT", "v3")
	read := func(name string) []byte {
		b, err := os.ReadFile(os.Getenv(name))
		require.NoError(t, err)
		return b
	}
	s := pdfSession{document: true}
	if os.Getenv("BENCH_CURRENT") == "1" {
		s.policy = materialPolicy
	}
	data := read("BENCH_PDF")
	if os.Getenv("BENCH_PREINDEX") == "1" {
		require.NotNil(t, inventoryReader)
		require.NoError(t, s.indexDocument(t.Context(), data))
	}
	candidate, err := s.prepare(t.Context(), factCheckResponse(string(read("BENCH_DRAFT"))), data)
	require.NoError(t, err)
	raw := read("BENCH_RAW")
	require.Equal(t, os.Getenv("BENCH_RECEIPT"), digest(raw))
	model := os.Getenv("BENCH_MODEL")
	calls := 0
	err = s.verifyWith(t.Context(), nil, data, candidate, model, func(_ context.Context, q documentRequest) (documentReply, error) {
		calls++
		require.Equal(t, os.Getenv("BENCH_SOURCE"), digest(q.PDF))
		require.Equal(t, os.Getenv("BENCH_PROMPT"), digest([]byte(q.Prompt)))
		var text string
		switch model {
		case "gemini-3.8-flash":
			var response genai.GenerateContentResponse
			require.NoError(t, json.Unmarshal(raw, &response))
			require.Equal(t, model, response.ModelVersion)
			require.NotEmpty(t, response.ResponseID)
			require.Len(t, response.Candidates, 1)
			text, err = shared.GeminiJSONText(&response)
			require.NoError(t, err)
		case solModel:
			var response solResponse
			require.True(t, uniqueKeys(string(raw)))
			require.NoError(t, json.Unmarshal(raw, &response))
			text, err = response.message(response.Usage.Input, 12288)
			require.NoError(t, err)
		default:
			t.Fatal("unknown model")
		}
		require.Equal(t, os.Getenv("BENCH_VERDICT"), digest([]byte(text)))
		return documentReply{Model: model, Revision: q.Revision, Complete: true, JSON: text}, nil
	})
	require.Equal(t, 1, calls)
	if err != nil {
		require.False(t, candidate.SourceFacts.Reviewed())
		require.True(t, errors.Is(err, errFactCheckReview) || errors.Is(err, errFactCheckIncomplete) || errors.Is(err, errFactCheckRejected))
		require.NoError(t, os.WriteFile(os.Getenv("BENCH_HOLD"), []byte(err.Error()), 0600))
		return
	}
	require.True(t, candidate.SourceFacts.Reviewed())
	require.Equal(t, os.Getenv("BENCH_VERDICT"), candidate.SourceFacts.ResponseSHA256)
	candidate.FactCheckedAt = os.Getenv("BENCH_TIME")
	db := &mockDDB{}
	h := WorkerHandler{ddb: db}
	msg := SQSPayload{CouncilID: "offline", PDFURL: "https://example.invalid/" + os.Getenv("BENCH_CASE") + ".pdf"}
	require.NoError(t, h.handleRecord(t.Context(), msg, candidate, "offline"))
	b, err := attributevalue.MarshalMapJSON(db.putItemInput.Item)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(os.Getenv("BENCH_ITEM"), b, 0600))
}
