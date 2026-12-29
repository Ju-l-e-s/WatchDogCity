package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	awslambda "github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sns"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/watchdog/dispatcher"
	"github.com/watchdog/shared"
)

const (
	deliberationsListURL = "https://www.mairie-begles.fr/d%C3%A9lib%C3%A9rations/"
	nextCouncilURL       = "https://www.mairie-begles.fr/vie-municipale/le-conseil-municipal-2/les-seances-du-conseil-municipal/"
)

type OrchestratorEvent struct {
	TargetURL string `json:"target_url"`
	DraftOnly bool   `json:"draft_only"`
}

type SQSMessage struct {
	CouncilID string `json:"council_id"`
	PDFTitle  string `json:"pdf_title"`
	PDFURL    string `json:"pdf_url"`
	TotalPDFs int    `json:"total_pdfs"`
}

// ddbClient is satisfied by *dynamodb.Client and test mocks.
type ddbClient interface {
	shared.DDBScanAPI
	GetItem(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	UpdateItem(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
	PutItem(ctx context.Context, in *dynamodb.PutItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	Query(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
}

// sqsClientAPI is satisfied by *sqs.Client and test mocks.
type sqsClientAPI interface {
	SendMessageBatch(ctx context.Context, in *sqs.SendMessageBatchInput, opts ...func(*sqs.Options)) (*sqs.SendMessageBatchOutput, error)
}

// lambdaClientAPI is satisfied by *lambda.Client and test mocks.
type lambdaClientAPI interface {
	Invoke(ctx context.Context, in *awslambda.InvokeInput, opts ...func(*awslambda.Options)) (*awslambda.InvokeOutput, error)
}

// scraperAPI is satisfied by *Scraper and test mocks.
type scraperAPI interface {
	ScrapeCouncilList(ctx context.Context) ([]CouncilListing, error)
	ScrapePDFLinks(ctx context.Context, url string) ([]PDFItem, error)
	ScrapeNextCouncilDate(ctx context.Context, url string) (string, error)
}

type orchestrator struct {
	cloud              *dispatcher.Cloud
	ddb                ddbClient
	sqs                sqsClientAPI
	lambda             lambdaClientAPI
	scraper            scraperAPI
	councilsTable      string
	deliberationsTable string
	queueURL           string
	publisherFnName    string
	validatorFnName    string
	aggregatorFnName   string
}

// buildCouncilUpdateInput crafts the conditional UpdateItem that creates or
// refreshes a council record without clobbering the worker-incremented
// processed_pdfs counter or the original created_at. Extracted for tests.
//
// "date" is a DynamoDB reserved word — it must be aliased via
// ExpressionAttributeNames.
func buildCouncilUpdateInput(table string, c CouncilListing, expectedIDs []string, processedCount int, now time.Time) *dynamodb.UpdateItemInput {
	ids := make([]types.AttributeValue, len(expectedIDs))
	for i, id := range expectedIDs {
		ids[i] = &types.AttributeValueMemberS{Value: id}
	}
	return &dynamodb.UpdateItemInput{
		TableName: aws.String(table),
		Key: map[string]types.AttributeValue{
			"council_id": &types.AttributeValueMemberS{Value: c.CouncilID},
		},
		ConditionExpression: aws.String("attribute_not_exists(qc_status) AND attribute_not_exists(pdf_review_held) AND attribute_not_exists(pdf_reviews_pending) AND attribute_not_exists(site_approval)"),
		UpdateExpression: aws.String(
			"SET title = :t, summary = :s, category = :c, #date = :d, " +
				"source_url = :u, total_pdfs = :tp, expected_pdf_ids = :ids, " +
				"processed_pdfs = if_not_exists(processed_pdfs, :pp), " +
				"created_at = if_not_exists(created_at, :ca)",
		),
		ExpressionAttributeNames: map[string]string{
			"#date": "date",
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":t":   &types.AttributeValueMemberS{Value: c.Title},
			":s":   &types.AttributeValueMemberS{Value: c.Summary},
			":c":   &types.AttributeValueMemberS{Value: c.Category},
			":d":   &types.AttributeValueMemberS{Value: c.Date},
			":u":   &types.AttributeValueMemberS{Value: c.URL},
			":tp":  &types.AttributeValueMemberN{Value: strconv.Itoa(len(expectedIDs))},
			":ids": &types.AttributeValueMemberL{Value: ids},
			":pp":  &types.AttributeValueMemberN{Value: strconv.Itoa(processedCount)},
			":ca":  &types.AttributeValueMemberS{Value: now.Format(time.RFC3339)},
		},
	}
}

// PDF IDs are the Worker/DynamoDB keys. A duplicate basename on one source
// page would make exact completeness impossible, so fail before queueing.
func expectedPDFIDs(pdfs []PDFItem) ([]string, error) {
	ids := make([]string, 0, len(pdfs))
	seen := make(map[string]bool, len(pdfs))
	for _, pdf := range pdfs {
		id := deliberationID(pdf.URL)
		if id == "" || seen[id] {
			return nil, fmt.Errorf("duplicate or empty PDF ID %q", id)
		}
		seen[id] = true
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

func (o *orchestrator) getCouncilWithRetry(ctx context.Context, councilID string) (*dynamodb.GetItemOutput, error) {
	input := &dynamodb.GetItemInput{
		ConsistentRead: aws.Bool(true),
		TableName:      aws.String(o.councilsTable),
		Key: map[string]types.AttributeValue{
			"council_id": &types.AttributeValueMemberS{Value: councilID},
		},
	}
	out, err := o.ddb.GetItem(ctx, input)
	if err == nil {
		return out, nil
	}
	time.Sleep(500 * time.Millisecond)
	return o.ddb.GetItem(ctx, input)
}

func (o *orchestrator) handle(ctx context.Context, event OrchestratorEvent) (result error) {
	if event.DraftOnly != (event.TargetURL != "") {
		return fmt.Errorf("pilot requires target_url and draft_only together")
	}
	var errs []error
	if !event.DraftOnly {
		// Reconcile even if the listing fails, after checking known manifests.
		defer func() { result = errors.Join(result, o.reconcileQC(ctx)) }()
		if o.cloud != nil {
			o.checkHeartbeat(ctx)
		}
		// 1. Gérer la date du prochain conseil
		nextDate, err := o.scraper.ScrapeNextCouncilDate(ctx, nextCouncilURL)
		if err != nil {
			log.Printf("warn: failed to scrape next council date: %v", err)
		} else {
			log.Printf("Found next council date: %s", nextDate)
			oldDate, err := o.getNextCouncilMetadata(ctx)
			if err != nil {
				log.Printf("warn: failed to get old next council date from DB: %v", err)
			}
			if nextDate != oldDate {
				log.Printf("Next council date changed from %q to %q — updating DB and invoking publisher", oldDate, nextDate)
				o.updateNextCouncilMetadata(ctx, nextDate)
				o.invokePublisher(ctx)
			} else {
				log.Printf("Next council date unchanged (%q) — no-op", nextDate)
			}
		}

	}
	// 2. Gérer la liste des délibérations
	listings, err := o.scraper.ScrapeCouncilList(ctx)
	if err != nil {
		return fmt.Errorf("scrape council list: %w", err)
	}
	log.Printf("found %d councils on page", len(listings))

	if event.DraftOnly {
		i := slices.IndexFunc(listings, func(c CouncilListing) bool { return c.URL == event.TargetURL && c.Category == "Conseil municipal" })
		if i < 0 {
			return fmt.Errorf("municipal council not found: %s", event.TargetURL)
		}
		listings = listings[i : i+1]
	}

	for _, council := range listings {
		existing, err := o.getCouncilWithRetry(ctx, council.CouncilID)
		if err != nil {
			log.Printf("error processing council %s: %v", council.CouncilID, err)
			errs = append(errs, fmt.Errorf("council %s: %w", council.CouncilID, err))
			continue
		}
		protected := existing.Item["pdf_review_held"] != nil || existing.Item["pdf_reviews_pending"] != nil
		if existing.Item != nil {
			if event.DraftOnly {
				flag, ok := existing.Item["newsletter_draft_only"].(*types.AttributeValueMemberBOOL)
				if !ok || !flag.Value {
					return fmt.Errorf("pilot requires a new or draft-only council")
				}
			}
			if existing.Item["site_approval"] == nil && protected && (existing.Item["expected_pdf_ids"] == nil || existing.Item["qc_status"] != nil) {
				continue
			}
			if status, ok := existing.Item["qc_status"].(*types.AttributeValueMemberS); ok && status.Value == "QUARANTINED" && existing.Item["site_approval"] == nil {
				continue
			}
			processed, okP := attrInt(existing.Item, "processed_pdfs")
			total, okT := attrInt(existing.Item, "total_pdfs")

			if !okT || !okP {
				log.Printf(`{"_aws":{"Timestamp":%d,"CloudWatchMetrics":[{"Namespace":"Watchdog","Dimensions":[["FunctionName"]],"Metrics":[{"Name":"CouncilCountersInvalid","Unit":"Count"}]}]},"FunctionName":"orchestrator","CouncilCountersInvalid":1,"CouncilID":"%s"}`,
					time.Now().UnixMilli(), council.CouncilID)
				continue
			}

			if processed >= total && total > 0 {
				// Councils approved with a source manifest must still be compared
				// with the municipality on later runs. A newly added or replaced PDF
				// needs a controlled revalidation, not silent omission.
				if rawManifest, hasManifest := existing.Item["expected_pdf_ids"]; hasManifest {
					stored, ok := rawManifest.(*types.AttributeValueMemberL)
					if !ok {
						errs = append(errs, fmt.Errorf("council %s: invalid stored PDF manifest", council.CouncilID))
						continue
					}
					storedIDs := make([]string, 0, len(stored.Value))
					for _, value := range stored.Value {
						id, ok := value.(*types.AttributeValueMemberS)
						if !ok || id.Value == "" {
							errs = append(errs, fmt.Errorf("council %s: invalid stored PDF ID", council.CouncilID))
							storedIDs = nil
							break
						}
						storedIDs = append(storedIDs, id.Value)
					}
					if storedIDs == nil {
						continue
					}
					pdfs, scrapeErr := o.scraper.ScrapePDFLinks(ctx, council.URL)
					if scrapeErr != nil {
						errs = append(errs, fmt.Errorf("council %s: recheck source PDFs: %w", council.CouncilID, scrapeErr))
						continue
					}
					currentIDs, manifestErr := expectedPDFIDs(pdfs)
					if manifestErr != nil || !slices.Equal(currentIDs, storedIDs) {
						if manifestErr == nil && len(currentIDs) > 0 && !event.DraftOnly {
							if e := o.withdrawChangedManifest(ctx, council.CouncilID, existing.Item); e != nil {
								errs = append(errs, e)
							}
						}
						errs = append(errs, fmt.Errorf("council %s: municipality PDF manifest changed (%d stored, %d current): %v", council.CouncilID, len(storedIDs), len(currentIDs), manifestErr))
						continue
					}
				}
				update := &dynamodb.UpdateItemInput{
					TableName: aws.String(o.councilsTable),
					Key: map[string]types.AttributeValue{
						"council_id": &types.AttributeValueMemberS{Value: council.CouncilID},
					},
					UpdateExpression: aws.String("SET summary = :s"),
					ExpressionAttributeValues: map[string]types.AttributeValue{
						":s": &types.AttributeValueMemberS{Value: council.Summary},
					},
				}
				if council.DateFromTitle {
					update.UpdateExpression = aws.String("SET summary = :s, #date = :d, title = :t")
					update.ExpressionAttributeNames = map[string]string{"#date": "date"}
					update.ExpressionAttributeValues[":d"] = &types.AttributeValueMemberS{Value: council.Date}
					update.ExpressionAttributeValues[":t"] = &types.AttributeValueMemberS{Value: council.Title}
				}
				if _, err := o.ddb.UpdateItem(ctx, update); err != nil {
					log.Printf("error updating processed council %s: %v", council.CouncilID, err)
					errs = append(errs, fmt.Errorf("council %s: %w", council.CouncilID, err))
				}
				continue
			}
			log.Printf("council %s is incomplete (%d/%d), forcing rescan", council.CouncilID, processed, total)
		}

		pdfs, err := o.scraper.ScrapePDFLinks(ctx, council.URL)
		if err != nil {
			if event.DraftOnly {
				return fmt.Errorf("pilot PDF manifest: %w", err)
			}
			log.Printf("warn: failed to scrape PDFs for %s: %v", council.CouncilID, err)
			continue
		}
		if len(pdfs) == 0 {
			if event.DraftOnly {
				return fmt.Errorf("empty pilot PDF manifest")
			}
			log.Printf("no PDFs found for council %s", council.CouncilID)
			continue
		}
		expectedIDs, err := expectedPDFIDs(pdfs)
		if err != nil {
			log.Printf("invalid PDF IDs for council %s: %v", council.CouncilID, err)
			errs = append(errs, fmt.Errorf("council %s: %w", council.CouncilID, err))
			continue
		}

		processedSet := make(map[string]bool)
		qItems, err := shared.PaginateQuery(ctx, o.ddb, &dynamodb.QueryInput{
			TableName:              aws.String(o.deliberationsTable),
			IndexName:              aws.String("council_id-index"),
			KeyConditionExpression: aws.String("council_id = :cid"),
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":cid": &types.AttributeValueMemberS{Value: council.CouncilID},
			},
		})
		if err != nil {
			errs = append(errs, fmt.Errorf("list deliberations for %s: %w", council.CouncilID, err))
			continue
		}
		for _, pitem := range qItems {
			counted, ok := pitem["counted"].(*types.AttributeValueMemberBOOL)
			if !ok || !counted.Value {
				continue
			}
			if idAttr, ok := pitem["id"].(*types.AttributeValueMemberS); ok {
				processedSet[idAttr.Value] = true
			}
		}

		if len(processedSet) > len(pdfs) {
			log.Printf(
				"warn: council %s — processedSet=%d > scraped pdfs=%d (source page may have removed items)",
				council.CouncilID, len(processedSet), len(pdfs),
			)
		}

		var pins *types.AttributeValueMemberM
		if os.Getenv("AWS_LAMBDA_FUNCTION_NAME") != "" || os.Getenv("DOCUMENT_API_COUNCIL") != "" {
			if !allowsMunicipalCouncil(council) {
				continue
			}
			stored := existing.Item["approved_pdf_sha256"]
			if (protected || existing.Item["site_approval"] != nil) && stored == nil {
				errs = append(errs, fmt.Errorf("council %s: protected council has no PDF authorization", council.CouncilID))
				continue
			}
			pins, err = municipalManifest(ctx, pdfs, stored)
			if err != nil {
				errs = append(errs, fmt.Errorf("council %s: %w", council.CouncilID, err))
				continue
			}
		}
		input := buildCouncilUpdateInput(o.councilsTable, council, expectedIDs, len(processedSet), time.Now().UTC())
		if pins != nil {
			input.UpdateExpression = aws.String(*input.UpdateExpression + ", approved_pdf_sha256 = if_not_exists(approved_pdf_sha256, :pins)")
			input.ConditionExpression = aws.String(*input.ConditionExpression + " AND (attribute_not_exists(approved_pdf_sha256) OR approved_pdf_sha256 = :pins)")
			input.ExpressionAttributeValues[":pins"] = pins
		}
		if o.cloud != nil && !event.DraftOnly && len(existing.Item) == 0 && council.Unambiguous && council.Category == "Conseil municipal" {
			read, cancel := context.WithTimeout(ctx, 5*time.Second)
			policy, e := o.cloud.Policy(read)
			cancel()
			enroll(input, council, policy, time.Now())
			if e != nil {
				log.Print("no automatic enrollment: ", e)
				alertCtx, stop := context.WithTimeout(ctx, 2*time.Second)
				if err := o.cloud.Alert(alertCtx, "WatchDogCity — configuration indisponible, séance exclue de la diffusion automatique."); err != nil {
					log.Print("enrollment alert failed")
				}
				stop()
			}
		}
		if event.DraftOnly {
			input.UpdateExpression = aws.String(*input.UpdateExpression + ", newsletter_draft_only = :draft")
			input.ConditionExpression = aws.String(*input.ConditionExpression + " AND (attribute_not_exists(council_id) OR newsletter_draft_only = :draft)")
			input.ExpressionAttributeValues[":draft"] = &types.AttributeValueMemberBOOL{Value: true}
		}
		if protected || existing.Item["site_approval"] != nil {
			// Never replace a manifest under review. Only redeliver missing work.
			var stored []string
			if err := attributevalue.Unmarshal(existing.Item["expected_pdf_ids"], &stored); err != nil || !slices.Equal(stored, expectedIDs) {
				if err == nil && !event.DraftOnly {
					if e := o.withdrawChangedManifest(ctx, council.CouncilID, existing.Item); e != nil {
						errs = append(errs, e)
					}
				}
				errs = append(errs, fmt.Errorf("council %s: protected manifest mismatch", council.CouncilID))
				continue
			}
		} else if _, err := o.ddb.UpdateItem(ctx, input); err != nil {
			log.Printf("error processing council %s: %v", council.CouncilID, err)
			errs = append(errs, fmt.Errorf("council %s: %w", council.CouncilID, err))
			continue
		}

		type pendingMsg struct {
			id   string
			body string
		}
		var pending []pendingMsg
		for _, pdf := range pdfs {
			if processedSet[deliberationID(pdf.URL)] || !canQueuePDF(existing.Item, deliberationID(pdf.URL), time.Now()) {
				continue
			}
			msg := SQSMessage{
				CouncilID: council.CouncilID,
				PDFTitle:  pdf.Title,
				PDFURL:    pdf.URL,
				TotalPDFs: len(pdfs),
			}
			body, _ := json.Marshal(msg)
			pending = append(pending, pendingMsg{
				id:   deliberationID(pdf.URL),
				body: string(body),
			})
		}

		queuedCount := 0
		for i := 0; i < len(pending); i += 10 {
			end := i + 10
			if end > len(pending) {
				end = len(pending)
			}
			entries := make([]sqstypes.SendMessageBatchRequestEntry, 0, end-i)
			for j, m := range pending[i:end] {
				entries = append(entries, sqstypes.SendMessageBatchRequestEntry{
					Id:          aws.String(fmt.Sprintf("%d", i+j)),
					MessageBody: aws.String(m.body),
				})
			}
			out, err := o.sqs.SendMessageBatch(ctx, &sqs.SendMessageBatchInput{
				QueueUrl: aws.String(o.queueURL),
				Entries:  entries,
			})
			if err != nil {
				errs = append(errs, fmt.Errorf("enqueue PDFs for %s: %w", council.CouncilID, err))
				continue
			}
			queuedCount += len(out.Successful)
			for _, f := range out.Failed {
				errs = append(errs, fmt.Errorf("enqueue council %s entry %s: %s", council.CouncilID, aws.ToString(f.Id), aws.ToString(f.Code)))
			}
		}
		log.Printf("Queued %d new PDFs for council %s (already processed: %d/%d)", queuedCount, council.Title, len(processedSet), len(pdfs))
	}

	if len(errs) > 0 {
		log.Printf("orchestrator finished with %d council errors (continued best-effort):", len(errs))
		for _, e := range errs {
			log.Printf("  - %v", e)
		}
		return fmt.Errorf("orchestrator: %d council(s) failed", len(errs))
	}
	return nil
}

func (o *orchestrator) getNextCouncilMetadata(ctx context.Context) (string, error) {
	out, err := o.ddb.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(o.councilsTable),
		Key: map[string]types.AttributeValue{
			"council_id": &types.AttributeValueMemberS{Value: "metadata#next_council"},
		},
	})
	if err != nil {
		return "", err
	}
	if out.Item == nil {
		return "", nil
	}
	var meta struct {
		DateText string `dynamodbav:"date_text"`
	}
	if err := attributevalue.UnmarshalMap(out.Item, &meta); err != nil {
		return "", err
	}
	return meta.DateText, nil
}

func (o *orchestrator) invokePublisher(ctx context.Context) {
	if o.lambda == nil || o.publisherFnName == "" {
		log.Printf("warn: lambda client or publisherFnName not set, skipping invocation")
		return
	}
	payload, _ := json.Marshal(map[string]string{"council_id": "metadata#next_council"})
	_, err := o.lambda.Invoke(ctx, &awslambda.InvokeInput{
		FunctionName:   aws.String(o.publisherFnName),
		InvocationType: lambdatypes.InvocationTypeEvent,
		Payload:        payload,
	})
	if err != nil {
		log.Printf("error invoking publisher for next council date update: %v", err)
	} else {
		log.Printf("successfully invoked publisher to regenerate data.json")
	}
}

func (o *orchestrator) updateNextCouncilMetadata(ctx context.Context, nextDate string) {
	item, _ := attributevalue.MarshalMap(map[string]interface{}{
		"council_id": "metadata#next_council",
		"date_text":  nextDate,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	})
	o.ddb.PutItem(ctx, &dynamodb.PutItemInput{
		TableName: aws.String(o.councilsTable),
		Item:      item,
	})
}

func attrInt(m map[string]types.AttributeValue, key string) (int, bool) {
	if val, ok := m[key]; ok {
		if n, ok := val.(*types.AttributeValueMemberN); ok {
			var i int
			if _, err := fmt.Sscanf(n.Value, "%d", &i); err == nil {
				return i, true
			}
		}
	}
	return 0, false
}

func deliberationID(url string) string {
	u := strings.TrimSuffix(url, "/")
	parts := strings.Split(u, "/")
	last := parts[len(parts)-1]
	if last == "" {
		sum := sha256.Sum256([]byte(url))
		return hex.EncodeToString(sum[:8])
	}
	return last
}

var orch *orchestrator

func init() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatalf("load aws config: %v", err)
	}
	orch = &orchestrator{
		cloud:              &dispatcher.Cloud{DB: dynamodb.NewFromConfig(cfg), S3: s3.NewFromConfig(cfg), SNS: sns.NewFromConfig(cfg), Topic: os.Getenv("NEWSLETTER_TOPIC"), Bucket: os.Getenv("NEWSLETTER_LEDGER_BUCKET"), Tables: [3]string{os.Getenv("COUNCILS_TABLE"), os.Getenv("DELIBERATIONS_TABLE"), os.Getenv("NEWSLETTER_RELEASES_TABLE")}},
		ddb:                dynamodb.NewFromConfig(cfg),
		sqs:                sqs.NewFromConfig(cfg),
		lambda:             awslambda.NewFromConfig(cfg),
		scraper:            NewScraper(deliberationsListURL),
		councilsTable:      os.Getenv("COUNCILS_TABLE"),
		deliberationsTable: os.Getenv("DELIBERATIONS_TABLE"),
		queueURL:           os.Getenv("PDF_QUEUE_URL"),
		validatorFnName:    os.Getenv("VALIDATOR_FUNCTION_NAME"),
		aggregatorFnName:   os.Getenv("AGGREGATOR_FUNCTION_NAME"),
		publisherFnName:    os.Getenv("PUBLISHER_FUNCTION_NAME"),
	}
}

func main() {
	lambda.Start(orch.handle)
}

// A rejection is a map. Legacy string owners without an expiry remain protected.
func canQueuePDF(item map[string]types.AttributeValue, id string, now time.Time) bool {
	field := fmt.Sprintf("pdf_hold_%x", sha256.Sum256([]byte(id)))
	if tries, _ := attrInt(item, field+"_tries"); tries >= 5 {
		marker, ok := item[field+"_resume"].(*types.AttributeValueMemberS)
		if tries != 5 || !ok || marker.Value == "" || item[field+"_continued"] != nil {
			return false
		}
	}
	if item[field] == nil {
		return true
	}
	_, owner := item[field].(*types.AttributeValueMemberS)
	until, ok := attrInt(item, field+"_until")
	return owner && ok && int64(until) < now.UnixMilli()
}

// A changed source list needs controlled revalidation. Keep the original
// manifest and counters, withdraw the previous approval and retry the upload.
func (o *orchestrator) withdrawChangedManifest(ctx context.Context, id string, item map[string]types.AttributeValue) error {
	var a shared.SiteApproval
	if prev := item["site_approval"]; prev != nil {
		if err := attributevalue.Unmarshal(prev, &a); err != nil {
			return err
		}
		if a.Status == "STALE" {
			return nil
		}
	} else {
		// Keep the legacy approval path for historical councils.
		if q, ok := item["qc_status"].(*types.AttributeValueMemberS); ok && q.Value == "APPROVED" {
			return nil
		}
		if err := attributevalue.Unmarshal(item["expected_pdf_ids"], &a.Manifest); err != nil {
			return err
		}
	}
	a.Status = "STALE"
	stale, err := attributevalue.Marshal(a)
	if err != nil {
		return err
	}
	_, err = o.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(o.councilsTable), Key: map[string]types.AttributeValue{"council_id": &types.AttributeValueMemberS{Value: id}},
		UpdateExpression:          aws.String("SET site_approval = :stale, site_publish_pending = :yes"),
		ConditionExpression:       aws.String("expected_pdf_ids = :ids"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":ids": item["expected_pdf_ids"], ":stale": stale, ":yes": &types.AttributeValueMemberBOOL{Value: true}},
	})
	return err
}

