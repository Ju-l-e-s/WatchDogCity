package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/watchdog/shared"
)

// Restrict automatic intake to future municipal councils with a known date.
func allowsMunicipalCouncil(council CouncilListing) bool {
	if council.Category != "Conseil municipal" || !shared.DocumentScopeAllows(council.CouncilID) {
		return false
	}
	if os.Getenv("DOCUMENT_API_COUNCIL") != "*" {
		return true
	}
	since, err := time.Parse(time.DateOnly, os.Getenv("DOCUMENT_API_FROM_DATE"))
	date, dateErr := time.Parse(time.DateOnly, council.Date)
	return err == nil && dateErr == nil && council.DateFromTitle && council.Unambiguous && !date.Before(since)
}

func municipalManifest(ctx context.Context, pdfs []PDFItem, previous types.AttributeValue) (*types.AttributeValueMemberM, error) {
	if previous != nil {
		pins, ok := previous.(*types.AttributeValueMemberM)
		if !ok || len(pins.Value) != len(pdfs) {
			return nil, fmt.Errorf("invalid stored PDF authorization manifest")
		}
		for _, pdf := range pdfs {
			pin, ok := pins.Value[pdf.URL].(*types.AttributeValueMemberS)
			if !ok || len(pin.Value) != 64 || !shared.MunicipalPDFURL(pdf.URL) {
				return nil, fmt.Errorf("stored PDF authorization manifest changed")
			}
		}
		return pins, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	pins := &types.AttributeValueMemberM{Value: make(map[string]types.AttributeValue, len(pdfs))}
	for _, pdf := range pdfs {
		pin, err := municipalDigest(ctx, client, pdf.URL)
		if err != nil {
			return nil, fmt.Errorf("authorize %s: %w", deliberationID(pdf.URL), err)
		}
		pins.Value[pdf.URL] = &types.AttributeValueMemberS{Value: pin}
	}
	return pins, nil
}

func municipalDigest(ctx context.Context, client *http.Client, source string) (string, error) {
	if !shared.MunicipalPDFURL(source) {
		return "", fmt.Errorf("source URL outside municipal PDF archive")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "WatchDogCity/1.0 (+https://github.com/Ju-l-e-s/WatchDogCity)")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("municipal HTTP status %d", resp.StatusCode)
	}
	const limit = 20 << 20
	header := make([]byte, 5)
	if _, err = io.ReadFull(resp.Body, header); err != nil || !bytes.Equal(header, []byte("%PDF-")) {
		return "", fmt.Errorf("invalid municipal PDF header")
	}
	hash := sha256.New()
	hash.Write(header)
	n, err := io.Copy(hash, io.LimitReader(resp.Body, limit-int64(len(header))+1))
	if err != nil || n+int64(len(header)) > limit {
		return "", fmt.Errorf("unreadable or oversized municipal PDF")
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}
