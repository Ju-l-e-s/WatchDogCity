package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	awslambda "github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/watchdog/shared"
)

// ── Test helpers ─────────────────────────────────────────────────────────────

func ptrInt(i int) *int       { return &i }
func ptrStr(s string) *string { return &s }

// okDelibRec returns a fully-valid deliberationRec for DynamoDB.
func okDelibRec(id string) deliberationRec {
	ctx := "Contexte factuel."
	dec := "La ville approuve le projet."
	imp := "Impact direct sur les habitants."
	return deliberationRec{
		ID:             id,
		Counted:        true,
		FactCheckModel: "gemini-2.5-pro",
		FactCheckedAt:  "2026-10-03T10:00:00Z",
		Title:          "Délibération " + id,
		Summary:        "Résumé court.",
		TopicTag:       "Budget",
		PDFURL:         "https://example.com/" + id + ".pdf",
		AnalysisData: analysisDataRec{
			Contexte: &ctx,
			Decision: &dec,
			Impacts:  &imp,
		},
		BudgetImpact:  1000,
		BudgetType:    "DÉPENSE",
		ClimateImpact: "neutre",
		HasVote:       true,
		VotePour:      ptrInt(35),
		VoteContre:    ptrInt(0),
		VoteAbst:      ptrInt(0),
		IsSubstantial: true,
	}
}

func okCouncilRec() councilRec {
	return councilRec{
		CouncilID:     "council-1",
		Title:         "Conseil municipal du 15 mars 2025",
		Category:      "Conseil municipal",
		Date:          "2025-03-15",
		TotalPdfs:     3,
		ProcessedPdfs: 3,
		QcStatus:      "PENDING",
		QcAttempts:    0,
	}
}

// okVerdictApproved returns an APPROVED verdict.
func okVerdictApproved() shared.Verdict {
	return shared.Verdict{Status: "APPROVED", Violations: nil}
}

// okVerdictQuarantined returns a QUARANTINED verdict with one HIGH violation.
func okVerdictQuarantined() shared.Verdict {
	return shared.Verdict{
		Status: "QUARANTINED",
		Violations: []shared.Violation{{
			Rule:           "D2_BUDGET_AUCUN_NONZERO",
			Severity:       shared.SeverityHigh,
			DeliberationID: "delib-1",
			Field:          "budget_impact",
			Detail:         "budget_type=AUCUN but budget_impact=100",
		}},
	}
}

// marshalCouncil marshals a councilRec to a DynamoDB attribute-value map.
func marshalCouncil(c councilRec) map[string]ddbtypes.AttributeValue {
	m, err := attributevalue.MarshalMap(c)
	if err != nil {
		panic(err)
	}
	return m
}

// marshalDelib marshals a deliberationRec to a DynamoDB attribute-value map.
func marshalDelib(d deliberationRec) map[string]ddbtypes.AttributeValue {
	m, err := attributevalue.MarshalMap(d)
	if err != nil {
		panic(err)
	}
	return m
}

// makeHandler builds a ValidatorHandler with the given mocks and sensible defaults.
func makeHandler(ddb ddbAPI, lambdaClient lambdaAPI, _ *mockSQS) *ValidatorHandler {
	return &ValidatorHandler{
		ddb:                ddb,
		lambdaClient:       lambdaClient,
		councilsTable:      "councils",
		deliberationsTable: "deliberations",
		publisherFnName:    "publisher-fn",
		notifierFnName:     "notifier-fn",
		geminiDeps:         shared.GeminiDeps{APIKey: "", Model: ""},
		cfg:                shared.DefaultQcConfig(),
	}
}

// ── Mock DDB ─────────────────────────────────────────────────────────────────

type mockDDB struct {
	getItemFn    func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	queryFn      func(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error)
	scanFn       func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error)
	updateItemFn func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
	deleteItemFn func(ctx context.Context, in *dynamodb.DeleteItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error)

	updateItemCalls []*dynamodb.UpdateItemInput
	deleteItemCalls []*dynamodb.DeleteItemInput
}

func (m *mockDDB) GetItem(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	return m.getItemFn(ctx, in, opts...)
}
func (m *mockDDB) Query(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
	return m.queryFn(ctx, in, opts...)
}
func (m *mockDDB) Scan(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
	return m.scanFn(ctx, in, opts...)
}
func (m *mockDDB) UpdateItem(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	m.updateItemCalls = append(m.updateItemCalls, in)
	if m.updateItemFn != nil {
		return m.updateItemFn(ctx, in, opts...)
	}
	return &dynamodb.UpdateItemOutput{}, nil
}
func (m *mockDDB) DeleteItem(ctx context.Context, in *dynamodb.DeleteItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error) {
	m.deleteItemCalls = append(m.deleteItemCalls, in)
	if m.deleteItemFn != nil {
		return m.deleteItemFn(ctx, in, opts...)
	}
	return &dynamodb.DeleteItemOutput{}, nil
}

// ── Mock Lambda ──────────────────────────────────────────────────────────────

type mockLambda struct {
	invokeFn    func(ctx context.Context, in *awslambda.InvokeInput, opts ...func(*awslambda.Options)) (*awslambda.InvokeOutput, error)
	invokeCalls []*awslambda.InvokeInput
}

func (m *mockLambda) Invoke(ctx context.Context, in *awslambda.InvokeInput, opts ...func(*awslambda.Options)) (*awslambda.InvokeOutput, error) {
	m.invokeCalls = append(m.invokeCalls, in)
	if m.invokeFn != nil {
		return m.invokeFn(ctx, in, opts...)
	}
	return &awslambda.InvokeOutput{}, nil
}

// ── Mock SQS ─────────────────────────────────────────────────────────────────

type mockSQS struct {
	sendMessageFn    func(ctx context.Context, in *sqs.SendMessageInput, opts ...func(*sqs.Options)) (*sqs.SendMessageOutput, error)
	sendMessageCalls []*sqs.SendMessageInput
}

func (m *mockSQS) SendMessage(ctx context.Context, in *sqs.SendMessageInput, opts ...func(*sqs.Options)) (*sqs.SendMessageOutput, error) {
	m.sendMessageCalls = append(m.sendMessageCalls, in)
	if m.sendMessageFn != nil {
		return m.sendMessageFn(ctx, in, opts...)
	}
	return &sqs.SendMessageOutput{}, nil
}

// ── claimValidating tests ────────────────────────────────────────────────────

func TestClaimValidating_Success(t *testing.T) {
	ddb := &mockDDB{
		updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			return &dynamodb.UpdateItemOutput{}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	err := h.claimValidating(context.Background(), "council-1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(ddb.updateItemCalls) != 1 {
		t.Fatalf("expected 1 UpdateItem call, got %d", len(ddb.updateItemCalls))
	}
	in := ddb.updateItemCalls[0]
	if *in.TableName != "councils" {
		t.Errorf("expected table=councils, got %q", *in.TableName)
	}
	if *in.ConditionExpression != "(attribute_not_exists(qc_attempts) OR qc_attempts < :max) AND (qc_status = :pending OR (qc_status = :validating AND qc_validation_until < :now)) AND attribute_not_exists(pdf_review_held) AND attribute_not_exists(pdf_reviews_pending)" {
		t.Errorf("unexpected ConditionExpression: %q", *in.ConditionExpression)
	}
}

func TestClaimValidating_AlreadyClaimed(t *testing.T) {
	ddb := &mockDDB{
		updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			return nil, &ddbtypes.ConditionalCheckFailedException{Message: aws.String("conditional check failed")}
		},
	}
	h := makeHandler(ddb, nil, nil)
	err := h.claimValidating(context.Background(), "council-1")
	if !errors.Is(err, errAlreadyClaimed) {
		t.Fatalf("expected errAlreadyClaimed, got %v", err)
	}
}

func TestClaimValidating_OtherDDBError(t *testing.T) {
	ddb := &mockDDB{
		updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			return nil, fmt.Errorf("internal server error")
		},
	}
	h := makeHandler(ddb, nil, nil)
	err := h.claimValidating(context.Background(), "council-1")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if errors.Is(err, errAlreadyClaimed) {
		t.Errorf("should not be errAlreadyClaimed for generic error")
	}
}

// ── handleQuarantine tests ───────────────────────────────────────────────────

func TestHandleQuarantine_Success(t *testing.T) {
	ddb := &mockDDB{
		updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			return &dynamodb.UpdateItemOutput{}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	err := h.handleQuarantine(context.Background(), "council-1", okVerdictQuarantined())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(ddb.updateItemCalls) != 1 {
		t.Fatalf("expected 1 UpdateItem call, got %d", len(ddb.updateItemCalls))
	}
	in := ddb.updateItemCalls[0]
	// Verify the value mapped to :q is "QUARANTINED" (it's an attribute value, not in the expression text)
	vals := in.ExpressionAttributeValues
	qVal, ok := vals[":q"].(*ddbtypes.AttributeValueMemberS)
	if !ok {
		t.Fatal("expected :q to be AttributeValueMemberS")
	}
	if qVal.Value != "QUARANTINED" {
		t.Errorf("expected :q = QUARANTINED, got %q", qVal.Value)
	}
	// Verify violations JSON is present and valid
	vVal, ok := vals[":v"].(*ddbtypes.AttributeValueMemberS)
	if !ok {
		t.Fatal("expected :v to be AttributeValueMemberS")
	}
	if vVal.Value == "" {
		t.Error("expected :v (violations JSON) to be non-empty")
	}
	// Verify ConditionalExpression
	if *in.ConditionExpression != "qc_status = :validating AND qc_validation_until = :until" {
		t.Errorf("ConditionExpression mismatch: %q", *in.ConditionExpression)
	}
	// Verify the update expression contains the expected fields
	if !strings.Contains(*in.UpdateExpression, "qc_status") {
		t.Errorf("UpdateExpression should contain qc_status, got %q", *in.UpdateExpression)
	}
}

func TestHandleQuarantine_AlreadyWritten_Idempotent(t *testing.T) {
	ddb := &mockDDB{
		updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			return nil, &ddbtypes.ConditionalCheckFailedException{Message: aws.String("conditional check failed")}
		},
	}
	h := makeHandler(ddb, nil, nil)
	err := h.handleQuarantine(context.Background(), "council-1", okVerdictQuarantined())
	if err != nil {
		t.Fatalf("expected nil (idempotent), got %v", err)
	}
}

