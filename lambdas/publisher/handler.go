package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/lambdacontext"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/watchdog/shared"
)

// publisherLockKey is the councils-table metadata row used as a short-lived
// mutex so concurrent publishers can't clobber each other's data.json write.
const publisherLockKey = "metadata#publisher_lock"

type PublisherEvent struct {
	CouncilID string `json:"council_id"`
}

type CouncilRecord struct {
	Site        *shared.SiteApproval `dynamodbav:"site_approval"`
	QCStatus    string               `dynamodbav:"qc_status"`
	ValidatedAt string               `dynamodbav:"qc_validated_at"`

	CouncilID           string          `dynamodbav:"council_id"`
	Category            string          `dynamodbav:"category"`
	Date                string          `dynamodbav:"date"`
	Title               string          `dynamodbav:"title"`
	Summary             string          `dynamodbav:"summary"`
	SourceURL           string          `dynamodbav:"source_url"`
	TotalPDFs           int             `dynamodbav:"total_pdfs"`
	Processed           int             `dynamodbav:"processed_pdfs"`
	CompletenessVersion int             `dynamodbav:"qc_completeness_version"`
	ExpectedPDFIDs      []string        `dynamodbav:"expected_pdf_ids"`
	Analysis            CouncilAnalysis `dynamodbav:"analysis"`
}

type CouncilAnalysis struct {
	BudgetImpact int64  `dynamodbav:"budget_impact" json:"budget_impact,omitempty"`
	BudgetLabel  string `dynamodbav:"budget_label" json:"budget_label,omitempty"`
	VoteClimat   string `dynamodbav:"vote_climat" json:"vote_climat,omitempty"`
	VoteSummary  string `dynamodbav:"vote_summary" json:"vote_summary,omitempty"`
	VotesPour    int    `dynamodbav:"votes_pour" json:"votes_pour,omitempty"`
	VotesContre  int    `dynamodbav:"votes_contre" json:"votes_contre,omitempty"`
}

type BudgetBreakdownItem struct {
	TopicTag string `dynamodbav:"topic_tag" json:"topic_tag"`
	Label    string `dynamodbav:"label"     json:"label"`
	Amount   int64  `dynamodbav:"amount"    json:"amount"`
}

type BudgetChangeItem struct {
	Scope     string `dynamodbav:"scope" json:"scope"`
	Direction string `dynamodbav:"direction" json:"direction"`
	Label     string `dynamodbav:"label" json:"label"`
	Amount    int64  `dynamodbav:"amount" json:"amount"`
	Period    string `dynamodbav:"period,omitempty" json:"period,omitempty"`
}

type DeliberationRecord struct {
	fingerprint     string
	ID              string                `dynamodbav:"id"`
	Counted         bool                  `dynamodbav:"counted"`
	FactCheckModel  string                `dynamodbav:"fact_check_model"`
	SourceFacts     *shared.SourceFacts   `dynamodbav:"source_facts"`
	FactCheckedAt   string                `dynamodbav:"fact_checked_at"`
	CouncilID       string                `dynamodbav:"council_id"`
	Title           string                `dynamodbav:"title"`
	TopicTag        string                `dynamodbav:"topic_tag"`
	PDFURL          string                `dynamodbav:"pdf_url"`
	Summary         string                `dynamodbav:"summary"`
	IsSubstantial   bool                  `dynamodbav:"is_substantial"`
	Acronyms        map[string]string     `dynamodbav:"acronyms"`
	AnalysisData    AnalysisData          `dynamodbav:"analysis_data"`
	BudgetImpact    int64                 `dynamodbav:"budget_impact"`
	BudgetType      string                `dynamodbav:"budget_type"`
	BudgetNote      string                `dynamodbav:"budget_note"`
	BudgetBreakdown []BudgetBreakdownItem `dynamodbav:"budget_breakdown"`
	BudgetChanges   []BudgetChangeItem    `dynamodbav:"budget_changes"`
	HasVote         bool                  `dynamodbav:"has_vote"`
	VotePour        *int                  `dynamodbav:"vote_pour"`
	VoteContre      *int                  `dynamodbav:"vote_contre"`
	VoteAbstention  *int                  `dynamodbav:"vote_abstention"`
	Disagreements   *string               `dynamodbav:"disagreements"`
	ProcessedAt     string                `dynamodbav:"processed_at"`
}

