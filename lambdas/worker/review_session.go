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
	db        DynamoDBAPI
	msg       SQSPayload
	key       map[string]types.AttributeValue
	expires   int64
	PDFSHA256 string
	Calls     []pdfReply
	Repair    *factCheckFinding
	Corrected json.RawMessage `json:",omitempty"`
	Added     []shared.SourceFact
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
	return s, nil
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
	_, err = s.db.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: []types.TransactWriteItem{
		{ConditionCheck: &types.ConditionCheck{
			TableName: u.TableName, Key: u.Key, ConditionExpression: aws.String("#hold = :owner"),
			ExpressionAttributeNames:  map[string]string{"#hold": reviewHoldField(s.msg)},
			ExpressionAttributeValues: map[string]types.AttributeValue{":owner": u.ExpressionAttributeValues[":owner"]},
		}},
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
		data, err := json.Marshal([]any{shared.SourceFactsVersion, s.PDFSHA256, model, stage, cfg, text})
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
		if stage == "pdf_repair" {
			if err := s.reserveRepair(ctx); err != nil {
				return nil, err
			}
		}
	}
	call := shared.ObserveGemini(stage, model, cfg, func(ctx context.Context) (*genai.GenerateContentResponse, error) {
		return client.Models.GenerateContent(ctx, model, contents, cfg)
	})
	attempts := 2
	if stage == "pdf_repair" {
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
