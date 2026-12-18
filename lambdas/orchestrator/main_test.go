package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	awslambda "github.com/aws/aws-sdk-go-v2/service/lambda"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	sqstypes "github.com/aws/aws-sdk-go-v2/service/sqs/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockDDB implements ddbClient for tests.
type mockDDB struct {
	scanItems   []map[string]types.AttributeValue
	getItemFn   func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	updateCount int
	updates     []*dynamodb.UpdateItemInput
}

func (m *mockDDB) GetItem(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	return m.getItemFn(ctx, in, opts...)
}

func (m *mockDDB) UpdateItem(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	m.updateCount++
	m.updates = append(m.updates, in)
	return &dynamodb.UpdateItemOutput{}, nil
}

func TestExpectedPDFIDsRejectsFilenameCollision(t *testing.T) {
	ids, err := expectedPDFIDs([]PDFItem{
		{URL: "https://example.test/a/D02.pdf"},
		{URL: "https://example.test/a/D01.pdf"},
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"D01.pdf", "D02.pdf"}, ids)
	_, err = expectedPDFIDs([]PDFItem{
		{URL: "https://example.test/a/D01.pdf"},
		{URL: "https://example.test/b/D01.pdf"},
	})
	require.Error(t, err)
}

func TestProcessedCouncilCorrectsReliableSessionDate(t *testing.T) {
	db := &mockDDB{getItemFn: func(_ context.Context, in *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
		if in.Key["council_id"].(*types.AttributeValueMemberS).Value == "metadata#next_council" {
			return &dynamodb.GetItemOutput{}, nil
		}
		return &dynamodb.GetItemOutput{Item: map[string]types.AttributeValue{
			"processed_pdfs": &types.AttributeValueMemberN{Value: "2"},
			"total_pdfs":     &types.AttributeValueMemberN{Value: "2"},
		}}, nil
	}}
	o := &orchestrator{
		ddb: db, scraper: &mockScraper{councils: []CouncilListing{{
			CouncilID: "c1", Date: "2025-12-16", Title: "Conseil du 16 décembre 2025",
			Summary: "Publié le 18 décembre", DateFromTitle: true,
		}}}, councilsTable: "councils",
	}
	require.NoError(t, o.handle(context.Background(), OrchestratorEvent{}))
	require.Len(t, db.updates, 1)
	assert.Contains(t, *db.updates[0].UpdateExpression, "#date = :d")
	assert.Equal(t, "2025-12-16", db.updates[0].ExpressionAttributeValues[":d"].(*types.AttributeValueMemberS).Value)
}

func TestProcessedCouncilDetectsMunicipalityPDFDrift(t *testing.T) {
	var site types.AttributeValue
	db := &mockDDB{getItemFn: func(_ context.Context, in *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
		if in.Key["council_id"].(*types.AttributeValueMemberS).Value == "metadata#next_council" {
			return &dynamodb.GetItemOutput{}, nil
		}
		item := map[string]types.AttributeValue{
			"processed_pdfs": &types.AttributeValueMemberN{Value: "2"},
			"total_pdfs":     &types.AttributeValueMemberN{Value: "2"},
			"expected_pdf_ids": &types.AttributeValueMemberL{Value: []types.AttributeValue{
				&types.AttributeValueMemberS{Value: "D01.pdf"},
				&types.AttributeValueMemberS{Value: "D02.pdf"},
			}},
		}
		item["qc_status"] = &types.AttributeValueMemberS{Value: "APPROVED"}
		if site != nil {
			item["site_approval"] = site
		}
		return &dynamodb.GetItemOutput{Item: item}, nil
	}}
	url := "https://example.test/c1"
	o := &orchestrator{
		ddb: db, councilsTable: "councils", scraper: &mockScraper{
			councils: []CouncilListing{{CouncilID: "c1", URL: url}},
			pdfs: map[string][]PDFItem{url: {
				{URL: "https://example.test/D01.pdf"},
				{URL: "https://example.test/D03.pdf"},
			}},
		},
	}
	err := o.handle(context.Background(), OrchestratorEvent{})
	require.ErrorContains(t, err, "1 council(s) failed")
	assert.Empty(t, db.updates, "source drift must not silently update an approved council")
	site = &types.AttributeValueMemberM{Value: map[string]types.AttributeValue{"status": &types.AttributeValueMemberS{Value: "APPROVED"}}}
	require.Error(t, o.handle(t.Context(), OrchestratorEvent{}))
	require.Len(t, db.updates, 1)
	require.Contains(t, *db.updates[0].UpdateExpression, "site_publish_pending")
	require.Equal(t, "STALE", db.updates[0].ExpressionAttributeValues[":stale"].(*types.AttributeValueMemberM).Value["status"].(*types.AttributeValueMemberS).Value)
}