// ── JSON output format ────────────────────────────────────────────────────────

type DataJSON struct {
	withdrawals     map[string]*shared.SiteApproval
	GeneratedAt     string          `json:"generated_at"`
	NextCouncilDate string          `json:"next_council_date"`
	Councils        []CouncilOutput `json:"councils"`
}

// This local naming convention is descriptive only. Never filter a manifest
// or authorize publication based on a filename. Unknown formats keep totals.
var actFilename = regexp.MustCompile(`(?i)^(D[0-9]+|MOTION)-[0-9]{4}_[0-9]+(-MOTION)?[.]pdf$`)

type ActCoverage struct {
	Deliberations         int `json:"deliberations"`
	ExpectedDeliberations int `json:"expected_deliberations"`
	Motions               int `json:"motions"`
	ExpectedMotions       int `json:"expected_motions"`
}

func actCoverage(ids []string, published []DeliberationRecord) *ActCoverage {
	if !shared.ValidManifest(ids, len(ids)) {
		return nil
	}
	kinds := map[string]bool{}
	var c ActCoverage
	for _, id := range ids {
		parts := actFilename.FindStringSubmatch(id)
		if parts == nil {
			return nil
		}
		motion := strings.EqualFold(parts[1], "MOTION") || parts[2] != ""
		kinds[id] = motion
		if motion {
			c.ExpectedMotions++
		} else {
			c.ExpectedDeliberations++
		}
	}
	for _, row := range published {
		motion, ok := kinds[row.ID]
		if !ok {
			return nil
		}
		delete(kinds, row.ID)
		if motion {
			c.Motions++
		} else {
			c.Deliberations++
		}
	}
	return &c
}

type CouncilOutput struct {
	Coverage      *ActCoverage `json:"act_coverage,omitempty"`
	Revision      string       `json:"revision,omitempty"`
	Available     int          `json:"available_pdfs,omitempty"`
	Expected      int          `json:"expected_pdfs,omitempty"`
	Partial       bool         `json:"partial,omitempty"`
	site          *shared.SiteApproval
	validatedAt   string
	CouncilID     string               `json:"id"`
	Category      string               `json:"category"`
	Date          string               `json:"date"`
	Title         string               `json:"title"`
	Summary       string               `json:"summary"`
	SourceURL     string               `json:"source_url"`
	Analysis      CouncilAnalysis      `json:"analysis"`
	Deliberations []DeliberationOutput `json:"deliberations"`
}

type PublicSourceFact struct {
	Text    string `json:"text"`
	Page    int    `json:"page"`
	Passage string `json:"passage"`
	Cell    string `json:"cell,omitempty"`
}

func publicSourceFacts(source *shared.SourceFacts) []PublicSourceFact {
	if !source.Reviewed() {
		return nil
	}
	var facts []PublicSourceFact
	for _, fact := range source.Facts {
		if fact.Audience != "EXTRACTION" {
			facts = append(facts, PublicSourceFact{Text: fact.Text(), Page: fact.Evidence.Page,
				Passage: fact.Evidence.Excerpt, Cell: fact.Evidence.Cell})
		}
	}
	return facts
}

type DeliberationOutput struct {
	EssentialFacts  []PublicSourceFact `json:"essential_facts,omitempty"`
	SourcePDFSHA256 string             `json:"source_pdf_sha256,omitempty"`

	ID              string                `json:"id"`
	Title           string                `json:"title"`
	TopicTag        string                `json:"topic_tag"`
	PDFURL          string                `json:"pdf_url"`
	Summary         string                `json:"summary"`
	IsSubstantial   *bool                 `json:"is_substantial,omitempty"`
	Acronyms        map[string]string     `json:"acronyms"`
	AnalysisData    AnalysisData          `json:"analysis_data"`
	MultipleAmounts bool                  `json:"multiple_amounts,omitempty"`
	BudgetImpact    int64                 `json:"budget_impact"`
	BudgetType      string                `json:"budget_type"`
	BudgetNote      string                `json:"budget_note,omitempty"`
	BudgetBreakdown []BudgetBreakdownItem `json:"budget_breakdown"`
	BudgetChanges   []BudgetChangeItem    `json:"budget_changes,omitempty"`
	Vote            VoteCount             `json:"vote"`
	Disagreements   *string               `json:"disagreements"`
}

