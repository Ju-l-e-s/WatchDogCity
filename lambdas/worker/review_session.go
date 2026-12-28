package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

// Only the private item expires. The lease, attempts and repair reservation
// live on the council, including after DynamoDB has deleted this item.
type pdfSession struct {
	authorized bool // invocation only
	origin     string
	Sol        []solReceipt `json:",omitempty"`
	inventory  []sourcePage // invocation only, never persisted or sent
	document   bool         // selected locally, never by SQS or a stored response
	db         DynamoDBAPI
	msg        SQSPayload
	key        map[string]types.AttributeValue
	expires    int64
	PDFSHA256  string
	Calls      []pdfReply
	Repair     *factCheckFinding
	RevisionOf string          `json:",omitempty"`
	Corrected  json.RawMessage `json:",omitempty"`
	Added      []shared.SourceFact
}

type pdfReply struct {
	Stage, Model, RequestSHA256 string
	Limit                       int32
	Response                    *genai.GenerateContentResponse
}

var errResume = errors.New("resume PDF review on next delivery")

func (h *WorkerHandler) loadSession(ctx context.Context, msg SQSPayload, pdf []byte) (*pdfSession, error) {
	key := "metadata#pdf#" + digest([]byte(msg.CouncilID+"\x00"+msg.PDFURL))
	s := &pdfSession{db: h.ddb, msg: msg, key: map[string]types.AttributeValue{"council_id": &types.AttributeValueMemberS{Value: key}}}
	u := attemptUpdate(msg, msg.owner)
	out, err := h.ddb.GetItem(ctx, &dynamodb.GetItemInput{TableName: u.TableName, Key: s.key, ConsistentRead: aws.Bool(true)})
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	pdfHash := digest(pdf)
	s.PDFSHA256 = pdfHash
	s.expires = now + 30*24*60*60
	if len(out.Item) == 0 {
		if msg.continuation != "" {
			return nil, fmt.Errorf("%w: missing continuation", errFactCheckReview)
		}
		return s, nil
	}
	ttl, ok := out.Item["pdf_expires_at"].(*types.AttributeValueMemberN)
	if !ok || json.Unmarshal([]byte(ttl.Value), &s.expires) != nil {
		return nil, fmt.Errorf("%w: invalid private expiry", errFactCheckReview)
	}
	if s.expires <= now {
		return nil, fmt.Errorf("%w: expired PDF review", errFactCheckReview)
	}
	b, ok := out.Item["pdf_review"].(*types.AttributeValueMemberB)
	sum, _ := out.Item["sha256"].(*types.AttributeValueMemberS)
	if !ok || sum == nil || digest(b.Value) != sum.Value || json.Unmarshal(b.Value, s) != nil || s.PDFSHA256 != pdfHash || len(s.Calls) == 0 {
		return nil, fmt.Errorf("%w: incompatible or damaged PDF review", errFactCheckReview)
	}
	if msg.continuation != "" && (msg.continuation != sum.Value || !s.canContinue()) {
		return nil, fmt.Errorf("%w: stale continuation", errFactCheckReview)
	}
	return s, nil
}

func (s *pdfSession) canContinue() bool {
	if len(s.Calls) < 2 || s.Calls[0].Stage != "pdf_extract" {
		return false
	}
	last := s.Calls[len(s.Calls)-1]
	return (last.Stage == "pdf_verify" || last.Stage == "pdf_verify_retry" || last.Stage == "pdf_verify_targeted") && last.Limit == 4096 && truncated(last.Response)
}

func (s *pdfSession) save(ctx context.Context) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if len(b) > 390*1024 {
		return fmt.Errorf("%w: private PDF review too large", errFactCheckReview)
	}
	u := attemptUpdate(s.msg, s.msg.owner)
	// A timed-out worker must never overwrite its successor's candidate.
	lease := types.TransactWriteItem{ConditionCheck: &types.ConditionCheck{
		TableName: u.TableName, Key: u.Key, ConditionExpression: aws.String("#hold = :owner"),
		ExpressionAttributeNames:  map[string]string{"#hold": reviewHoldField(s.msg)},
		ExpressionAttributeValues: map[string]types.AttributeValue{":owner": u.ExpressionAttributeValues[":owner"]},
	}}
	// Arm the next delivery atomically with the truncated reply. Ordinary
	// claims clear the marker. Only the capped claim can consume it without incrementing.
	if s.canContinue() {
		check := lease.ConditionCheck
		check.ExpressionAttributeNames["#resume"] = reviewHoldField(s.msg) + "_resume"
		check.ExpressionAttributeValues[":digest"] = &types.AttributeValueMemberS{Value: digest(b)}
		lease = types.TransactWriteItem{Update: &types.Update{TableName: u.TableName, Key: u.Key, ConditionExpression: check.ConditionExpression,
			ExpressionAttributeNames: check.ExpressionAttributeNames, ExpressionAttributeValues: check.ExpressionAttributeValues, UpdateExpression: aws.String("SET #resume = :digest")}}
	}
	_, err = s.db.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: []types.TransactWriteItem{
		lease,
		{Update: &types.Update{
			TableName: u.TableName, Key: s.key,
			UpdateExpression: aws.String("SET pdf_review = :body, pdf_expires_at = :ttl, sha256 = :sum"),
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":body": &types.AttributeValueMemberB{Value: b},
				":ttl":  &types.AttributeValueMemberN{Value: fmt.Sprint(s.expires)},
				":sum":  &types.AttributeValueMemberS{Value: digest(b)},
			},
		}},
	}})
	return err
}

