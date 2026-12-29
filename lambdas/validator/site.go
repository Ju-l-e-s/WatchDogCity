package main

import (
	"context"
	"fmt"
	"log"
	"reflect"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/watchdog/shared"
)

// The Worker stores the vote flat and the facts inside the proof packet.
// Rebuild its exact payload, including fields not used for statistical QC.
func reviewedFingerprint(item map[string]types.AttributeValue, d deliberationRec) string {
	if !d.SourceFacts.Reviewed() {
		return ""
	}
	var r shared.PDFResult
	if attributevalue.UnmarshalMap(item, &r) != nil {
		return ""
	}
	r.CriticalFacts = d.SourceFacts.Facts
	r.Vote.HasVote, r.Vote.Pour, r.Vote.Contre, r.Vote.Abstention = d.HasVote, d.VotePour, d.VoteContre, d.VoteAbst
	if d.SourceFacts.Version == shared.DocumentReviewVersion && (item["is_substantial"] != nil || item["climate_impact"] != nil) {
		return ""
	}
	r.SourceFacts, r.FactCheckModel = d.SourceFacts, d.FactCheckModel
	hash, err := r.ReviewDigest()
	if err != nil || hash != d.SourceFacts.ReviewedPayloadSHA256 {
		return ""
	}
	return shared.SiteFingerprint(item)
}

func siteApproval(c *councilRec, rows []deliberationRec, verdict shared.Verdict) (*shared.SiteApproval, error) {
	if (c.Site != nil && !slices.Equal(c.Site.Manifest, c.ExpectedPDFIDs)) || !shared.ValidManifest(c.ExpectedPDFIDs, c.TotalPdfs) || c.ProcessedPdfs > c.TotalPdfs || c.ProcessedPdfs < 1 {
		return nil, fmt.Errorf("invalid site manifest or counters")
	}
	a := &shared.SiteApproval{Status: "APPROVED", Manifest: c.ExpectedPDFIDs, Seen: c.ProcessedPdfs, Files: map[string]string{}}
	seen := map[string]bool{}
	// Use the very same QC verdict for each document. Council-level findings
	// have no document ID and only prevent global approval.
	blocked := map[string]bool{}
	for _, violation := range verdict.Violations {
		if violation.Severity == shared.SeverityHigh {
			blocked[violation.DeliberationID] = true
		}
	}
	for _, d := range rows {
		if !d.Counted {
			continue
		}
		if d.CouncilID != c.CouncilID || !slices.Contains(a.Manifest, d.ID) || seen[d.ID] || !strings.HasSuffix(d.PDFURL, "/"+d.ID) {
			return nil, fmt.Errorf("site manifest mismatch")
		}
		seen[d.ID] = true
		// A self-consistent reviewed packet for another document must not
		// satisfy this manifest. Legacy councils may predate the pins.
		if c.ApprovedPDF != nil {
			if d.SourceFacts == nil {
				continue
			}
			sha := d.SourceFacts.PDFSHA256
			if d.SourceFacts.OriginalSHA256 != "" {
				sha = d.SourceFacts.OriginalSHA256
			}
			if sha == "" || c.ApprovedPDF[d.PDFURL] != sha {
				continue
			}
		}
		if d.fingerprint != "" && !blocked[d.ID] {
			a.Files[d.ID] = d.fingerprint
		}
	}
	if len(seen) != c.ProcessedPdfs {
		return nil, fmt.Errorf("index has %d counted documents, expected %d", len(seen), c.ProcessedPdfs)
	}
	a.Complete = verdict.Status == "APPROVED" && len(a.Files) == c.TotalPdfs
	if len(a.Files) == 0 {
		a.Status = "QUARANTINED"
	}
	return a, nil
}

// Never touch qc_status or spend a council validation attempt here. Concurrent
// completions and changes of manifest invalidate the conditional write.
func (h *ValidatorHandler) approveSite(ctx context.Context, c *councilRec, a *shared.SiteApproval) error {
	if reflect.DeepEqual(a, c.Site) {
		if c.SitePending {
			h.requestPublication(ctx, c.CouncilID)
			return nil
		}
		return nil
	}
	vals, err := attributevalue.MarshalMap(map[string]any{":site": a, ":ids": a.Manifest, ":total": c.TotalPdfs, ":n": a.Seen, ":yes": true})
	if err != nil {
		return err
	}
	guard := "expected_pdf_ids = :ids AND total_pdfs = :total AND processed_pdfs = :n"
	if c.Site == nil {
		guard += " AND attribute_not_exists(site_approval)"
	} else {
		guard += " AND site_approval = :old"
		vals[":old"], err = attributevalue.Marshal(c.Site)
		if err != nil {
			return err
		}
	}
	_, err = h.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: aws.String(h.councilsTable), Key: map[string]types.AttributeValue{"council_id": &types.AttributeValueMemberS{Value: c.CouncilID}},
		UpdateExpression: aws.String("SET site_approval = :site, site_publish_pending = :yes"), ConditionExpression: aws.String(guard), ExpressionAttributeValues: vals})
	if err != nil {
		return err
	}
	c.Site = a
	h.requestPublication(ctx, c.CouncilID)
	return nil
}

// Publication was durably requested before invocation. Orchestrator recovers
// that flag independently of the remaining newsletter validation attempts.
func (h *ValidatorHandler) requestPublication(ctx context.Context, id string) {
	if err := h.invokePublisher(ctx, id); err != nil {
		log.Printf("publication still pending: %v", err)
	}
}