// ── invokeNotifier tests ─────────────────────────────────────────────────────

func TestInvokeNotifier_EmptyFunctionName(t *testing.T) {
	lambda := &mockLambda{}
	h := makeHandler(nil, lambda, nil)
	h.notifierFnName = ""
	params := &shared.NewsletterParams{EmailSubject: "test"}
	h.invokeNotifier(context.Background(), "council-1", params)
	if len(lambda.invokeCalls) != 0 {
		t.Errorf("expected no Invoke calls, got %d", len(lambda.invokeCalls))
	}
}

func TestInvokeNotifier_Disabled(t *testing.T) {
	lambda := &mockLambda{}
	h := makeHandler(nil, lambda, nil)
	h.notifierFnName = "disabled"
	params := &shared.NewsletterParams{EmailSubject: "test"}
	h.invokeNotifier(context.Background(), "council-1", params)
	if len(lambda.invokeCalls) != 0 {
		t.Errorf("expected no Invoke calls for 'disabled', got %d", len(lambda.invokeCalls))
	}
}

func TestInvokeNotifier_Placeholder(t *testing.T) {
	lambda := &mockLambda{}
	h := makeHandler(nil, lambda, nil)
	h.notifierFnName = "placeholder"
	params := &shared.NewsletterParams{EmailSubject: "test"}
	h.invokeNotifier(context.Background(), "council-1", params)
	if len(lambda.invokeCalls) != 0 {
		t.Errorf("expected no Invoke calls for 'placeholder', got %d", len(lambda.invokeCalls))
	}
}

func TestInvokeNotifier_Valid(t *testing.T) {
	lambda := &mockLambda{}
	h := makeHandler(nil, lambda, nil)
	h.notifierFnName = "notifier-prod"
	params := &shared.NewsletterParams{EmailSubject: "test"}
	h.invokeNotifier(context.Background(), "council-1", params)

	if len(lambda.invokeCalls) != 1 {
		t.Fatalf("expected 1 Invoke call, got %d", len(lambda.invokeCalls))
	}
	in := lambda.invokeCalls[0]
	if *in.FunctionName != "notifier-prod" {
		t.Errorf("expected FunctionName=notifier-prod, got %q", *in.FunctionName)
	}
	if in.InvocationType != lambdatypes.InvocationTypeEvent {
		t.Errorf("expected InvocationType=Event, got %q", in.InvocationType)
	}
	if in.Payload == nil || len(in.Payload) == 0 {
		t.Error("expected non-empty Payload")
	}
	// Verify the payload contains council_id and newsletter_params
	var payload map[string]interface{}
	if err := json.Unmarshal(in.Payload, &payload); err != nil {
		t.Fatalf("payload is not valid JSON: %v", err)
	}
	if _, ok := payload["council_id"]; !ok {
		t.Error("payload missing council_id")
	}
	if _, ok := payload["newsletter_params"]; !ok {
		t.Error("payload missing newsletter_params")
	}
}

func TestInvokeNotifier_InvokeError_Logged(t *testing.T) {
	lambda := &mockLambda{
		invokeFn: func(ctx context.Context, in *awslambda.InvokeInput, opts ...func(*awslambda.Options)) (*awslambda.InvokeOutput, error) {
			return nil, fmt.Errorf("invoke failed")
		},
	}
	h := makeHandler(nil, lambda, nil)
	h.notifierFnName = "notifier-prod"
	params := &shared.NewsletterParams{EmailSubject: "test"}
	// Should not panic — errors are logged, not returned
	h.invokeNotifier(context.Background(), "council-1", params)
	if len(lambda.invokeCalls) != 1 {
		t.Fatalf("expected 1 Invoke call, got %d", len(lambda.invokeCalls))
	}
}

// ── invokePublisher tests ────────────────────────────────────────────────────

func TestInvokePublisher_Success(t *testing.T) {
	lambda := &mockLambda{}
	h := makeHandler(nil, lambda, nil)
	h.invokePublisher(context.Background(), "council-1")

	if len(lambda.invokeCalls) != 1 {
		t.Fatalf("expected 1 Invoke call, got %d", len(lambda.invokeCalls))
	}
	in := lambda.invokeCalls[0]
	if *in.FunctionName != "publisher-fn" {
		t.Errorf("expected FunctionName=publisher-fn, got %q", *in.FunctionName)
	}
	if in.InvocationType != lambdatypes.InvocationTypeEvent {
		t.Errorf("expected InvocationType=Event, got %q", in.InvocationType)
	}
	if in.Payload == nil {
		t.Error("expected non-nil Payload")
	}
	var payload map[string]string
	if err := json.Unmarshal(in.Payload, &payload); err != nil {
		t.Fatalf("payload is not valid JSON: %v", err)
	}
	if payload["council_id"] != "council-1" {
		t.Errorf("expected council_id=council-1, got %q", payload["council_id"])
	}
}

func TestInvokePublisher_InvokeError_Logged(t *testing.T) {
	lambda := &mockLambda{
		invokeFn: func(ctx context.Context, in *awslambda.InvokeInput, opts ...func(*awslambda.Options)) (*awslambda.InvokeOutput, error) {
			return nil, fmt.Errorf("invoke failed")
		},
	}
	h := makeHandler(nil, lambda, nil)
	// Should not panic
	h.invokePublisher(context.Background(), "council-1")
	if len(lambda.invokeCalls) != 1 {
		t.Fatalf("expected 1 Invoke call, got %d", len(lambda.invokeCalls))
	}
}

// ── fetchCouncil tests ───────────────────────────────────────────────────────

