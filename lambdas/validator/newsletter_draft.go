package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// The two expiring private rows are independent of the permanent single-use
// reservations. A missing reply never frees a reservation.
func (h *ValidatorHandler) newsletterReply(ctx context.Context, c *councilRec, stage, request string, generate func() (string, error)) (string, error) {
	if c.SentAt != "" || c.CampaignID != 0 {
		return "", fmt.Errorf("existing newsletter campaign")
	}
	key := map[string]types.AttributeValue{"council_id": &types.AttributeValueMemberS{Value: fmt.Sprintf("metadata#newsletter#%x#%s", sha256.Sum256([]byte(c.CouncilID)), stage)}}
	table := aws.String(h.councilsTable)
	out, err := h.ddb.GetItem(ctx, &dynamodb.GetItemInput{TableName: table, Key: key, ConsistentRead: aws.Bool(true)})
	if err != nil {
		return "", err
	}
	digest := func(raw string) string {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(c.Site.Revision()+"|"+request+"|"+raw)))
	}
	if len(out.Item) > 0 {
		var saved struct {
			Body string `dynamodbav:"draft_json"`
			Hash string `dynamodbav:"draft_sha256"`
			TTL  int64  `dynamodbav:"pdf_expires_at"`
		}
		if attributevalue.UnmarshalMap(out.Item, &saved) != nil || saved.TTL <= time.Now().Unix() || saved.Body == "" || saved.Hash != digest(saved.Body) {
			return "", fmt.Errorf("expired or incompatible %s", stage)
		}
		return saved.Body, nil
	}
	raw, err := generate()
	if err != nil {
		return "", err
	}
	if raw == "" || len(raw) > 250<<10 {
		return "", fmt.Errorf("invalid %s size", stage)
	}
	vals, err := attributevalue.MarshalMap(map[string]any{":raw": raw, ":digest": digest(raw), ":ttl": time.Now().Add(30 * 24 * time.Hour).Unix()})
	if err != nil {
		return "", err
	}
	_, err = h.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: table, Key: key, UpdateExpression: aws.String("SET draft_json = :raw, draft_sha256 = :digest, pdf_expires_at = :ttl"), ConditionExpression: aws.String("attribute_not_exists(draft_json)"), ExpressionAttributeValues: vals})
	if err != nil {
		return "", fmt.Errorf("private %s storage failed", stage)
	}
	return raw, nil
}