type AnalysisData struct {
	Contexte       *string `json:"contexte"`
	Decision       *string `json:"decision"`
	Impacts        *string `json:"impacts"`
	PointsDebattus *string `json:"points_debattus"`
}

type VoteCount struct {
	HasVote    bool `json:"has_vote"`
	Pour       *int `json:"pour"`
	Contre     *int `json:"contre"`
	Abstention *int `json:"abstention"`
}

// ── Business logic (pure, testable) ──────────────────────────────────────────

func buildDataJSON(ctx context.Context, ddb *dynamodb.Client, councils []CouncilRecord, delibs map[string][]DeliberationRecord) (*DataJSON, error) {
	out := &DataJSON{
		withdrawals: make(map[string]*shared.SiteApproval), Councils: []CouncilOutput{},
		GeneratedAt:     time.Now().UTC().Format(time.RFC3339),
		NextCouncilDate: fetchNextCouncilDate(ctx, ddb),
	}
	for _, c := range councils {
		if strings.HasPrefix(c.CouncilID, "metadata#") {
			continue
		}
		councilDelibs := delibs[c.CouncilID]
		if c.Site != nil {
			if c.Site.Status == "STALE" || c.Site.Status == "QUARANTINED" {
				out.withdrawals[c.CouncilID] = c.Site
				continue
			}
			if !c.Site.Matches(c.ExpectedPDFIDs, c.TotalPDFs) || c.Processed < c.Site.Seen || c.Processed > c.TotalPDFs {
				continue
			}
			var allowed []DeliberationRecord
			seen := map[string]bool{}
			for _, d := range councilDelibs {
				if d.CouncilID != c.CouncilID || !d.Counted || !strings.HasSuffix(d.PDFURL, "/"+d.ID) || !d.SourceFacts.Reviewed() || d.fingerprint == "" || c.Site.Files[d.ID] != d.fingerprint || seen[d.ID] {
					continue
				}
				seen[d.ID] = true
				allowed = append(allowed, d)
			}
			councilDelibs = allowed
		} else if c.CompletenessVersion >= 3 || c.QCStatus != "APPROVED" {
			continue
		}
		// Historical APPROVED rows can be incomplete; keep their published
		// deliberations for now, but never publish an empty shell. Councils
		// approved under the new completeness gate must still be complete at
		// publication time.
		if len(councilDelibs) == 0 {
			log.Printf("skipping empty approved council %s", c.CouncilID)
			continue
		}
		if c.Site == nil && c.CompletenessVersion >= 1 &&
			(c.TotalPDFs <= 0 || c.Processed != c.TotalPDFs || len(councilDelibs) != c.TotalPDFs) {
			log.Printf("skipping incomplete approved council %s: total_pdfs=%d processed_pdfs=%d deliberations=%d", c.CouncilID, c.TotalPDFs, c.Processed, len(councilDelibs))
			continue
		}
		if (c.Site != nil || c.CompletenessVersion >= 1) && !hasFactCheckProvenance(councilDelibs) {
			log.Printf("skipping approved council %s with unverified deliberations", c.CouncilID)
			continue
		}
		if c.Site == nil && c.CompletenessVersion >= 2 && !matchesPDFManifest(c.ExpectedPDFIDs, councilDelibs) {
			log.Printf("skipping approved council %s with PDF manifest mismatch", c.CouncilID)
			continue
		}
		// Council aggregates stored by older versions mix receipts and expenses,
		// and can describe non-unanimous votes as consensus. Deliberation-level
		// amounts and vote counts are the published source for these displays.
		analysis := CouncilAnalysis{}

		co := CouncilOutput{
			Revision: c.Site.Revision(), site: c.Site, validatedAt: c.ValidatedAt,
			CouncilID: c.CouncilID,
			Category:  c.Category,
			Date:      c.Date,
			Title:     c.Title,
			Summary:   c.Summary,
			SourceURL: c.SourceURL,
			Analysis:  analysis,
		}
		if c.TotalPDFs > 0 {
			co.Expected, co.Available = c.TotalPDFs, len(councilDelibs)
			if c.Site != nil || c.CompletenessVersion >= 2 {
				co.Coverage = actCoverage(c.ExpectedPDFIDs, councilDelibs)
			}
			co.Partial = (c.Site != nil && !c.Site.Complete) || co.Available != co.Expected || c.Processed != co.Expected
			if co.Partial {
				co.Summary = ""
			}
		}
		for _, d := range councilDelibs {
			facts := publicSourceFacts(d.SourceFacts)
			pdfHash := ""
			if len(facts) > 0 {
				pdfHash = d.SourceFacts.PDFSHA256
			}
			importance := &d.IsSubstantial
			if d.SourceFacts != nil && d.SourceFacts.Version == shared.DocumentReviewVersion {
				importance = nil
			}
			co.Deliberations = append(co.Deliberations, DeliberationOutput{
				ID:              d.ID,
				EssentialFacts:  facts,
				SourcePDFSHA256: pdfHash,
				Title:           d.Title,
				TopicTag:        d.TopicTag,
				PDFURL:          d.PDFURL,
				Summary:         d.Summary,
				IsSubstantial:   importance,
				Acronyms:        d.Acronyms,
				AnalysisData:    d.AnalysisData,
				MultipleAmounts: d.BudgetImpact == 0 && len(d.BudgetChanges) == 0 && d.SourceFacts.MultipleAmounts(),
				BudgetImpact:    d.BudgetImpact,
				BudgetType:      d.BudgetType,
				BudgetNote:      d.BudgetNote,
				BudgetBreakdown: d.BudgetBreakdown,
				BudgetChanges:   d.BudgetChanges,
				Vote: VoteCount{
					HasVote:    d.HasVote || d.VotePour != nil || d.VoteContre != nil || d.VoteAbstention != nil,
					Pour:       d.VotePour,
					Contre:     d.VoteContre,
					Abstention: d.VoteAbstention,
				},
				Disagreements: d.Disagreements,
			})
		}
		out.Councils = append(out.Councils, co)
	}
	return out, nil
}