func TestFetchCouncil_Found(t *testing.T) {
	c := okCouncilRec()
	ddb := &mockDDB{
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			return &dynamodb.GetItemOutput{Item: marshalCouncil(c)}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	got, err := h.fetchCouncil(context.Background(), "council-1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got.CouncilID != "council-1" {
		t.Errorf("expected council_id=council-1, got %q", got.CouncilID)
	}
	if got.Title != "Conseil municipal du 15 mars 2025" {
		t.Errorf("title mismatch: %q", got.Title)
	}
}

func TestFetchCouncil_NotFound(t *testing.T) {
	ddb := &mockDDB{
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			return &dynamodb.GetItemOutput{Item: nil}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	_, err := h.fetchCouncil(context.Background(), "council-1")
	if err == nil {
		t.Fatal("expected error for missing council")
	}
	if !strings.Contains(err.Error(), "not found") {
		t.Errorf("expected 'not found' in error, got %q", err.Error())
	}
}

func TestFetchCouncil_DDBError(t *testing.T) {
	ddb := &mockDDB{
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			return nil, fmt.Errorf("dynamodb unavailable")
		},
	}
	h := makeHandler(ddb, nil, nil)
	_, err := h.fetchCouncil(context.Background(), "council-1")
	if err == nil {
		t.Fatal("expected error for DDB failure")
	}
}

// ── fetchDeliberations tests ─────────────────────────────────────────────────

func TestFetchDeliberations_Found(t *testing.T) {
	d1 := okDelibRec("d1")
	d2 := okDelibRec("d2")
	ddb := &mockDDB{
		queryFn: func(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			return &dynamodb.QueryOutput{
				Items:            []map[string]ddbtypes.AttributeValue{marshalDelib(d1), marshalDelib(d2)},
				LastEvaluatedKey: nil,
			}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	got, err := h.fetchDeliberations(context.Background(), "council-1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 deliberations, got %d", len(got))
	}
	if got[0].ID != "d1" {
		t.Errorf("expected d1, got %q", got[0].ID)
	}
}

func TestFetchDeliberations_Empty(t *testing.T) {
	ddb := &mockDDB{
		queryFn: func(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			return &dynamodb.QueryOutput{Items: nil, LastEvaluatedKey: nil}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	got, err := h.fetchDeliberations(context.Background(), "council-1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected 0 deliberations, got %d", len(got))
	}
}

func TestFetchDeliberations_DDBError(t *testing.T) {
	ddb := &mockDDB{
		queryFn: func(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			return nil, fmt.Errorf("query failed")
		},
	}
	h := makeHandler(ddb, nil, nil)
	_, err := h.fetchDeliberations(context.Background(), "council-1")
	if err == nil {
		t.Fatal("expected error")
	}
}

// ── computeBaseline tests ────────────────────────────────────────────────────

func TestComputeBaseline_WithData(t *testing.T) {
	ddb := &mockDDB{
		scanFn: func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
			return &dynamodb.ScanOutput{
				Items: []map[string]ddbtypes.AttributeValue{
					{
						"qc_neant_rate":   &ddbtypes.AttributeValueMemberN{Value: "0.3"},
						"qc_budget_total": &ddbtypes.AttributeValueMemberN{Value: "50000"},
					},
					{
						"qc_neant_rate":   &ddbtypes.AttributeValueMemberN{Value: "0.1"},
						"qc_budget_total": &ddbtypes.AttributeValueMemberN{Value: "10000"},
					},
					{
						"qc_neant_rate":   &ddbtypes.AttributeValueMemberN{Value: "0.2"},
						"qc_budget_total": &ddbtypes.AttributeValueMemberN{Value: "30000"},
					},
				},
				LastEvaluatedKey: nil,
			}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	base, err := h.computeBaseline(context.Background())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if base.SampleSize != 3 {
		t.Errorf("expected SampleSize=3, got %d", base.SampleSize)
	}
	// Median of [10000, 30000, 50000] = 30000
	if base.BudgetMedian != 30000 {
		t.Errorf("expected BudgetMedian=30000, got %d", base.BudgetMedian)
	}
	// Mean = (0.3+0.1+0.2)/3 = 0.2
	if base.NeantRateMean < 0.19 || base.NeantRateMean > 0.21 {
		t.Errorf("expected NeantRateMean≈0.2, got %f", base.NeantRateMean)
	}
}

func TestComputeBaseline_Empty(t *testing.T) {
	ddb := &mockDDB{
		scanFn: func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
			return &dynamodb.ScanOutput{Items: nil, LastEvaluatedKey: nil}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	base, err := h.computeBaseline(context.Background())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if base.SampleSize != 0 {
		t.Errorf("expected SampleSize=0, got %d", base.SampleSize)
	}
}

func TestComputeBaseline_ScanError(t *testing.T) {
	ddb := &mockDDB{
		scanFn: func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
			return nil, fmt.Errorf("scan failed")
		},
	}
	h := makeHandler(ddb, nil, nil)
	_, err := h.computeBaseline(context.Background())
	if err == nil {
		t.Fatal("expected error for scan failure")
	}
}

// ── fetchNextMeeting tests ───────────────────────────────────────────────────

func TestFetchNextMeeting_Found(t *testing.T) {
	ddb := &mockDDB{
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			key := in.Key["council_id"].(*ddbtypes.AttributeValueMemberS).Value
			if key == "metadata#next_council" {
				meta, _ := attributevalue.MarshalMap(struct {
					DateText string `dynamodbav:"date_text"`
				}{DateText: "22 avril 2025"})
				return &dynamodb.GetItemOutput{Item: meta}, nil
			}
			return &dynamodb.GetItemOutput{}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	got := h.fetchNextMeeting(context.Background())
	if got != "22 avril 2025" {
		t.Errorf("expected '22 avril 2025', got %q", got)
	}
}

func TestFetchNextMeeting_NotFound(t *testing.T) {
	ddb := &mockDDB{
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			return &dynamodb.GetItemOutput{Item: nil}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	got := h.fetchNextMeeting(context.Background())
	if got != "" {
		t.Errorf("expected empty string for missing meeting, got %q", got)
	}
}

func TestFetchNextMeeting_DDBError(t *testing.T) {
	ddb := &mockDDB{
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			return nil, fmt.Errorf("dynamodb down")
		},
	}
	h := makeHandler(ddb, nil, nil)
	got := h.fetchNextMeeting(context.Background())
	if got != "" {
		t.Errorf("expected empty string on error, got %q", got)
	}
}

// ── fetchGlobalStats tests ───────────────────────────────────────────────────

func TestFetchGlobalStats_Success(t *testing.T) {
	ddb := &mockDDB{scanFn: func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
		if *in.TableName != "councils" || !strings.Contains(*in.FilterExpression, "processed_pdfs = total_pdfs") || !strings.Contains(*in.FilterExpression, "qc_status = :ok") {
			t.Fatal("unfiltered statistics")
		}
		return &dynamodb.ScanOutput{Items: []map[string]ddbtypes.AttributeValue{
			{"total_pdfs": &ddbtypes.AttributeValueMemberN{Value: "42"}}, {"total_pdfs": &ddbtypes.AttributeValueMemberN{Value: "8"}},
			{"council_id": &ddbtypes.AttributeValueMemberS{Value: "legacy"}, "total_pdfs": &ddbtypes.AttributeValueMemberN{Value: "2"}},
			{"qc_completeness_version": &ddbtypes.AttributeValueMemberN{Value: "3"}, "total_pdfs": &ddbtypes.AttributeValueMemberN{Value: "2"}}}}, nil
	}, queryFn: func(context.Context, *dynamodb.QueryInput, ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
		return &dynamodb.QueryOutput{Items: []map[string]ddbtypes.AttributeValue{{}}}, nil
	}}
	n, m := makeHandler(ddb, nil, nil).fetchGlobalStats(t.Context())
	if n != 2 || m != 50 {
		t.Fatalf("stats %d/%d", n, m)
	}
}

func TestFetchGlobalStats_ScanError(t *testing.T) {
	ddb := &mockDDB{
		scanFn: func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
			return nil, fmt.Errorf("scan failed")
		},
	}
	h := makeHandler(ddb, nil, nil)
	councils, delibs := h.fetchGlobalStats(context.Background())
	if councils != 0 || delibs != 0 {
		t.Errorf("expected 0,0 on scan error, got %d,%d", councils, delibs)
	}
}

// ── toDeliberationViews tests ────────────────────────────────────────────────

func TestToDeliberationViews(t *testing.T) {
	recs := []deliberationRec{okDelibRec("d1"), okDelibRec("d2")}
	views := toDeliberationViews(recs)
	if len(views) != 2 {
		t.Fatalf("expected 2 views, got %d", len(views))
	}
	if views[0].ID != "d1" {
		t.Errorf("expected d1, got %q", views[0].ID)
	}
	if views[0].Title != "Délibération d1" {
		t.Errorf("title mismatch: %q", views[0].Title)
	}
	if views[0].BudgetImpact != 1000 {
		t.Errorf("budget mismatch: %d", views[0].BudgetImpact)
	}
	if views[0].HasVote != true {
		t.Error("expected HasVote=true")
	}
}

func TestToDeliberationViews_EmptyBreakdown(t *testing.T) {
	r := okDelibRec("d1")
	r.BudgetBreakdown = nil
	views := toDeliberationViews([]deliberationRec{r})
	if len(views) != 1 {
		t.Fatalf("expected 1 view, got %d", len(views))
	}
	if len(views[0].BudgetBreakdown) != 0 {
		t.Errorf("expected empty breakdown, got %d items", len(views[0].BudgetBreakdown))
	}
}

func TestToDeliberationViews_WithBreakdown(t *testing.T) {
	r := okDelibRec("d1")
	r.BudgetBreakdown = []budgetBreakdownRec{
		{TopicTag: "Sport", Label: "stade", Amount: 600},
		{TopicTag: "Culture", Label: "theatre", Amount: 400},
	}
	views := toDeliberationViews([]deliberationRec{r})
	if len(views[0].BudgetBreakdown) != 2 {
		t.Fatalf("expected 2 breakdown items, got %d", len(views[0].BudgetBreakdown))
	}
	if views[0].BudgetBreakdown[0].TopicTag != "Sport" {
		t.Errorf("breakdown tag mismatch: %q", views[0].BudgetBreakdown[0].TopicTag)
	}
	if views[0].BudgetBreakdown[0].Amount != 600 {
		t.Errorf("breakdown amount mismatch: %d", views[0].BudgetBreakdown[0].Amount)
	}
}

// ── HandleRequest table-driven tests ─────────────────────────────────────────

func TestRefreshNewsletterRequiresApprovedCouncil(t *testing.T) {
	c := okCouncilRec()
	ddb := &mockDDB{
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			return &dynamodb.GetItemOutput{Item: marshalCouncil(c)}, nil
		},
	}
	h := makeHandler(ddb, &mockLambda{}, &mockSQS{})
	err := h.HandleRequest(context.Background(), ValidatorEvent{CouncilID: c.CouncilID, RefreshNewsletter: true})
	if err == nil || !strings.Contains(err.Error(), "APPROVED Conseil municipal") {
		t.Fatalf("expected approved-council guard, got %v", err)
	}
	if len(ddb.updateItemCalls) != 0 {
		t.Fatal("refresh changed the council before approval")
	}
}

func TestHandleRequest(t *testing.T) {
	tests := []struct {
		name         string
		councilID    string
		setupMocks   func() (*mockDDB, *mockLambda, *mockSQS)
		wantErr      bool
		errContains  string
		validateFunc func(t *testing.T, ddb *mockDDB, lambda *mockLambda, sqs *mockSQS)
	}{
		{
			name:      "Council already VALIDATING (errAlreadyClaimed)",
			councilID: "council-1",
			setupMocks: func() (*mockDDB, *mockLambda, *mockSQS) {
				ddb := &mockDDB{
					updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
						return nil, &ddbtypes.ConditionalCheckFailedException{Message: aws.String("conditional check failed")}
					},
				}
				return ddb, &mockLambda{}, &mockSQS{}
			},
			wantErr:     false,
			errContains: "",
			validateFunc: func(t *testing.T, ddb *mockDDB, lambda *mockLambda, sqs *mockSQS) {
				// Only claimValidating was called
				if len(ddb.updateItemCalls) != 1 {
					t.Errorf("expected 1 UpdateItem call (claim), got %d", len(ddb.updateItemCalls))
				}
			},
		},
		{
			name:      "Council already APPROVED (errAlreadyClaimed)",
			councilID: "council-1",
			setupMocks: func() (*mockDDB, *mockLambda, *mockSQS) {
				ddb := &mockDDB{
					updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
						return nil, &ddbtypes.ConditionalCheckFailedException{Message: aws.String("conditional check failed")}
					},
				}
				return ddb, &mockLambda{}, &mockSQS{}
			},
			wantErr: false,
			validateFunc: func(t *testing.T, ddb *mockDDB, lambda *mockLambda, sqs *mockSQS) {
				if len(ddb.updateItemCalls) != 1 {
					t.Errorf("expected 1 UpdateItem call, got %d", len(ddb.updateItemCalls))
				}
			},
		},
		{
			name:      "Council not found",
			councilID: "council-missing",
			setupMocks: func() (*mockDDB, *mockLambda, *mockSQS) {
				ddb := &mockDDB{
					updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
						return &dynamodb.UpdateItemOutput{}, nil
					},
					getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
						return &dynamodb.GetItemOutput{Item: nil}, nil
					},
				}
				return ddb, &mockLambda{}, &mockSQS{}
			},
			wantErr:     true,
			errContains: "not found",
			validateFunc: func(t *testing.T, ddb *mockDDB, lambda *mockLambda, sqs *mockSQS) {
				// claim should have succeeded, then fetch failed
				if len(ddb.updateItemCalls) < 1 {
					t.Error("expected claimValidating call")
				}
			},
		},
		{
			name:      "QUARANTINED via D2 (budget_type=AUCUN but budget_impact=100)",
			councilID: "council-1",
			setupMocks: func() (*mockDDB, *mockLambda, *mockSQS) {
				c := okCouncilRec()
				d := okDelibRec("d1")
				// D2 violation: AUCUN + nonzero budget
				d.BudgetType = "AUCUN"
				d.BudgetImpact = 100
				// Need impacts to not trigger D9
				d.AnalysisData.Impacts = ptrStr("Impact citoyen.")
				ddb := &mockDDB{
					updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
						return &dynamodb.UpdateItemOutput{}, nil
					},
					getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
						return &dynamodb.GetItemOutput{Item: marshalCouncil(c)}, nil
					},
					queryFn: func(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
						return &dynamodb.QueryOutput{
							Items:            []map[string]ddbtypes.AttributeValue{marshalDelib(d)},
							LastEvaluatedKey: nil,
						}, nil
					},
					scanFn: func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
						return &dynamodb.ScanOutput{Items: nil, Count: 0, LastEvaluatedKey: nil}, nil
					},
				}
				return ddb, &mockLambda{}, &mockSQS{}
			},
			wantErr: false,
			validateFunc: func(t *testing.T, ddb *mockDDB, lambda *mockLambda, sqs *mockSQS) {
				// by checking expression attribute values, not expression text.
				foundQuarantine := false
				for _, u := range ddb.updateItemCalls {
					if u.ExpressionAttributeValues != nil {
						if qv, ok := u.ExpressionAttributeValues[":q"].(*ddbtypes.AttributeValueMemberS); ok && qv.Value == "QUARANTINED" {
							foundQuarantine = true
							break
						}
					}
				}
				if !foundQuarantine {
					t.Errorf("expected a QUARANTINED update (looked for :q=QUARANTINED in %d calls)", len(ddb.updateItemCalls))
				}
				// Publisher should NOT be invoked for QUARANTINED
				if len(lambda.invokeCalls) != 0 {
					t.Errorf("expected 0 lambda Invoke calls for QUARANTINED, got %d", len(lambda.invokeCalls))
				}
			},
		},
		{
			name:      "handleApproved - Gemini error propagation (no real API key)",
			councilID: "council-1",
			setupMocks: func() (*mockDDB, *mockLambda, *mockSQS) {
				c := okCouncilRec()
				// Even 100% undocumented impacts must reach newsletter generation.
				c.TotalPdfs = 1
				c.ProcessedPdfs = 1
				// valid enums, budget > 0, etc.
				d := okDelibRec("d1")
				d.BudgetType = "DÉPENSE"
				d.BudgetImpact = 1000
				d.AnalysisData.Impacts = ptrStr("Néant")
				d.TopicTag = "Budget"
				d.ClimateImpact = "neutre"
				d.HasVote = true
				d.VotePour = ptrInt(30)
				d.VoteContre = ptrInt(0)
				d.VoteAbst = ptrInt(0)
				ddb := &mockDDB{
					updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
						return &dynamodb.UpdateItemOutput{}, nil
					},
					getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
						key := in.Key["council_id"].(*ddbtypes.AttributeValueMemberS).Value
						if key == "council-1" {
							return &dynamodb.GetItemOutput{Item: marshalCouncil(c)}, nil
						}
						return &dynamodb.GetItemOutput{Item: nil}, nil
					},
					queryFn: func(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
						return &dynamodb.QueryOutput{
							Items:            []map[string]ddbtypes.AttributeValue{marshalDelib(d)},
							LastEvaluatedKey: nil,
						}, nil
					},
					scanFn: func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
						return &dynamodb.ScanOutput{Items: nil, Count: 0, LastEvaluatedKey: nil}, nil
					},
				}
				return ddb, &mockLambda{}, &mockSQS{}
			},
			wantErr:     true,
			errContains: "generate newsletter params",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ddb, lambdaClient, sqsClient := tt.setupMocks()
			h := makeHandler(ddb, lambdaClient, sqsClient)
			// Empty Gemini deps to force Gemini error in APPROVED path
			h.geminiDeps = shared.GeminiDeps{APIKey: "", Model: "gemini-2.0-flash"}

			err := h.HandleRequest(context.Background(), ValidatorEvent{CouncilID: tt.councilID})

			if tt.wantErr {
				if err == nil {
					t.Errorf("expected error containing %q, got nil", tt.errContains)
				} else if tt.errContains != "" && !strings.Contains(err.Error(), tt.errContains) {
					t.Errorf("expected error containing %q, got %q", tt.errContains, err.Error())
				}
			} else {
				if err != nil {
					t.Errorf("expected no error, got %v", err)
				}
			}
			if tt.validateFunc != nil {
				tt.validateFunc(t, ddb, lambdaClient, sqsClient)
			}
		})
	}
}

