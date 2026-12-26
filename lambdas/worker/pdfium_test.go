//go:build pdfium

package main

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPDFiumIsolation(t *testing.T) {
	data := syntheticTextPDF("Exemple municipal")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := readInventory(ctx, data)
	require.ErrorIs(t, err, errInventory)
	_, err = readInventory(t.Context(), []byte("%PDF-invalid"))
	require.ErrorIs(t, err, errInventory)
	for _, text := range []string{"Exemple municipal", "Autre acte"} {
		pages, err := readInventory(t.Context(), syntheticTextPDF(text))
		require.NoError(t, err)
		require.Len(t, pages, 1)
		require.Equal(t, text, pages[0].text)
	}
}

func TestPDFiumPreflight(t *testing.T) {
	s := pdfSession{document: true}
	_, err := s.extract(t.Context(), "", []byte("%PDF-invalid"))
	require.ErrorIs(t, err, errFactCheckReview)
	data := syntheticTextPDF("Exemple municipal")
	require.NoError(t, s.indexDocument(t.Context(), data))
	require.ErrorIs(t, s.indexDocument(t.Context(), syntheticTextPDF("Autre texte")), errFactCheckReview)
}

func TestFooterEvidence(t *testing.T) {
	require.True(t, insideFooter(500, 440, 380, 90))
	require.False(t, insideFooter(500, 501, 420, 90))  // overlaps the closing line
	require.False(t, insideFooter(500, 450, 50, 90))   // full-page scan
	require.False(t, insideFooter(500, 440, 380, 400)) // table
	a := []string{"one", "two", "three"}
	pin := digest([]byte("one,two,three"))
	require.True(t, knownFooter(a, pin))
	require.False(t, knownFooter(a, ""))
	require.False(t, knownFooter(a[:2], pin))
	require.False(t, knownFooter(append(a, "clause"), pin))
	require.False(t, knownFooter([]string{"one", "changed", "three"}, pin))
}