func (m *mockDDB) PutItem(ctx context.Context, in *dynamodb.PutItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	return &dynamodb.PutItemOutput{}, nil
}

func (m *mockDDB) Query(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
	return &dynamodb.QueryOutput{}, nil
}

// mockSQS implements sqsClientAPI for tests.
type mockSQS struct {
	batchCount int
}

func (m *mockSQS) SendMessageBatch(ctx context.Context, in *sqs.SendMessageBatchInput, opts ...func(*sqs.Options)) (*sqs.SendMessageBatchOutput, error) {
	m.batchCount++
	entries := make([]sqstypes.SendMessageBatchResultEntry, len(in.Entries))
	for i, e := range in.Entries {
		entries[i] = sqstypes.SendMessageBatchResultEntry{Id: e.Id}
	}
	return &sqs.SendMessageBatchOutput{Successful: entries}, nil
}

// mockScraper implements scraperAPI for tests.
type mockScraper struct {
	councils []CouncilListing
	pdfs     map[string][]PDFItem
}

func (m *mockScraper) ScrapeCouncilList(ctx context.Context) ([]CouncilListing, error) {
	return m.councils, nil
}

func (m *mockScraper) ScrapePDFLinks(ctx context.Context, url string) ([]PDFItem, error) {
	return m.pdfs[url], nil
}

func (m *mockScraper) ScrapeNextCouncilDate(ctx context.Context, url string) (string, error) {
	return "", fmt.Errorf("skipped in test")
}

// TestBuildCouncilUpdateInput_FirstDiscovery covers the path where a council
// is seen for the first time: processed_pdfs and created_at must be seeded
// with the supplied values via if_not_exists.
func TestBuildCouncilUpdateInput_FirstDiscovery(t *testing.T) {
	now := time.Date(2026, 5, 19, 18, 0, 0, 0, time.UTC)
	c := CouncilListing{
		CouncilID: "council-2026-05",
		Title:     "Conseil municipal du 5 mai",
		Category:  "Conseil municipal",
		Date:      "2026-05-05",
		URL:       "https://example.test/c1",
		Summary:   "Ordre du jour résumé",
	}

	in := buildCouncilUpdateInput("councils-test", c, []string{"D01.pdf", "D02.pdf", "D03.pdf", "D04.pdf"}, 0, now)

	require.NotNil(t, in.TableName)
	assert.Equal(t, "councils-test", *in.TableName)

	expr := *in.UpdateExpression
	assert.Contains(t, expr, "processed_pdfs = if_not_exists(processed_pdfs, :pp)",
		"counter must be preserved if it already exists")
	assert.Contains(t, expr, "created_at = if_not_exists(created_at, :ca)",
		"created_at must never be overwritten")
	assert.Contains(t, expr, "total_pdfs = :tp",
		"total_pdfs must follow the live scrape value")
	assert.Contains(t, expr, "expected_pdf_ids = :ids")
	assert.Contains(t, expr, "#date = :d", "'date' is reserved and must be aliased")
	assert.Equal(t, "date", in.ExpressionAttributeNames["#date"])

	assert.Equal(t, "council-2026-05",
		in.Key["council_id"].(*types.AttributeValueMemberS).Value)
	assert.Equal(t, "0", in.ExpressionAttributeValues[":pp"].(*types.AttributeValueMemberN).Value)
	assert.Equal(t, "4", in.ExpressionAttributeValues[":tp"].(*types.AttributeValueMemberN).Value)
	assert.Len(t, in.ExpressionAttributeValues[":ids"].(*types.AttributeValueMemberL).Value, 4)
	assert.Equal(t, now.Format(time.RFC3339),
		in.ExpressionAttributeValues[":ca"].(*types.AttributeValueMemberS).Value)
	assert.Equal(t, c.Title, in.ExpressionAttributeValues[":t"].(*types.AttributeValueMemberS).Value)
	assert.Equal(t, c.Summary, in.ExpressionAttributeValues[":s"].(*types.AttributeValueMemberS).Value)
	assert.Equal(t, c.Category, in.ExpressionAttributeValues[":c"].(*types.AttributeValueMemberS).Value)
	assert.Equal(t, c.Date, in.ExpressionAttributeValues[":d"].(*types.AttributeValueMemberS).Value)
	assert.Equal(t, c.URL, in.ExpressionAttributeValues[":u"].(*types.AttributeValueMemberS).Value)
}