// ── Integration-style test: HandleRequest durable QUARANTINED state ─────────

func TestHandleRequest_QuarantineIsDurable(t *testing.T) {
	c := okCouncilRec()
	c.TotalPdfs = 1
	c.ProcessedPdfs = 1
	c.QcAttempts = 1
	d := okDelibRec("d1")
	d.BudgetType = "AUCUN"
	d.BudgetImpact = 100 // triggers D2
	d.AnalysisData.Impacts = ptrStr("Impact citoyen.")

	ddb := &mockDDB{
		updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			return &dynamodb.UpdateItemOutput{}, nil
		},
		deleteItemFn: func(ctx context.Context, in *dynamodb.DeleteItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error) {
			return &dynamodb.DeleteItemOutput{}, nil
		},
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			return &dynamodb.GetItemOutput{Item: marshalCouncil(c)}, nil
		},
		queryFn: func(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			return &dynamodb.QueryOutput{
				Items:            []map[string]ddbtypes.AttributeValue{marshalDelib(d)},
				LastEvaluatedKey: nil,
			}, nil
		},
		scanFn: func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
			return &dynamodb.ScanOutput{Items: nil, Count: 0, LastEvaluatedKey: nil}, nil
		},
	}
	sqs := &mockSQS{
		sendMessageFn: func(ctx context.Context, in *sqs.SendMessageInput, opts ...func(*sqs.Options)) (*sqs.SendMessageOutput, error) {
			return &sqs.SendMessageOutput{}, nil
		},
	}
	lambda := &mockLambda{}

	h := makeHandler(ddb, lambda, sqs)
	err := h.HandleRequest(context.Background(), ValidatorEvent{CouncilID: "council-1"})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	// Verify quarantine was written
	quarantineFound := false
	for _, u := range ddb.updateItemCalls {
		if u.ExpressionAttributeValues != nil {
			if qv, ok := u.ExpressionAttributeValues[":q"].(*ddbtypes.AttributeValueMemberS); ok && qv.Value == "QUARANTINED" {
				quarantineFound = true
				break
			}
		}
	}
	if !quarantineFound {
		t.Error("expected QUARANTINED update")
	}

	if len(ddb.deleteItemCalls) != 0 || len(sqs.sendMessageCalls) != 0 || len(lambda.invokeCalls) != 0 || len(ddb.updateItemCalls) != 2 {
		t.Fatal("quarantine must preserve all records and stop downstream work")
	}

}

// ── handleApproved tests (isolated, testing non-Gemini branches) ─────────────

func TestHandleApproved_GeminiError(t *testing.T) {
	// handleApproved will fail because Gemini has no credentials
	c := okCouncilRec()
	delibs := []shared.DeliberationView{
		{
			ID: "d1", Title: "Test", Summary: "Summary", TopicTag: "Budget",
			BudgetType: "DÉPENSE", BudgetImpact: 1000, ClimateImpact: "neutre",
			HasVote: true, VotePour: ptrInt(35), VoteContre: ptrInt(0), VoteAbstention: ptrInt(0),
			AnalysisData: shared.QcAnalysisData{
				Contexte: ptrStr("ctx"), Decision: ptrStr("dec"), Impacts: ptrStr("Néant"),
			},
		},
	}
	verdict := okVerdictApproved()

	ddb := &mockDDB{
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			// fetchNextMeeting call
			return &dynamodb.GetItemOutput{Item: nil}, nil
		},
		scanFn: func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
			// fetchGlobalStats calls
			return &dynamodb.ScanOutput{Count: 0, LastEvaluatedKey: nil}, nil
		},
	}
	client := &mockLambda{}
	h := makeHandler(ddb, client, &mockSQS{})
	c.ExpectedPDFIDs = []string{"a.pdf"}
	c.TotalPdfs, c.ProcessedPdfs = 1, 1
	a := &shared.SiteApproval{Status: "APPROVED", Manifest: c.ExpectedPDFIDs, Files: map[string]string{"a.pdf": strings.Repeat("a", 64)}, Seen: 1, Complete: true}
	if err := h.approveSite(t.Context(), &c, a); err != nil {
		t.Fatal(err)
	}
	h.geminiDeps = shared.GeminiDeps{APIKey: "", Model: "gemini-2.0-flash"}

	err := h.handleApproved(context.Background(), &c, delibs, verdict)
	if len(client.invokeCalls) != 1 || *client.invokeCalls[0].FunctionName != "publisher-fn" || len(ddb.updateItemCalls) != 1 || !strings.Contains(*ddb.updateItemCalls[0].UpdateExpression, "site_publish_pending") {
		t.Fatal("newsletter failure affected the site dispatch")
	}
	if err == nil {
		t.Fatal("expected error from Gemini call, got nil")
	}
	if !strings.Contains(err.Error(), "generate newsletter params") {
		t.Errorf("expected 'generate newsletter params' in error, got %q", err.Error())
	}
}

