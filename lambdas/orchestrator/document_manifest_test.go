package main

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type manifestTransport func(*http.Request) (*http.Response, error)

func (f manifestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestMunicipalManifestPinsAndReuse(t *testing.T) {
	const source = "https://www.mairie-begles.fr/app/uploads/2026/11/test.pdf"
	calls := 0
	client := &http.Client{Transport: manifestTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if !strings.HasPrefix(req.UserAgent(), "WatchDogCity/") {
			t.Fatal("missing municipal client identification")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("%PDF-test"))}, nil
	})}
	if _, err := municipalDigest(t.Context(), client, "https://www.mairie-begles.fr.example/app/uploads/test.pdf"); err == nil || calls != 0 {
		t.Fatal("unexpected source accepted")
	}
	pin, err := municipalDigest(t.Context(), client, source)
	if err != nil || len(pin) != 64 || calls != 1 {
		t.Fatal(pin, err, calls)
	}
	stored := &types.AttributeValueMemberM{Value: map[string]types.AttributeValue{source: &types.AttributeValueMemberS{Value: pin}}}
	if got, err := municipalManifest(t.Context(), []PDFItem{{URL: source}}, stored); err != nil || got != stored {
		t.Fatal(err)
	}
	if _, err := municipalManifest(t.Context(), []PDFItem{{URL: source + "-changed.pdf"}}, stored); err == nil {
		t.Fatal("URL change accepted")
	}
}

func TestAutomaticIntakeStartsAtAuthorizedDate(t *testing.T) {
	t.Setenv("DOCUMENT_API_COUNCIL", "*")
	t.Setenv("DOCUMENT_API_FROM_DATE", "2027-02-08")
	c := CouncilListing{CouncilID: "https://www.mairie-begles.fr/acte/", Category: "Conseil municipal", Date: "2027-02-08", DateFromTitle: true, Unambiguous: true}
	if !allowsMunicipalCouncil(c) {
		t.Fatal("eligible council blocked")
	}
	c.Date = "2026-12-14"
	if allowsMunicipalCouncil(c) {
		t.Fatal("historical council admitted")
	}
	c.Date = "2027-04-01"
	c.Unambiguous = false
	if allowsMunicipalCouncil(c) {
		t.Fatal("ambiguous council admitted")
	}
}