// TestBuildCouncilUpdateInput_RescanPreservesCounter mirrors the race
// scenario the fix targets: the orchestrator re-emits an update while the
// worker is still incrementing processed_pdfs. The :pp value is still
// transmitted (as a seed for first-discovery cases) but the expression must
// route it through if_not_exists.
func TestBuildCouncilUpdateInput_RescanPreservesCounter(t *testing.T) {
	in := buildCouncilUpdateInput(
		"councils-test",
		CouncilListing{CouncilID: "council-rescan"},
		[]string{"a", "b", "c", "d", "e"},
		3,
		time.Date(2026, 5, 19, 18, 0, 0, 0, time.UTC),
	)

	assert.True(t,
		strings.Contains(*in.UpdateExpression, "if_not_exists(processed_pdfs, :pp)"),
		"rescan must preserve in-flight counter via if_not_exists")
	assert.Equal(t, "3", in.ExpressionAttributeValues[":pp"].(*types.AttributeValueMemberN).Value)
	assert.Equal(t, "5", in.ExpressionAttributeValues[":tp"].(*types.AttributeValueMemberN).Value)
}

// TestBuildCouncilUpdateInput_AllowsShrinkingTotal — if the source page
// removes PDFs after some were already processed, the helper still emits a
// well-formed update; the surrounding orchestrator is responsible for
// logging the anomaly.
func TestBuildCouncilUpdateInput_AllowsShrinkingTotal(t *testing.T) {
	in := buildCouncilUpdateInput(
		"councils-test",
		CouncilListing{CouncilID: "council-shrink"},
		[]string{"a", "b"},
		3,
		time.Now(),
	)
	assert.Equal(t, "2", in.ExpressionAttributeValues[":tp"].(*types.AttributeValueMemberN).Value)
	assert.Equal(t, "3", in.ExpressionAttributeValues[":pp"].(*types.AttributeValueMemberN).Value)
}

// TestHandleIsolatesPerCouncilErrors verifies that a GetItem failure on one
// council does not abort the entire cycle: councils before and after the
// failing one must still be processed (UpdateItem called for each).
func TestHandleIsolatesPerCouncilErrors(t *testing.T) {
	councils := []CouncilListing{
		{CouncilID: "c1", Title: "Council 1", URL: "https://example.test/c1", Category: "Conseil municipal", Date: "2026-01-01"},
		{CouncilID: "c2", Title: "Council 2", URL: "https://example.test/c2", Category: "Conseil municipal", Date: "2026-02-01"},
		{CouncilID: "c3", Title: "Council 3", URL: "https://example.test/c3", Category: "Conseil municipal", Date: "2026-03-01"},
	}

	db := &mockDDB{
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			id := in.Key["council_id"].(*types.AttributeValueMemberS).Value
			if id == "c2" {
				return nil, fmt.Errorf("simulated DynamoDB error")
			}
			return &dynamodb.GetItemOutput{}, nil
		},
	}
	sqsMock := &mockSQS{}
	scraperMock := &mockScraper{
		councils: councils,
		pdfs: map[string][]PDFItem{
			"https://example.test/c1": {{Title: "PDF1", URL: "https://example.test/c1/doc.pdf"}},
			"https://example.test/c3": {{Title: "PDF3", URL: "https://example.test/c3/doc.pdf"}},
		},
	}

	o := &orchestrator{
		ddb:                db,
		sqs:                sqsMock,
		scraper:            scraperMock,
		councilsTable:      "councils-test",
		deliberationsTable: "deliberations-test",
		queueURL:           "https://sqs.test/queue",
	}

	err := o.handle(context.Background(), OrchestratorEvent{})
	require.Error(t, err, "handle must return an error when a council fails")
	assert.Equal(t, 2, db.updateCount, "UpdateItem must be called for c1 and c3, not c2")
	assert.Equal(t, 2, sqsMock.batchCount, "one SQS batch per successfully processed council")
}

func TestDraftPilotScopesEnqueueAndStoresMode(t *testing.T) {
	const url = "https://example.test/council"
	d := &mockDDB{getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
		require.Equal(t, url, in.Key["council_id"].(*types.AttributeValueMemberS).Value)
		return &dynamodb.GetItemOutput{}, nil
	}}
	q := &mockSQS{}
	o := orchestrator{ddb: d, sqs: q, scraper: &mockScraper{councils: []CouncilListing{
		{CouncilID: "other", URL: "other", Category: "Conseil municipal"}, {CouncilID: url, URL: url, Category: "Conseil municipal"}},
		pdfs: map[string][]PDFItem{url: {{URL: "https://example.test/D01.pdf"}}}}}
	require.Error(t, o.handle(context.Background(), OrchestratorEvent{DraftOnly: true}))
	require.Error(t, o.handle(context.Background(), OrchestratorEvent{TargetURL: url}))
	require.Error(t, o.handle(context.Background(), OrchestratorEvent{DraftOnly: true, TargetURL: "missing"}))
	require.NoError(t, o.handle(context.Background(), OrchestratorEvent{DraftOnly: true, TargetURL: url}))
	require.Len(t, d.updates, 1)
	require.Contains(t, *d.updates[0].UpdateExpression, "newsletter_draft_only = :draft")
	require.True(t, d.updates[0].ExpressionAttributeValues[":draft"].(*types.AttributeValueMemberBOOL).Value)
	require.Equal(t, 1, q.batchCount)
}