// ── handleApproved: category not "Conseil municipal" — skips notifier ───────
// Note: This test exercises the code path AFTER GenerateNewsletterParams.
// Since we cannot mock Gemini without modifying handler.go, we test that
// the code correctly branches on category. The Gemini error catches us
// before we can reach the DDB update, but a full integration test would
// validate the complete path.

// ── Edge cases and regression tests ──────────────────────────────────────────

func TestToColdDelibs_BasicMapping(t *testing.T) {
	dv := shared.DeliberationView{
		Title:          "Test délib",
		TopicTag:       "Budget",
		BudgetImpact:   5000,
		BudgetType:     "DÉPENSE",
		HasVote:        true,
		VotePour:       ptrInt(30),
		VoteContre:     ptrInt(5),
		VoteAbstention: ptrInt(2),
		ClimateImpact:  "neutre",
		IsSubstantial:  false,
		Summary:        "Résumé.",
		AnalysisData:   shared.QcAnalysisData{Impacts: ptrStr("Impact fort.")},
	}
	cold := toColdDelibs([]shared.DeliberationView{dv})
	if len(cold) != 1 {
		t.Fatalf("expected 1, got %d", len(cold))
	}
	c := cold[0]
	if c.Title != "Test délib" {
		t.Errorf("title mismatch: %q", c.Title)
	}
	if c.BudgetImpact != 5000 {
		t.Errorf("budget mismatch: %d", c.BudgetImpact)
	}
	if !c.IsSubstantial {
		t.Error("expected IsSubstantial=true (BudgetImpact >= 5000)")
	}
	if c.HasDisagreement || c.Contre == nil || *c.Contre != 5 {
		t.Error("recorded opposition must be preserved separately from a documented disagreement")
	}
	if c.Impacts != "Impact fort." {
		t.Errorf("impacts mismatch: %q", c.Impacts)
	}
}

func TestToColdDelibs_NoVoteNoDisagreement(t *testing.T) {
	dv := shared.DeliberationView{
		Title:         "Simple",
		TopicTag:      "Culture",
		Summary:       "x",
		BudgetImpact:  100,
		BudgetType:    "DÉPENSE",
		ClimateImpact: "neutre",
		HasVote:       false,
		IsSubstantial: false,
	}
	cold := toColdDelibs([]shared.DeliberationView{dv})
	if cold[0].HasDisagreement {
		t.Error("expected no disagreement when Contre=0 and Abstention=0 (both nil)")
	}
	if cold[0].IsSubstantial {
		t.Error("expected IsSubstantial=false for BudgetImpact=100")
	}
}

func TestToColdDelibs_AbstentionOnly_NoDisagreement(t *testing.T) {
	dv := shared.DeliberationView{
		Title:          "Abst only",
		TopicTag:       "Social",
		Summary:        "x",
		BudgetImpact:   0,
		BudgetType:     "AUCUN",
		ClimateImpact:  "neutre",
		HasVote:        true,
		VotePour:       ptrInt(10),
		VoteContre:     nil,
		VoteAbstention: ptrInt(3),
	}
	cold := toColdDelibs([]shared.DeliberationView{dv})
	if cold[0].HasDisagreement || cold[0].Abstention == nil || *cold[0].Abstention != 3 {
		t.Error("abstentions must be preserved without inferring a documented disagreement")
	}
}

// ── claimValidating with DynamoDB error propagation ─────────────────────────

func TestClaimValidating_NonCCFError(t *testing.T) {
	ddb := &mockDDB{
		updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			return nil, fmt.Errorf("provisioned throughput exceeded")
		},
	}
	h := makeHandler(ddb, nil, nil)
	err := h.claimValidating(context.Background(), "council-1")
	if err == nil {
		t.Fatal("expected error")
	}
	if errors.Is(err, errAlreadyClaimed) {
		t.Error("provisioned error should not be errAlreadyClaimed")
	}
}

// ── handleQuarantine with non-CCF DDB error ─────────────────────────────────

func TestHandleQuarantine_DDBError_NotCCF(t *testing.T) {
	ddb := &mockDDB{
		updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			return nil, fmt.Errorf("internal error")
		},
	}
	h := makeHandler(ddb, nil, nil)
	err := h.handleQuarantine(context.Background(), "council-1", okVerdictQuarantined())
	if err == nil {
		t.Fatal("expected error for non-CCF failure")
	}
}

// ── fetchDeliberations with pagination ───────────────────────────────────────

func TestFetchDeliberations_Paginated(t *testing.T) {
	d1 := okDelibRec("d1")
	d2 := okDelibRec("d2")
	d3 := okDelibRec("d3")
	callCount := 0
	ddb := &mockDDB{
		queryFn: func(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			callCount++
			if callCount == 1 {
				return &dynamodb.QueryOutput{
					Items:            []map[string]ddbtypes.AttributeValue{marshalDelib(d1)},
					LastEvaluatedKey: map[string]ddbtypes.AttributeValue{"id": &ddbtypes.AttributeValueMemberS{Value: "d1"}},
				}, nil
			}
			return &dynamodb.QueryOutput{
				Items:            []map[string]ddbtypes.AttributeValue{marshalDelib(d2), marshalDelib(d3)},
				LastEvaluatedKey: nil,
			}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	got, err := h.fetchDeliberations(context.Background(), "council-1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("expected 3 deliberations, got %d", len(got))
	}
	if callCount != 2 {
		t.Errorf("expected 2 query calls (pagination), got %d", callCount)
	}
}

// ── computeBaseline with paginated scan ──────────────────────────────────────

func TestComputeBaseline_Paginated(t *testing.T) {
	callCount := 0
	ddb := &mockDDB{
		scanFn: func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
			callCount++
			if callCount == 1 {
				return &dynamodb.ScanOutput{
					Items: []map[string]ddbtypes.AttributeValue{
						{"qc_neant_rate": &ddbtypes.AttributeValueMemberN{Value: "0.1"}, "qc_budget_total": &ddbtypes.AttributeValueMemberN{Value: "10000"}},
					},
					LastEvaluatedKey: map[string]ddbtypes.AttributeValue{"council_id": &ddbtypes.AttributeValueMemberS{Value: "c1"}},
				}, nil
			}
			return &dynamodb.ScanOutput{
				Items: []map[string]ddbtypes.AttributeValue{
					{"qc_neant_rate": &ddbtypes.AttributeValueMemberN{Value: "0.3"}, "qc_budget_total": &ddbtypes.AttributeValueMemberN{Value: "30000"}},
				},
				LastEvaluatedKey: nil,
			}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	base, err := h.computeBaseline(context.Background())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if base.SampleSize != 2 {
		t.Errorf("expected SampleSize=2, got %d", base.SampleSize)
	}
}

// ── fetchDeliberations with invalid DynamoDB item structure ──────────────────

func TestFetchDeliberations_EmptyItems_Success(t *testing.T) {
	ddb := &mockDDB{
		queryFn: func(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			return &dynamodb.QueryOutput{Items: []map[string]ddbtypes.AttributeValue{}, LastEvaluatedKey: nil}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	got, err := h.fetchDeliberations(context.Background(), "council-1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected 0 deliberations, got %d", len(got))
	}
}

// ── fetchCouncil with valid record verifying all fields ──────────────────────

func TestFetchCouncil_AllFieldsParsed(t *testing.T) {
	c := okCouncilRec()
	c.QcAttempts = 2
	c.QcStatus = "PENDING"
	c.Category = "Conseil municipal"
	c.TotalPdfs = 5
	c.ProcessedPdfs = 3
	ddb := &mockDDB{
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			return &dynamodb.GetItemOutput{Item: marshalCouncil(c)}, nil
		},
	}
	h := makeHandler(ddb, nil, nil)
	got, err := h.fetchCouncil(context.Background(), "council-1")
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got.QcAttempts != 2 {
		t.Errorf("expected QcAttempts=2, got %d", got.QcAttempts)
	}
	if got.QcStatus != "PENDING" {
		t.Errorf("expected QcStatus=PENDING, got %q", got.QcStatus)
	}
	if got.TotalPdfs != 5 {
		t.Errorf("expected TotalPdfs=5, got %d", got.TotalPdfs)
	}
	if got.ProcessedPdfs != 3 {
		t.Errorf("expected ProcessedPdfs=3, got %d", got.ProcessedPdfs)
	}
}

// ── invokeNotifier with full payload verification ────────────────────────────

func TestInvokeNotifier_PayloadContainsParams(t *testing.T) {
	lambda := &mockLambda{}
	h := makeHandler(nil, lambda, nil)
	h.notifierFnName = "notifier-prod"
	params := &shared.NewsletterParams{
		EmailSubject:  "Test Subject",
		CouncilTitle:  "Test Council",
		TotalDelibs:   5,
		TotalCouncils: 10,
	}
	h.invokeNotifier(context.Background(), "council-42", params)

	if len(lambda.invokeCalls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(lambda.invokeCalls))
	}
	call := lambda.invokeCalls[0]
	var payload map[string]interface{}
	if err := json.Unmarshal(call.Payload, &payload); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if payload["council_id"] != "council-42" {
		t.Errorf("council_id mismatch: %v", payload["council_id"])
	}
	np, ok := payload["newsletter_params"].(map[string]interface{})
	if !ok {
		t.Fatal("newsletter_params missing or wrong type")
	}
	if np["email_subject"] != "Test Subject" {
		t.Errorf("email_subject mismatch: %v", np["email_subject"])
	}
}

// ── HandleRequest: computeBaseline failure is non-fatal ──────────────────────

func TestHandleRequest_ComputeBaselineFails_StillQuarantines(t *testing.T) {
	c := okCouncilRec()
	d := okDelibRec("d1")
	d.BudgetType = "AUCUN"
	d.BudgetImpact = 100
	d.AnalysisData.Impacts = ptrStr("Impact.")
	ddb := &mockDDB{
		updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			return &dynamodb.UpdateItemOutput{}, nil
		},
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			return &dynamodb.GetItemOutput{Item: marshalCouncil(c)}, nil
		},
		queryFn: func(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			return &dynamodb.QueryOutput{
				Items:            []map[string]ddbtypes.AttributeValue{marshalDelib(d)},
				LastEvaluatedKey: nil,
			}, nil
		},
		scanFn: func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
			return nil, fmt.Errorf("scan unavailable")
		},
	}
	h := makeHandler(ddb, &mockLambda{}, &mockSQS{})
	// Disable heal so we only test quarantine

	err := h.HandleRequest(context.Background(), ValidatorEvent{CouncilID: "council-1"})
	if err != nil {
		t.Fatalf("expected no error (baseline failure is non-fatal), got %v", err)
	}
	// Should still quarantine via D2
	quarantineFound := false
	for _, u := range ddb.updateItemCalls {
		if u.ExpressionAttributeValues != nil {
			if qv, ok := u.ExpressionAttributeValues[":q"].(*ddbtypes.AttributeValueMemberS); ok && qv.Value == "QUARANTINED" {
				quarantineFound = true
				break
			}
		}
	}
	if !quarantineFound {
		t.Error("expected QUARANTINED even with baseline failure")
	}
}