func hasFactCheckProvenance(delibs []DeliberationRecord) bool {
	for _, d := range delibs {
		if strings.TrimSpace(d.FactCheckModel) == "" || strings.TrimSpace(d.FactCheckedAt) == "" {
			return false
		}
	}
	return true
}

func matchesPDFManifest(expected []string, delibs []DeliberationRecord) bool {
	if len(expected) == 0 || len(expected) != len(delibs) {
		return false
	}
	ids := make(map[string]bool, len(expected))
	for _, id := range expected {
		if id == "" || ids[id] {
			return false
		}
		ids[id] = true
	}
	for _, d := range delibs {
		if !ids[d.ID] || !d.Counted || !strings.HasSuffix(d.PDFURL, "/"+d.ID) {
			return false
		}
		delete(ids, d.ID)
	}
	return true
}

func fetchNextCouncilDate(ctx context.Context, ddb *dynamodb.Client) string {
	if ddb == nil {
		return ""
	}
	out, err := ddb.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(os.Getenv("COUNCILS_TABLE")),
		Key: map[string]types.AttributeValue{
			"council_id": &types.AttributeValueMemberS{Value: "metadata#next_council"},
		},
	})
	if err != nil || out.Item == nil {
		return ""
	}

	var meta struct {
		DateText string `dynamodbav:"date_text"`
	}
	if err := attributevalue.UnmarshalMap(out.Item, &meta); err != nil {
		return ""
	}
	return meta.DateText
}

// ── Lambda Handler ───────────────────────────────────────────────────────────

