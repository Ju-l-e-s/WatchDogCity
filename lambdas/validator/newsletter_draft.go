package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// Keep the unapproved draft on a private, expiring row. The Publisher and
// Validator exclude metadata rows from council processing.
func (h *ValidatorHandler) saveNewsletterDraft(ctx context.Context, councilID, raw string) error {
	if raw == "" || len(raw) > 250<<10 {
		return fmt.Errorf("invalid newsletter draft size")
	}
	key := fmt.Sprintf("metadata#newsletter#%x", sha256.Sum256([]byte(councilID)))
	_, err := h.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           aws.String(h.councilsTable),
		Key:                 map[string]types.AttributeValue{"council_id": &types.AttributeValueMemberS{Value: key}},
		UpdateExpression:    aws.String("SET draft_source = :source, draft_json = :raw, draft_sha256 = :digest, pdf_expires_at = :ttl"),
		ConditionExpression: aws.String("attribute_not_exists(draft_json) OR (draft_sha256 = :digest AND draft_source = :source)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":source": &types.AttributeValueMemberS{Value: councilID},
			":raw":    &types.AttributeValueMemberS{Value: raw},
			":digest": &types.AttributeValueMemberS{Value: fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))},
			":ttl":    &types.AttributeValueMemberN{Value: strconv.FormatInt(time.Now().Add(30*24*time.Hour).Unix(), 10)},
		},
	})
	if err != nil {
		return fmt.Errorf("private newsletter draft storage failed")
	}
	return nil
}