// ── HandleRequest: empty deliberation list ──────────────────────────────────

func TestHandleRequest_EmptyDeliberations(t *testing.T) {
	c := okCouncilRec()
	c.ProcessedPdfs = 3 // S1 should trigger (processed > 0 but no delibs)
	ddb := &mockDDB{
		updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			return &dynamodb.UpdateItemOutput{}, nil
		},
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			return &dynamodb.GetItemOutput{Item: marshalCouncil(c)}, nil
		},
		queryFn: func(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			return &dynamodb.QueryOutput{Items: nil, LastEvaluatedKey: nil}, nil
		},
		scanFn: func(ctx context.Context, in *dynamodb.ScanInput, opts ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
			return &dynamodb.ScanOutput{Items: nil, Count: 0, LastEvaluatedKey: nil}, nil
		},
	}
	h := makeHandler(ddb, &mockLambda{}, &mockSQS{})

	err := h.HandleRequest(context.Background(), ValidatorEvent{CouncilID: "council-1"})
	if err != nil {
		// S1 fires HIGH → QUARANTINED (no Gemini needed)
		t.Fatalf("expected no error for S1 quarantine, got %v", err)
	}
	quarantineFound := false
	for _, u := range ddb.updateItemCalls {
		if u.ExpressionAttributeValues != nil {
			if qv, ok := u.ExpressionAttributeValues[":q"].(*ddbtypes.AttributeValueMemberS); ok && qv.Value == "QUARANTINED" {
				quarantineFound = true
				break
			}
		}
	}
	if !quarantineFound {
		t.Error("expected QUARANTINED for empty deliberations (S1)")
	}
}

// ── HandleRequest: claimValidating error (non-CCF) propagates ───────────────

func TestHandleRequest_ClaimFails_PropagatesError(t *testing.T) {
	ddb := &mockDDB{
		updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			return nil, fmt.Errorf("dynamodb internal failure")
		},
	}
	h := makeHandler(ddb, &mockLambda{}, &mockSQS{})
	err := h.HandleRequest(context.Background(), ValidatorEvent{CouncilID: "council-1"})
	if err == nil {
		t.Fatal("expected error for claim failure")
	}
	if !strings.Contains(err.Error(), "claim validating") {
		t.Errorf("error should mention 'claim validating', got %q", err.Error())
	}
}

// ── HandleRequest: fetchDeliberations error propagates ──────────────────────

func TestHandleRequest_FetchDeliberationsFails(t *testing.T) {
	c := okCouncilRec()
	ddb := &mockDDB{
		updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			return &dynamodb.UpdateItemOutput{}, nil
		},
		getItemFn: func(ctx context.Context, in *dynamodb.GetItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			return &dynamodb.GetItemOutput{Item: marshalCouncil(c)}, nil
		},
		queryFn: func(ctx context.Context, in *dynamodb.QueryInput, opts ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			return nil, fmt.Errorf("query failed")
		},
	}
	h := makeHandler(ddb, &mockLambda{}, &mockSQS{})
	err := h.HandleRequest(context.Background(), ValidatorEvent{CouncilID: "council-1"})
	if err == nil {
		t.Fatal("expected error for fetchDeliberations failure")
	}
	if !strings.Contains(err.Error(), "fetch deliberations") {
		t.Errorf("error should mention fetch, got %q", err.Error())
	}
}