// Read only recovery keys, independently of the municipality's current listing.
func (o *orchestrator) reconcileQC(ctx context.Context) error {
	items, err := shared.PaginateScan(ctx, o.ddb, &dynamodb.ScanInput{
		TableName: aws.String(o.councilsTable), ConsistentRead: aws.Bool(true),
		ProjectionExpression:     aws.String("council_id, processed_pdfs, total_pdfs, qc_status, pdf_review_held, pdf_reviews_pending, site_publish_pending, site_approval.#seen, site_approval.#state, qc_attempts, qc_validation_until, qc_dispatch_pending, qc_publish_pending, qc_draft_pending, newsletter_campaign_id, newsletter_policy, newsletter_done"),
		FilterExpression:         aws.String("NOT begins_with(council_id, :meta) AND ((attribute_exists(newsletter_policy) AND attribute_not_exists(newsletter_done)) OR (processed_pdfs > :zero AND (site_publish_pending = :yes OR (attribute_exists(expected_pdf_ids) AND attribute_not_exists(qc_status)) OR qc_status IN (:p, :v) OR qc_dispatch_pending = :yes OR qc_publish_pending = :yes OR qc_draft_pending = :yes)))"),
		ExpressionAttributeNames: map[string]string{"#seen": "seen", "#state": "status"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":meta": &types.AttributeValueMemberS{Value: "metadata#"}, ":zero": &types.AttributeValueMemberN{Value: "0"}, ":yes": &types.AttributeValueMemberBOOL{Value: true},
			":p": &types.AttributeValueMemberS{Value: "PENDING"}, ":v": &types.AttributeValueMemberS{Value: "VALIDATING"}},
	})
	if err != nil {
		return fmt.Errorf("scan interrupted councils: %w", err)
	}
	var failures []error
	for _, item := range items {
		id := item["council_id"].(*types.AttributeValueMemberS).Value
		if strings.HasPrefix(id, "metadata#") {
			continue
		}
		if item["newsletter_policy"] != nil && item["newsletter_done"] == nil {
			// Repair a lost registration on the ordinary daily scan, even for zero PDFs.
			_, e := o.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: &o.councilsTable, Key: queueKey(), UpdateExpression: aws.String("ADD pending_ids :id"), ExpressionAttributeValues: map[string]types.AttributeValue{":id": &types.AttributeValueMemberSS{Value: []string{id}}}})
			if e != nil {
				failures = append(failures, e)
			}
		}
		invoke := func(fn string, site bool) {
			event := map[string]any{"council_id": id}
			if site {
				event["site_only"] = true
			}
			payload, _ := json.Marshal(event)
			_, err := o.lambda.Invoke(ctx, &awslambda.InvokeInput{FunctionName: aws.String(fn), InvocationType: lambdatypes.InvocationTypeEvent, Payload: payload})
			if err != nil {
				failures = append(failures, fmt.Errorf("resume %s: %w", id, err))
			}
		}
		n, _ := attrInt(item, "processed_pdfs")
		total, _ := attrInt(item, "total_pdfs")
		if n < 1 || total < n {
			continue
		}
		yes := func(k string) bool { v, ok := item[k].(*types.AttributeValueMemberBOOL); return ok && v.Value }
		blocked := item["pdf_review_held"] != nil || item["pdf_reviews_pending"] != nil
		status := ""
		if v, ok := item["qc_status"].(*types.AttributeValueMemberS); ok {
			status = v.Value
		}
		seen := 0
		if site, ok := item["site_approval"].(*types.AttributeValueMemberM); ok {
			if state, ok := site.Value["status"].(*types.AttributeValueMemberS); ok && state.Value == "STALE" {
				if yes("site_publish_pending") {
					invoke(o.publisherFnName, false)
				}
				continue
			}
			seen, _ = attrInt(site.Value, "seen")
		}
		attempts, _ := attrInt(item, "qc_attempts")
		if yes("site_publish_pending") || (n != seen && ((status == "" && (blocked || n < total)) || (attempts >= 5 && (status == "PENDING" || status == "VALIDATING")))) {
			invoke(o.validatorFnName, true)
		}
		if n != total || blocked {
			continue
		}
		until, _ := attrInt(item, "qc_validation_until")
		switch status {
		case "":
			invoke(o.aggregatorFnName, false)
		case "PENDING", "VALIDATING":
			if attempts < 5 && (status == "PENDING" || int64(until) < time.Now().UnixMilli()) {
				invoke(o.validatorFnName, false)
			}
		case "APPROVED":
			if yes("qc_dispatch_pending") || yes("qc_publish_pending") || (yes("qc_draft_pending") && item["newsletter_campaign_id"] == nil) {
				invoke(o.validatorFnName, false)
			}
		}
	}
	return errors.Join(failures...)
}

