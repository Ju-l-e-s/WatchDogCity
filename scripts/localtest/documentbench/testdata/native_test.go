package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// Overlay only. Stop at the actual transport boundary, before any response.
func TestLocalDocumentRequest(t *testing.T) {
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
	calls := 0
	err = s.verifyWith(t.Context(), nil, data, candidate, "offline", func(_ context.Context, q documentRequest) (documentReply, error) {
		calls++
		body, err := solBody(q)
		require.NoError(t, err)
		b, err := json.Marshal(map[string]any{"sol_count": body, "prompt": q.Prompt, "schema": q.Schema, "sha256": digest(q.PDF)})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(os.Getenv("BENCH_REQUEST"), b, 0600))
		return documentReply{}, errFactCheckIncomplete
	})
	require.ErrorIs(t, err, errFactCheckIncomplete)
	require.Equal(t, 1, calls)
	require.False(t, candidate.SourceFacts.Reviewed())
}