func HandleRequest(ctx context.Context, event PublisherEvent) error {
	// Serialize publishers behind a short-lived DynamoDB lock. data.json is a
	// single S3 object overwritten in full; two concurrent publishers would
	// otherwise race and the slower write would silently win (last-write-wins).
	owner := lambdaRequestID(ctx)
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(5 * time.Minute)
	}
	lockTTL := deadline.Unix() + 1
	_, lerr := ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(os.Getenv("COUNCILS_TABLE")),
		Key: map[string]types.AttributeValue{
			"council_id": &types.AttributeValueMemberS{Value: publisherLockKey},
		},
		UpdateExpression:    aws.String("SET lock_ttl = :ttl, lock_owner = :owner"),
		ConditionExpression: aws.String("attribute_not_exists(lock_ttl) OR lock_ttl < :now"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":ttl":   &types.AttributeValueMemberN{Value: strconv.FormatInt(lockTTL, 10)},
			":now":   &types.AttributeValueMemberN{Value: strconv.FormatInt(time.Now().Unix(), 10)},
			":owner": &types.AttributeValueMemberS{Value: owner},
		},
	})
	if lerr != nil {
		var ccfe *types.ConditionalCheckFailedException
		if errors.As(lerr, &ccfe) {
			return fmt.Errorf("publisher already running; retry to include newer approvals: %w", lerr)
		}
		return fmt.Errorf("acquire publisher lock: %w", lerr)
	}
	defer releasePublisherLock(ctx, owner)

	// Build all councils for the full data.json
	allCouncils, allDelibs, err := fetchAllData(ctx, ddb)
	if err != nil {
		return fmt.Errorf("fetch all data: %w", err)
	}

	data, err := buildDataJSON(ctx, ddb, allCouncils, allDelibs)
	if err != nil {
		return err
	}

	// Upload data.json to S3
	jsonBytes, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal data.json: %w", err)
	}
	_, err = s3Client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:       aws.String(os.Getenv("WEBSITE_BUCKET")),
		Key:          aws.String("data.json"),
		Body:         bytes.NewReader(jsonBytes),
		ContentType:  aws.String("application/json"),
		CacheControl: aws.String("public, max-age=60, must-revalidate"),
	})
	if err != nil {
		return fmt.Errorf("upload data.json: %w", err)
	}
	log.Printf("data.json uploaded (%d bytes)", len(jsonBytes))
	ack, err := publicationAck(event.CouncilID, data)
	if err != nil || ack == nil {
		return err
	}
	_, err = ddb.UpdateItem(ctx, ack)
	return err
}

// Called only after PutObject succeeds. A date-only rebuild has no council to acknowledge.
func publicationAck(id string, data *DataJSON) (*dynamodb.UpdateItemInput, error) {
	if id == "" || strings.HasPrefix(id, "metadata#") {
		return nil, nil
	}
	if a := data.withdrawals[id]; a != nil {
		v, err := attributevalue.Marshal(a)
		if err != nil {
			return nil, err
		}
		return &dynamodb.UpdateItemInput{
			TableName: aws.String(os.Getenv("COUNCILS_TABLE")), Key: map[string]types.AttributeValue{"council_id": &types.AttributeValueMemberS{Value: id}},
			UpdateExpression: aws.String("REMOVE site_publish_pending"), ConditionExpression: aws.String("site_approval = :site"),
			ExpressionAttributeValues: map[string]types.AttributeValue{":site": v},
		}, nil
	}
	for _, council := range data.Councils {
		if council.CouncilID == id {
			ack := &dynamodb.UpdateItemInput{
				TableName: aws.String(os.Getenv("COUNCILS_TABLE")), Key: map[string]types.AttributeValue{"council_id": &types.AttributeValueMemberS{Value: id}}}
			if a := council.site; a != nil {
				if council.Available != len(a.Files) {
					return nil, fmt.Errorf("published subset changed for %s", id)
				}
				vals, err := attributevalue.MarshalMap(map[string]any{":site": a, ":ids": a.Manifest, ":n": a.Seen, ":total": council.Expected})
				if err != nil {
					return nil, err
				}
				ack.UpdateExpression = aws.String("REMOVE site_publish_pending")
				ack.ConditionExpression = aws.String("site_approval = :site AND expected_pdf_ids = :ids AND processed_pdfs = :n AND total_pdfs = :total")
				ack.ExpressionAttributeValues = vals
			} else {
				ack.UpdateExpression = aws.String("REMOVE qc_publish_pending")
				ack.ConditionExpression = aws.String("qc_status = :approved AND attribute_not_exists(site_approval)")
				ack.ExpressionAttributeValues = map[string]types.AttributeValue{":approved": &types.AttributeValueMemberS{Value: "APPROVED"}}
				if council.validatedAt != "" {
					*ack.ConditionExpression += " AND qc_validated_at = :ts"
					ack.ExpressionAttributeValues[":ts"] = &types.AttributeValueMemberS{Value: council.validatedAt}
				}
			}
			return ack, nil
		}
	}
	return nil, fmt.Errorf("council %s absent from uploaded data.json", id)
}