func (m *mockDDB) Scan(_ context.Context, in *dynamodb.ScanInput, _ ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
	return &dynamodb.ScanOutput{Items: m.scanItems}, nil
}

type recoveryLambda struct{ calls []*awslambda.InvokeInput }

func (m *recoveryLambda) Invoke(_ context.Context, in *awslambda.InvokeInput, _ ...func(*awslambda.Options)) (*awslambda.InvokeOutput, error) {
	m.calls = append(m.calls, in)
	return &awslambda.InvokeOutput{}, nil
}

func TestRecoveryIndependentOfListing(t *testing.T) {
	row := func(id string, n string) map[string]types.AttributeValue {
		return map[string]types.AttributeValue{"council_id": &types.AttributeValueMemberS{Value: id}, "processed_pdfs": &types.AttributeValueMemberN{Value: n}, "total_pdfs": &types.AttributeValueMemberN{Value: "2"}}
	}
	incomplete := row("partial", "1")
	incomplete["pdf_review_held"] = &types.AttributeValueMemberBOOL{Value: true}
	pending := row("C", "2")
	pending["qc_status"] = &types.AttributeValueMemberS{Value: "PENDING"}
	interrupted := row("retry", "2")
	interrupted["qc_status"] = &types.AttributeValueMemberS{Value: "QUARANTINED"}
	interrupted["site_publish_pending"] = &types.AttributeValueMemberBOOL{Value: true}
	db := &mockDDB{scanItems: []map[string]types.AttributeValue{pending, row("metadata#pdf#private", "2"), incomplete, row("lost", "2"), interrupted}}
	client := &recoveryLambda{}
	o := orchestrator{ddb: db, lambda: client, validatorFnName: "validator", aggregatorFnName: "aggregator", scraper: &mockScraper{}}
	require.NoError(t, o.handle(context.Background(), OrchestratorEvent{}))
	require.Len(t, client.calls, 4)
	require.JSONEq(t, `{"council_id":"partial","site_only":true}`, string(client.calls[1].Payload))
	require.Equal(t, "aggregator", *client.calls[2].FunctionName)
	require.JSONEq(t, `{"council_id":"lost"}`, string(client.calls[2].Payload))
	require.JSONEq(t, `{"council_id":"retry","site_only":true}`, string(client.calls[3].Payload))
	require.Equal(t, "validator", *client.calls[0].FunctionName)
	require.JSONEq(t, `{"council_id":"C"}`, string(client.calls[0].Payload))
}

func TestOnlyMissingOrExpiredDocumentsCanResume(t *testing.T) {
	now := time.UnixMilli(1000)
	field := fmt.Sprintf("pdf_hold_%x", sha256.Sum256([]byte("A.pdf")))
	item := map[string]types.AttributeValue{"pdf_review_held": &types.AttributeValueMemberBOOL{Value: true}, field: &types.AttributeValueMemberM{}}
	require.True(t, canQueuePDF(item, "B.pdf", now))
	require.False(t, canQueuePDF(item, "A.pdf", now))
	item[field] = &types.AttributeValueMemberS{Value: "owner"}
	require.False(t, canQueuePDF(item, "A.pdf", now))
	item[field+"_until"] = &types.AttributeValueMemberN{Value: "1000"}
	require.False(t, canQueuePDF(item, "A.pdf", now))
	item[field+"_until"] = &types.AttributeValueMemberN{Value: "999"}
	require.True(t, canQueuePDF(item, "A.pdf", now))
	item[field+"_tries"] = &types.AttributeValueMemberN{Value: "5"}
	require.False(t, canQueuePDF(item, "A.pdf", now))
	item[field+"_resume"] = &types.AttributeValueMemberS{Value: "checkpoint"}
	require.True(t, canQueuePDF(item, "A.pdf", now))
	item[field+"_continued"] = item[field+"_resume"]
	require.False(t, canQueuePDF(item, "A.pdf", now))
}