func TestApprovedDispatchResumesAfterInvokeFailure(t *testing.T) {
	c := okCouncilRec()
	c.QcStatus = "APPROVED"
	c.DispatchPending = true
	c.NewsletterParamsJSON = `{"email_subject":"Sujet stocké","fact_check_version":1}`
	ddb := &mockDDB{updateItemFn: func(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
		if strings.Contains(aws.ToString(in.UpdateExpression), "ADD qc_attempts") {
			return nil, &ddbtypes.ConditionalCheckFailedException{Item: marshalCouncil(c)}
		}
		if aws.ToString(in.UpdateExpression) != "REMOVE qc_dispatch_pending" {
			t.Fatalf("unexpected update: %s", aws.ToString(in.UpdateExpression))
		}
		c.DispatchPending = false
		return &dynamodb.UpdateItemOutput{}, nil
	}}
	client := &mockLambda{invokeFn: func(context.Context, *awslambda.InvokeInput, ...func(*awslambda.Options)) (*awslambda.InvokeOutput, error) {
		return nil, errors.New("publisher unavailable")
	}}
	h := makeHandler(ddb, client, nil)
	ev := ValidatorEvent{CouncilID: c.CouncilID}
	if err := h.HandleRequest(context.Background(), ev); err == nil || !c.DispatchPending {
		t.Fatal("failed handoff must remain pending")
	}
	if len(client.invokeCalls) != 2 {
		t.Fatal("publisher failure must not suppress the notifier attempt")
	}
	client.invokeFn = nil
	if err := h.HandleRequest(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	if c.DispatchPending || len(client.invokeCalls) != 4 {
		t.Fatal("retry should dispatch and clear the pending marker")
	}
	if err := h.HandleRequest(context.Background(), ev); err != nil || len(client.invokeCalls) != 4 {
		t.Fatal("completed handoff replayed", err)
	}
}

func TestApprovedRecoveryAfterAsyncAcceptance(t *testing.T) {
	c := okCouncilRec()
	c.QcStatus = "APPROVED"
	c.PublishPending = true
	c.DraftPending = true
	db := &mockDDB{updateItemFn: func(context.Context, *dynamodb.UpdateItemInput, ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
		return nil, &ddbtypes.ConditionalCheckFailedException{Item: marshalCouncil(c)}
	}}
	client := &mockLambda{}
	h := makeHandler(db, client, nil)
	resume := func() {
		t.Helper()
		client.invokeCalls = nil
		if err := h.HandleRequest(context.Background(), ValidatorEvent{CouncilID: c.CouncilID}); err != nil {
			t.Fatal(err)
		}
	}
	resume()
	if len(client.invokeCalls) != 2 || *client.invokeCalls[0].FunctionName != "publisher-fn" || *client.invokeCalls[1].FunctionName != "notifier-fn" || !strings.Contains(string(client.invokeCalls[1].Payload), `"draft_only":true`) {
		t.Fatal("expected publication and draft-only recovery")
	}
	c.CampaignID = 42
	resume()
	if len(client.invokeCalls) != 1 || *client.invokeCalls[0].FunctionName != "publisher-fn" {
		t.Fatal("existing campaign dispatched again")
	}
	c.PublishPending = false
	resume()
	if len(client.invokeCalls) != 0 {
		t.Fatal("completed work replayed")
	}
}

func TestPrivateReviewCannotStartQCOrNewsletter(t *testing.T) {
	for _, refresh := range []bool{false, true} {
		h := ValidatorHandler{}
		if err := h.HandleRequest(t.Context(), ValidatorEvent{CouncilID: "metadata#pdf#private", RefreshNewsletter: refresh}); err != nil {
			t.Fatal(err)
		}
	}
}

// Synthetic stored row with the same flattened vote and nested proof as the Worker.
func reviewedRow(t *testing.T, id string, changes ...shared.BudgetChange) map[string]ddbtypes.AttributeValue {
	t.Helper()
	d := okDelibRec(id)
	d.CouncilID = "council-1"
	d.PDFURL = "https://example.com/" + id
	if len(changes) > 0 {
		d.BudgetChanges, d.BudgetType, d.BudgetImpact, d.BudgetNote = changes, "AUCUN", 0, ""
	}
	d.SourceFacts = &shared.SourceFacts{Version: shared.SourceFactsVersion, ProofStatus: shared.ProofModelReviewed, PDFSHA256: strings.Repeat("a", 64), Facts: []shared.SourceFact{{ID: "f", Kind: "DECISION", Label: "Projet approuvé"}}}
	var r shared.PDFResult
	if err := attributevalue.UnmarshalMap(marshalDelib(d), &r); err != nil {
		t.Fatal(err)
	}
	r.CriticalFacts = d.SourceFacts.Facts
	r.Vote.HasVote, r.Vote.Pour, r.Vote.Contre, r.Vote.Abstention = d.HasVote, d.VotePour, d.VoteContre, d.VoteAbst
	payload, err := r.FactCheckPayload()
	if err != nil {
		t.Fatal(err)
	}
	d.SourceFacts.ReviewedPayloadSHA256 = fmt.Sprintf("%x", sha256.Sum256(payload))
	return marshalDelib(d)
}

func TestSiteProgressAndIsolation(t *testing.T) {
	c := okCouncilRec()
	c.QcStatus = ""
	c.ExpectedPDFIDs = []string{"a.pdf", "b.pdf", "c.pdf"}
	rows := []map[string]ddbtypes.AttributeValue{reviewedRow(t, "a.pdf"), reviewedRow(t, "b.pdf")}
	db := &mockDDB{
		getItemFn: func(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			item, err := attributevalue.MarshalMap(c)
			if c.ProcessedPdfs < 3 {
				item["pdf_review_held"] = &ddbtypes.AttributeValueMemberBOOL{Value: true}
			}
			return &dynamodb.GetItemOutput{Item: item}, err
		},
		queryFn: func(context.Context, *dynamodb.QueryInput, ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			return &dynamodb.QueryOutput{Items: rows}, nil
		},
	}
	calls := &mockLambda{}
	h := makeHandler(db, calls, nil)
	check := func(expected int, complete bool) {
		t.Helper()
		c.ProcessedPdfs = len(rows)
		if err := h.HandleRequest(t.Context(), ValidatorEvent{CouncilID: c.CouncilID, SiteOnly: true}); err != nil {
			t.Fatal(err)
		}
		last := db.updateItemCalls[len(db.updateItemCalls)-1]
		var a shared.SiteApproval
		if e := attributevalue.Unmarshal(last.ExpressionAttributeValues[":site"], &a); e != nil {
			t.Fatal(e)
		}
		if !a.Matches(c.ExpectedPDFIDs, c.TotalPdfs) || len(a.Files) != expected || a.Complete != complete || strings.Contains(*last.UpdateExpression, "qc_status") {
			t.Fatalf("invalid approval %+v", a)
		}
		c.Site = &a
	}
	check(2, false)
	// Simulate post-acceptance failure. Retry only the upload of this approval.
	c.SitePending = true
	check(2, false)
	if len(db.updateItemCalls) != 1 || len(calls.invokeCalls) != 2 {
		t.Fatal("unexpected repeat approval")
	}
	c.SitePending = false
	bad := reviewedRow(t, "c.pdf")
	bad["summary"] = &ddbtypes.AttributeValueMemberS{Value: "modifié après vérification"}
	rows = append(rows, bad)
	check(2, false)
	if _, ok := c.Site.Files["c.pdf"]; ok {
		t.Fatal("unreviewed mutation approved")
	}
	// Even a matching fingerprint and a favorable review cannot turn
	// an authorization into an unsupported rise (December regression).
	rows[2] = reviewedRow(t, "c.pdf", shared.BudgetChange{Scope: "AP", Direction: "HAUSSE", Label: "Projet", Amount: 4188833, Period: "2027"})
	var unsupported deliberationRec
	if err := attributevalue.UnmarshalMap(rows[2], &unsupported); err != nil || reviewedFingerprint(rows[2], unsupported) == "" {
		t.Fatal("fixture must pass the fingerprint check")
	}
	check(2, false)
	if _, ok := c.Site.Files["c.pdf"]; ok {
		t.Fatal("unsupported increase approved")
	}
	rows[2] = reviewedRow(t, "c.pdf")
	check(3, true)
	for _, call := range calls.invokeCalls {
		if *call.FunctionName != "publisher-fn" {
			t.Fatal("editorial invocation from site path")
		}
	}
	c.ExpectedPDFIDs[2] = "changed.pdf"
	if h.HandleRequest(t.Context(), ValidatorEvent{CouncilID: c.CouncilID, SiteOnly: true}) == nil {
		t.Fatal("manifest switched")
	}
}

// Both newsletter stages return synthetic responses without network access.
type contradictoryNewsletter struct{}

func (contradictoryNewsletter) RoundTrip(req *http.Request) (*http.Response, error) {
	text := `{"adopted":[{"source_id":"a.pdf","tag":"Budget","title":"Projet","context":"La ville approuve le projet. Le vote compte deux voix contre.","budget":"1000"}],"tensions":[],"briefs":[]}`
	if strings.Contains(req.URL.Path, shared.GeminiFlashModel) {
		text = `{"supported":false,"issues":[{"kind":"CONTRADICTION","location":"adopted[0].context","claim":"Deux voix contre","reason":"Le vote est unanime."}]}`
	}
	body := fmt.Sprintf(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":%q}]}}]}`, text)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func TestNewsletterFactCheckQuarantinePreservesCompleteSite(t *testing.T) {
	c := okCouncilRec()
	c.TotalPdfs, c.ProcessedPdfs = 1, 1
	c.ExpectedPDFIDs = []string{"a.pdf"}
	row := reviewedRow(t, "a.pdf")
	db := &mockDDB{
		getItemFn: func(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			return &dynamodb.GetItemOutput{Item: marshalCouncil(c)}, nil
		},
		queryFn: func(context.Context, *dynamodb.QueryInput, ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			return &dynamodb.QueryOutput{Items: []map[string]ddbtypes.AttributeValue{row}}, nil
		},
		scanFn: func(context.Context, *dynamodb.ScanInput, ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
			return &dynamodb.ScanOutput{}, nil
		},
	}
	calls := &mockLambda{}
	h := makeHandler(db, calls, nil)
	h.geminiDeps = shared.GeminiDeps{APIKey: "offline-fixture", Model: shared.PDFExtractionModel, FactCheckModel: shared.GeminiFlashModel, HTTPClient: &http.Client{Transport: contradictoryNewsletter{}}}
	if err := h.HandleRequest(t.Context(), ValidatorEvent{CouncilID: c.CouncilID}); err != nil {
		t.Fatal(err)
	}
	if len(db.updateItemCalls) != 3 {
		t.Fatalf("expected claim, site approval and quarantine, got %d writes", len(db.updateItemCalls))
	}
	site, q := db.updateItemCalls[1], db.updateItemCalls[2]
	var a shared.SiteApproval
	if err := attributevalue.Unmarshal(site.ExpressionAttributeValues[":site"], &a); err != nil {
		t.Fatal(err)
	}
	if !a.Complete || !a.Matches(c.ExpectedPDFIDs, c.TotalPdfs) || a.Files["a.pdf"] != shared.SiteFingerprint(row) || !strings.Contains(*site.UpdateExpression, "site_publish_pending") {
		t.Fatal("complete documentary approval missing")
	}
	c.QcStatus = q.ExpressionAttributeValues[":q"].(*ddbtypes.AttributeValueMemberS).Value
	if c.QcStatus != "QUARANTINED" || !strings.Contains(*q.UpdateExpression, "qc_status = :q") ||
		!strings.Contains(q.ExpressionAttributeValues[":v"].(*ddbtypes.AttributeValueMemberS).Value, "N1_NEWSLETTER_CONTRADICTION") ||
		strings.Contains(*q.UpdateExpression, "site_") || strings.Contains(*q.UpdateExpression, "newsletter_") {
		t.Fatal("newsletter contradiction must quarantine only the editorial path")
	}
	if len(calls.invokeCalls) != 1 || *calls.invokeCalls[0].FunctionName != "publisher-fn" {
		t.Fatal("only the Publisher may be invoked")
	}

	// If the first upload was interrupted, recovery after quarantine still
	// uses the exact approval and must never dispatch the rejected newsletter.
	c.Site, c.SitePending = &a, true
	if err := h.HandleRequest(t.Context(), ValidatorEvent{CouncilID: c.CouncilID, SiteOnly: true}); err != nil {
		t.Fatal(err)
	}
	if len(db.updateItemCalls) != 3 || len(calls.invokeCalls) != 2 || *calls.invokeCalls[1].FunctionName != "publisher-fn" {
		t.Fatal("quarantine prevented independent site recovery")
	}
}

func TestCorrectedSentSessionPublishesOnly(t *testing.T) {
	c := okCouncilRec()
	c.SentAt = "2026-12-20T15:37:00Z"
	c.CampaignID = 59
	db, client := &mockDDB{}, &mockLambda{}
	h := makeHandler(db, client, nil)
	if err := h.handleApproved(t.Context(), &c, nil, shared.Verdict{Status: "APPROVED"}); err != nil {
		t.Fatal(err)
	}
	u := db.updateItemCalls[0]
	if !strings.Contains(*u.ConditionExpression, "newsletter_sent_at = :sent") || strings.Contains(*u.UpdateExpression, "newsletter_") || u.ExpressionAttributeValues[":draft"].(*ddbtypes.AttributeValueMemberBOOL).Value {
		t.Fatal("sent newsletter mutated or rearmed")
	}
	if len(client.invokeCalls) != 1 || *client.invokeCalls[0].FunctionName != "publisher-fn" {
		t.Fatal("expected only site publication")
	}
	c.CampaignID = 0
	if err := h.dispatchApproved(t.Context(), &c, nil); err != nil || len(client.invokeCalls) != 2 || *client.invokeCalls[1].FunctionName != "publisher-fn" {
		t.Fatal("missing campaign ID must not rearm dispatch")
	}
}

type simulatedLetter struct {
	calls, counts int
	draft         string
	t             *testing.T
}

func (l *simulatedLetter) RoundTrip(req *http.Request) (*http.Response, error) {
	respond := func(body string) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	if !strings.Contains(req.URL.Path, shared.GeminiFlashModel) {
		return nil, errors.New("wrong newsletter model")
	}
	if strings.HasSuffix(req.URL.Path, ":countTokens") {
		l.counts++
		return respond(`{"totalTokens":10000}`)
	}
	l.calls++
	b, _ := io.ReadAll(req.Body)
	l.t.Logf("simulation newsletter request %d: %d bytes", l.calls, len(b))
	text := l.draft
	if l.calls == 2 {
		if !strings.Contains(string(b), "TEXTE PUBLIC") || strings.Contains(string(b), "Abandon du projet") {
			return nil, errors.New("stale newsletter")
		}
		text = `{"supported":true,"issues":[]}`
	}
	return respond(fmt.Sprintf(`{"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":%q}]}}]}`, text))
}

func TestOfflineCanonicalPipeline(t *testing.T) {
	dir := os.Getenv("WDC_SIMULATION_DIR")
	if dir == "" {
		t.Skip("started by Worker simulation")
	}
	t.Setenv("API_COUNCIL_MICRO_USD", "488640")
	t.Setenv("DOCUMENT_API_COUNCIL", "offline")
	c := okCouncilRec()
	c.CouncilID = "offline"
	paths, _ := filepath.Glob(filepath.Join(dir, "*.sim"))
	single := len(paths) == 0
	if single {
		paths = []string{filepath.Join(dir, "row")}
	}
	var items []map[string]ddbtypes.AttributeValue
	c.ApprovedPDF = map[string]string{}
	var draft shared.NewsletterParams
	for _, path := range paths {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		row, e := attributevalue.UnmarshalMapJSON(b)
		if e != nil {
			t.Fatal(e)
		}
		var d deliberationRec
		if e = attributevalue.UnmarshalMap(row, &d); e != nil {
			t.Fatal(e)
		}
		c.ApprovedPDF[d.PDFURL] = d.SourceFacts.PDFSHA256
		c.ExpectedPDFIDs = append(c.ExpectedPDFIDs, d.ID)
		items = append(items, row)
		if d.VoteContre != nil && *d.VoteContre > 0 {
			draft.Tensions = append(draft.Tensions, shared.TensionItem{SourceID: d.ID, Title: d.Title, Context: d.Summary})
		} else if single || d.SourceFacts.HasKind("CIVIC_SCOPE") {
			draft.Adopted = append(draft.Adopted, shared.AdoptedItem{SourceID: d.ID, Title: d.Title, Tag: d.TopicTag, Context: "Le conseil approuve le projet."})
		} else {
			draft.Briefs = append(draft.Briefs, shared.BriefItem{SourceID: d.ID, Tag: d.TopicTag})
		}
	}
	c.TotalPdfs, c.ProcessedPdfs = len(items), len(items)
	body, e := json.Marshal(draft)
	if e != nil {
		t.Fatal(e)
	}
	cache := map[string]map[string]ddbtypes.AttributeValue{}
	charged := 0
	interrupted := errors.New("interrupted before approval")
	stop := true
	db := &mockDDB{
		getItemFn: func(_ context.Context, in *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
			id := in.Key["council_id"].(*ddbtypes.AttributeValueMemberS).Value
			if id == c.CouncilID {
				return &dynamodb.GetItemOutput{Item: marshalCouncil(c)}, nil
			}
			return &dynamodb.GetItemOutput{Item: cache[id]}, nil
		},
		updateItemFn: func(_ context.Context, u *dynamodb.UpdateItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
			v := u.ExpressionAttributeValues
			if v[":raw"] != nil {
				id := u.Key["council_id"].(*ddbtypes.AttributeValueMemberS).Value
				cache[id] = map[string]ddbtypes.AttributeValue{"draft_json": v[":raw"], "draft_sha256": v[":digest"], "pdf_expires_at": v[":ttl"]}
			}
			if cost, ok := v[":cost"].(*ddbtypes.AttributeValueMemberN); ok {
				var n int
				fmt.Sscan(cost.Value, &n)
				charged += n
			}
			if stop && v[":proof"] != nil {
				return nil, interrupted
			}
			return &dynamodb.UpdateItemOutput{}, nil
		},
		queryFn: func(context.Context, *dynamodb.QueryInput, ...func(*dynamodb.Options)) (*dynamodb.QueryOutput, error) {
			return &dynamodb.QueryOutput{Items: items}, nil
		},
		scanFn: func(context.Context, *dynamodb.ScanInput, ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
			return &dynamodb.ScanOutput{}, nil
		},
	}
	h := makeHandler(db, &mockLambda{}, nil)
	l := &simulatedLetter{t: t, draft: string(body)}
	h.geminiDeps = shared.GeminiDeps{APIKey: "offline", Model: shared.GeminiFlashModel, FactCheckModel: shared.GeminiFlashModel, HTTPClient: &http.Client{Transport: l}}
	if err := h.HandleRequest(t.Context(), ValidatorEvent{CouncilID: c.CouncilID}); !errors.Is(err, interrupted) {
		t.Fatalf("expected interruption, got %v, calls %d", err, l.calls)
	}
	stop = false
	db.updateItemCalls = nil
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	if err := h.HandleRequest(t.Context(), ValidatorEvent{CouncilID: c.CouncilID}); err != nil {
		t.Fatal(err)
	}
	var proof, params string
	for _, u := range db.updateItemCalls {
		v := u.ExpressionAttributeValues
		if v[":site"] != nil {
			if e := attributevalue.Unmarshal(v[":site"], &c.Site); e != nil {
				t.Fatal(e)
			}
		}
		if v[":proof"] != nil {
			if !v[":checks"].(*ddbtypes.AttributeValueMemberBOOL).Value {
				t.Fatal("newsletter checks did not pass")
			}
			proof = v[":proof"].(*ddbtypes.AttributeValueMemberS).Value
			params = v[":p"].(*ddbtypes.AttributeValueMemberS).Value
			c.QcStatus = v[":a"].(*ddbtypes.AttributeValueMemberS).Value
		}
		if v[":v"] != nil {
			t.Log(v[":v"])
		}
	}
	if c.Site == nil || !c.Site.Complete || c.QcStatus != "APPROVED" || l.calls != 2 || proof == "" || proof != shared.NewsletterProof(c.CouncilID, c.Date, c.Site, params) || l.counts != 2 || charged != 488640 || len(cache) != 2 || (single && !strings.Contains(params, "Approbation du projet")) {
		t.Fatalf("incomplete simulation %v %v %d", c.Site, c.QcStatus, l.calls)
	}
	if e = os.WriteFile(filepath.Join(dir, "letter"), []byte(params), 0600); e != nil {
		t.Fatal(e)
	}
	data, e := attributevalue.MarshalMapJSON(marshalCouncil(c))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "council"), data, 0600); e != nil {
		t.Fatal(e)
	}
}