// lambdaRequestID returns the current Lambda invocation id, used as the lock
// owner token. Falls back to a random id outside the Lambda runtime.
func lambdaRequestID(ctx context.Context) string {
	if lc, ok := lambdacontext.FromContext(ctx); ok && lc.AwsRequestID != "" {
		return lc.AwsRequestID
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("publisher-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

// releasePublisherLock clears the lock only if we still own it. If it expired
// and was re-acquired by another instance, the owner guard fails and we leave
// it alone.
func releasePublisherLock(ctx context.Context, owner string) {
	_, err := ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(os.Getenv("COUNCILS_TABLE")),
		Key: map[string]types.AttributeValue{
			"council_id": &types.AttributeValueMemberS{Value: publisherLockKey},
		},
		UpdateExpression:    aws.String("REMOVE lock_ttl, lock_owner"),
		ConditionExpression: aws.String("lock_owner = :owner"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":owner": &types.AttributeValueMemberS{Value: owner},
		},
	})
	if err != nil {
		var ccfe *types.ConditionalCheckFailedException
		if errors.As(err, &ccfe) {
			return
		}
		log.Printf("warn: could not release publisher lock: %v", err)
	}
}

func fetchAllData(ctx context.Context, ddb *dynamodb.Client) ([]CouncilRecord, map[string][]DeliberationRecord, error) {
	// Read immutable documents first, then the current approvals. An older
	// document snapshot can only omit a new approval, never authorize it.
	rows, err := shared.PaginateScan(ctx, ddb, &dynamodb.ScanInput{
		ConsistentRead: aws.Bool(true), TableName: aws.String(os.Getenv("DELIBERATIONS_TABLE")),
	})
	if err != nil {
		return nil, nil, err
	}
	delibMap := make(map[string][]DeliberationRecord)
	for _, row := range rows {
		var d DeliberationRecord
		if err := attributevalue.UnmarshalMap(row, &d); err != nil {
			log.Print("excluding unreadable deliberation")
			continue
		}
		d.fingerprint = shared.SiteFingerprint(row)
		delibMap[d.CouncilID] = append(delibMap[d.CouncilID], d)
	}

	items, err := shared.PaginateScan(ctx, ddb, &dynamodb.ScanInput{
		TableName: aws.String(os.Getenv("COUNCILS_TABLE")), ConsistentRead: aws.Bool(true),
		FilterExpression: aws.String("NOT begins_with(council_id, :metaprefix) AND (attribute_exists(site_approval) OR qc_status = :approved)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":metaprefix": &types.AttributeValueMemberS{Value: "metadata#"},
			":approved":   &types.AttributeValueMemberS{Value: "APPROVED"},
		},
	})
	if err != nil {
		return nil, nil, err
	}
	var councils []CouncilRecord
	for _, item := range items {
		var c CouncilRecord
		if err := attributevalue.UnmarshalMap(item, &c); err != nil {
			log.Print("excluding unreadable council")
			continue
		}
		if c.Category == "" || c.Category == "Conseil municipal" {
			councils = append(councils, c)
		}
	}
	return councils, delibMap, nil
}
