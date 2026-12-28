package main

import (
	"bytes"
	"context"
	"maps"
	"os"
	"regexp"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/watchdog/shared"
)

// External transport requires an operator-approved digest. A municipal URL
// is a source identifier, not authorization to disclose the downloaded PDF.
func approvedDocument(b []byte) bool {
	return len(b) > 0 && digest(b) == os.Getenv("DOCUMENT_REDACTED_SHA256")
}

// The approval map is written by the trusted intake, never by SQS.
// Bind each disclosure to this council, expected ID, exact URL and bytes.
func (h *WorkerHandler) approvedSource(ctx context.Context, msg SQSPayload, source []byte) bool {
	if len(source) == 0 || !shared.MunicipalPDFURL(msg.PDFURL) {
		return false
	}
	u := attemptUpdate(msg, msg.owner)
	out, err := h.ddb.GetItem(ctx, &dynamodb.GetItemInput{TableName: u.TableName, Key: u.Key, ConsistentRead: aws.Bool(true), ProjectionExpression: aws.String("expected_pdf_ids, approved_pdf_sha256")})
	if err != nil || out == nil {
		return false
	}
	ids, ok := out.Item["expected_pdf_ids"].(*types.AttributeValueMemberL)
	pins, valid := out.Item["approved_pdf_sha256"].(*types.AttributeValueMemberM)
	if !ok || !valid {
		return false
	}
	pin, ok := pins.Value[msg.PDFURL].(*types.AttributeValueMemberS)
	if !ok || pin.Value != digest(source) {
		return false
	}
	for _, v := range ids.Value {
		if id, ok := v.(*types.AttributeValueMemberS); ok && id.Value == deliberationID(msg.PDFURL) {
			return true
		}
	}
	return false
}

func (h *WorkerHandler) reviewInput(ctx context.Context, msg SQSPayload, source []byte) (pdf []byte, origin string, err error) {
	if os.Getenv("DOCUMENT_AUTHORIZATION") == "council" || os.Getenv("AWS_LAMBDA_FUNCTION_NAME") != "" {
		if !h.approvedSource(ctx, msg, source) {
			return nil, "", inventoryHold("unapproved council document")
		}
		return source, "", nil
	}
	file, expected := os.Getenv("DOCUMENT_REDACTED_FILE"), os.Getenv("DOCUMENT_ORIGINAL_SHA256")
	if file == "" && expected == "" && approvedDocument(source) {
		return source, "", nil
	}
	if file == "" || expected == "" || inventoryReader == nil || digest(source) != expected {
		return nil, "", inventoryHold("unapproved document")
	}
	copyPDF, err := os.ReadFile(file)
	if err != nil || !approvedDocument(copyPDF) || bytes.Equal(source, copyPDF) {
		return nil, "", inventoryHold("unapproved review copy")
	}
	sourcePages, err := inventoryReader(ctx, source)
	if err != nil {
		return nil, "", inventoryHold("original inventory")
	}
	copyPages, err := inventoryReader(ctx, copyPDF)
	if err != nil || !sameVote(sourcePages, copyPages) {
		return nil, "", inventoryHold("review copy inventory mismatch")
	}
	return copyPDF, expected, nil
}

func sameVote(a, b []sourcePage) bool {
	i, x := soleTable(a)
	j, y := soleTable(b)
	return len(a) == len(b) && i == j && x != nil && y != nil && x.total == y.total && maps.Equal(x.counts, y.counts)
}

// These signals hold uncertain inputs for local handling. The public archive
// policy and verified provider accounts are separate prerequisites.
// Images affect evidence handling, not the public status of a municipal act.
var privateCue = regexp.MustCompile(`(?i)\b(?:IBAN|BIC|RIB|NIR|FR[0-9]{2}(?: *[A-Z0-9]){23}|demeurant|né[e]? le|(?:téléphone|courriel|mail|adresse|coordonnées) (?:privé|personnel)l?e?s?|dossier médical|diagnostic individuel|numéro de sécurité sociale)\b|\b(?:Mme|Madame|Monsieur|M\.) [^.;:]{0,80}\bdomiciliée?\b`)

// PDFium can return unmapped glyphs. Reject corrupted candidate text separately.
var invalidCandidateText = regexp.MustCompile(`[\x00-\x1f\x{fffe}\x{fffd}]`)

func externalPDFPrivacy(pages []sourcePage) error {
	if len(pages) == 0 {
		return inventoryHold("missing PDF privacy inventory")
	}
	for _, page := range pages {
		if page.text == "" || privateCue.MatchString(page.text) {
			return inventoryHold("uncertain PDF confidentiality")
		}
	}
	return nil
}