// Only reuse a response for the identical PDF, model, schema and prompt.
// Replaying the response still executes all parsing, proof and coverage checks.
func (s *pdfSession) generate(ctx context.Context, client *genai.Client, stage, model string, contents []*genai.Content, cfg *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
	var request string
	if s != nil {
		if time.Now().Unix() >= s.expires {
			return nil, fmt.Errorf("%w: expired PDF review", errFactCheckReview)
		}
		// The PDF is already fingerprinted. Do not copy it into the checkpoint.
		var text []string
		for _, c := range contents {
			for _, part := range c.Parts {
				text = append(text, part.Text)
			}
		}
		version := shared.SourceFactsVersion
		if s.document {
			version = shared.DocumentReviewVersion
		}
		data, err := json.Marshal([]any{version, s.PDFSHA256, model, stage, cfg, text})
		if err != nil {
			return nil, err
		}
		request = digest(data)
		for _, old := range s.Calls {
			if stage == "pdf_extract" && old.Stage == stage && old.RequestSHA256 != request {
				return nil, fmt.Errorf("%w: extraction configuration changed", errFactCheckReview)
			}
			if old.RequestSHA256 != request {
				continue
			}
			if truncated(old.Response) {
				if old.Limit != 4096 {
					return nil, fmt.Errorf("%w: %s MAX_TOKENS at %d", errFactCheckReview, stage, old.Limit)
				}
				cfg.MaxOutputTokens = 8192
				continue
			}
			return old.Response, nil
		}
		if s.msg.continuation != "" && (!s.canContinue() || cfg.MaxOutputTokens != 8192 || s.Calls[len(s.Calls)-1].RequestSHA256 != request) {
			return nil, fmt.Errorf("%w: continuation restricted to the truncated verification", errFactCheckReview)
		}
		if stage == "pdf_repair" {
			if err := s.reserveRepair(ctx); err != nil {
				return nil, err
			}
		}
	}
	call := shared.ObserveGemini(stage, model, cfg, func(ctx context.Context) (*genai.GenerateContentResponse, error) {
		return s.budget().Generate(ctx, client, stage, model, contents, cfg)
	})
	attempts := 2
	if stage == "pdf_repair" || (s != nil && (s.msg.continuation != "" || (s.document && stage == "pdf_verify"))) {
		attempts = 1
	}
	resp, err := shared.CallGeminiWithRetry(ctx, call, attempts)
	if err != nil || s == nil || resp == nil {
		return resp, err
	}
	// Omit HTTP headers and transport details. Keep even rejected / truncated JSON.
	saved := &genai.GenerateContentResponse{Candidates: resp.Candidates, ModelVersion: resp.ModelVersion, ResponseID: resp.ResponseID, UsageMetadata: resp.UsageMetadata}
	s.Calls = append(s.Calls, pdfReply{stage, model, request, cfg.MaxOutputTokens, saved})
	if err = s.save(ctx); err != nil {
		return nil, err
	}
	if truncated(resp) {
		if cfg.MaxOutputTokens == 4096 {
			return nil, fmt.Errorf("%w: %s MAX_TOKENS", errResume, stage)
		}
		return nil, fmt.Errorf("%w: %s MAX_TOKENS at %d", errFactCheckReview, stage, cfg.MaxOutputTokens)
	}
	return resp, nil
}

func truncated(r *genai.GenerateContentResponse) bool {
	return r != nil && len(r.Candidates) > 0 && r.Candidates[0] != nil && r.Candidates[0].FinishReason == genai.FinishReasonMaxTokens
}