func TestNewsletterStatisticalWarnings(t *testing.T) {
	var issues []shared.Violation
	for _, rule := range []string{"S2_NEANT_CEILING", "S3_NEANT_DRIFT", "S4_TAG_COLLAPSE"} {
		issues = append(issues, shared.Violation{Rule: rule, Severity: shared.SeverityWarn})
	}
	if !newsletterChecksOK(shared.Decide(issues)) {
		t.Fatal("aggregate alerts blocked the letter")
	}
	for _, bad := range []shared.Violation{
		{Rule: "D10_LEAKED_MARKUP", Severity: shared.SeverityWarn},
		{Rule: "S9_MISSING_FACT_CHECK", Severity: shared.SeverityHigh},
		{Rule: "S2_NEANT_CEILING", Severity: shared.SeverityHigh},
	} {
		if newsletterChecksOK(shared.Decide(append(issues, bad))) {
			t.Fatal(bad.Rule)
		}
	}
}

func TestFinalizationUsesOriginalClaim(t *testing.T) {
	db := &mockDDB{}
	h := makeHandler(db, &mockLambda{}, nil)
	c := okCouncilRec()
	c.SentAt = "2026-12-20T15:37:00Z"
	c.CampaignID = 59
	if err := h.claimValidating(t.Context(), c.CouncilID); err != nil {
		t.Fatal(err)
	}
	if err := h.releaseValidating(t.Context(), c.CouncilID); err != nil {
		t.Fatal(err)
	}
	if err := h.handleQuarantine(t.Context(), c.CouncilID, okVerdictQuarantined()); err != nil {
		t.Fatal(err)
	}
	if err := h.handleApproved(t.Context(), &c, nil, okVerdictApproved()); err != nil {
		t.Fatal(err)
	}
	key := db.updateItemCalls[0].ExpressionAttributeValues[":until"].(*ddbtypes.AttributeValueMemberN).Value
	for _, u := range db.updateItemCalls[1:4] {
		if !strings.Contains(*u.ConditionExpression, "qc_validation_until = :until") || u.ExpressionAttributeValues[":until"].(*ddbtypes.AttributeValueMemberN).Value != key {
			t.Fatal("unguarded completion")
		}
	}
}

func TestNewsletterReplyRejectsStaleAndCorrupt(t *testing.T) {
	var saved map[string]ddbtypes.AttributeValue
	db := &mockDDB{getItemFn: func(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
		return &dynamodb.GetItemOutput{Item: saved}, nil
	}, updateItemFn: func(_ context.Context, u *dynamodb.UpdateItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
		v := u.ExpressionAttributeValues
		saved = map[string]ddbtypes.AttributeValue{"draft_json": v[":raw"], "draft_sha256": v[":digest"], "pdf_expires_at": v[":ttl"]}
		return &dynamodb.UpdateItemOutput{}, nil
	}}
	h := makeHandler(db, &mockLambda{}, nil)
	c := okCouncilRec()
	c.Site = &shared.SiteApproval{Seen: 1}
	calls := 0
	get := func(request string, ok bool) {
		t.Helper()
		_, e := h.newsletterReply(t.Context(), &c, "newsletter_verify", request, func() (string, error) { calls++; return "receipt", nil })
		if (e == nil) != ok || calls != 1 {
			t.Fatal("stale reuse or new generation", e, calls)
		}
	}
	get("a", true)
	get("a", true)
	get("b", false)
	c.Site.Seen++
	get("a", false)
	c.Site.Seen--
	saved["draft_json"] = &ddbtypes.AttributeValueMemberS{Value: "different"}
	get("a", false)
	saved["draft_json"] = &ddbtypes.AttributeValueMemberS{Value: "receipt"}
	saved["pdf_expires_at"] = &ddbtypes.AttributeValueMemberN{Value: "1"}
	get("a", false)
}