func enroll(in *dynamodb.UpdateItemInput, c CouncilListing, p dispatcher.Policy, now time.Time) {
	if !c.Unambiguous || c.Category != "Conseil municipal" {
		return
	}
	// Freeze the trusted identity for manual delivery as well. A later
	// rescan (including a year correction) cannot silently re-key a session.
	*in.ConditionExpression += " AND attribute_not_exists(council_id)"
	*in.UpdateExpression += ", newsletter_session = :session"
	in.ExpressionAttributeValues[":session"] = &types.AttributeValueMemberS{Value: c.Date}
	if !p.Eligible(c.Date, now, now) {
		return
	}
	*in.UpdateExpression += ", newsletter_policy = :policy"
	in.ExpressionAttributeValues[":policy"] = &types.AttributeValueMemberS{Value: p.Version}
}

func queueKey() map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"council_id": &types.AttributeValueMemberS{Value: dispatcher.Queue}}
}

func (o *orchestrator) checkHeartbeat(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	r, err := o.ddb.GetItem(ctx, &dynamodb.GetItemInput{TableName: &o.councilsTable, Key: queueKey(), ConsistentRead: aws.Bool(true)})
	if err != nil {
		log.Print("dispatcher heartbeat unavailable")
		return
	}
	last, _ := attrInt(r.Item, "heartbeat_at")
	if time.Now().Unix()-int64(last) < 86400 || r.Item["heartbeat_alert"] != nil {
		return
	}
	if err := o.cloud.Alert(ctx, "WatchDogCity: aucun passage confirmé du Dispatcher en 24 h."); err != nil {
		log.Print("heartbeat alert failed")
		return
	}
	_, err = o.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: &o.councilsTable, Key: queueKey(), UpdateExpression: aws.String("SET heartbeat_alert = :yes"), ExpressionAttributeValues: map[string]types.AttributeValue{":yes": &types.AttributeValueMemberBOOL{Value: true}}})
	if err != nil {
		log.Print("heartbeat alert state unavailable")
	}
}
