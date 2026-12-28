package shared

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"google.golang.org/genai"
)

type BudgetDB interface {
	UpdateItem(context.Context, *dynamodb.UpdateItemInput, ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
}

type CouncilBudget struct {
	DB                                                   BudgetDB
	Table, Council, Document, Hold, Owner, LegacyRequest string
}

func CouncilLimit() int {
	n, err := strconv.Atoi(os.Getenv("API_COUNCIL_MICRO_USD"))
	if err != nil || n < 1 || n > 5000000 {
		return 0
	}
	return n
}

// Reuse the original Sol accumulator so uncertain charges survive upgrades.
// Each stage is single-use, even after checkpoint expiry or a lost reply.
func (b CouncilBudget) Reserve(ctx context.Context, stage string, amount int) error {
	limit := CouncilLimit()
	if b.DB == nil || b.Table == "" || b.Council == "" || amount <= 0 || amount > limit {
		return errors.New("invalid or insufficient council budget")
	}
	names := map[string]string{"#request": "api_" + stage + "_" + b.Document}
	values := map[string]types.AttributeValue{":cost": &types.AttributeValueMemberN{Value: strconv.Itoa(amount)}, ":before": &types.AttributeValueMemberN{Value: strconv.Itoa(limit - amount)}}
	guard := "attribute_exists(council_id) AND "
	if b.Document != "" {
		if b.Hold == "" || b.Owner == "" {
			return errors.New("missing review lease")
		}
		names["#hold"] = b.Hold
		values[":owner"] = &types.AttributeValueMemberS{Value: b.Owner}
		guard += "#hold = :owner AND "
	} else {
		guard += "attribute_not_exists(newsletter_sent_at) AND attribute_not_exists(newsletter_campaign_id) AND "
	}
	guard += "attribute_not_exists(#request) AND (attribute_not_exists(sol_reserved_micro_usd) OR sol_reserved_micro_usd <= :before)"
	if b.LegacyRequest != "" {
		names["#legacy"] = "sol_" + b.LegacyRequest
		guard += " AND attribute_not_exists(#legacy)"
	}
	update := "SET #request = :cost ADD sol_reserved_micro_usd :cost"
	_, err := b.DB.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: &b.Table, Key: map[string]types.AttributeValue{"council_id": &types.AttributeValueMemberS{Value: b.Council}}, ExpressionAttributeNames: names, ExpressionAttributeValues: values, ConditionExpression: &guard, UpdateExpression: &update})
	if err != nil {
		return errors.New("API reservation uncertain or denied")
	}
	return nil
}

func geminiReservation(model string, input, output int) int {
	if input <= 0 || input > 120000 || (model != PDFExtractionModel && input > 40000) || output <= 0 || output > 32768 {
		return 0
	}
	switch model {
	case PDFExtractionModel:
		return (3*input + 25*output + 9) / 10
	case GeminiFlashModel:
		return (3*input + 15*output + 1) / 2
	}
	return 0
}

// Keep the full PDF in one request. Only extraction may exceed the
// ordinary band and only after reserving the larger input allowance.
func geminiInputBand(stage, model string, input int) int {
	if input > 0 && input <= 40000 {
		return 40000
	}
	if stage == "pdf_extract" && model == PDFExtractionModel && input > 40000 && input <= 120000 {
		return 120000
	}
	return 0
}

func (b *CouncilBudget) Generate(ctx context.Context, client *genai.Client, stage, model string, contents []*genai.Content, cfg *genai.GenerateContentConfig) (*genai.GenerateContentResponse, error) {
	if b == nil {
		if os.Getenv("AWS_LAMBDA_FUNCTION_NAME") != "" || os.Getenv("API_COUNCIL_MICRO_USD") != "" {
			return nil, errors.New("missing council budget")
		}
		return client.Models.GenerateContent(ctx, model, contents, cfg)
	}
	if CouncilLimit() < geminiReservation(model, 40000, int(cfg.MaxOutputTokens)) || geminiReservation(model, 1, int(cfg.MaxOutputTokens)) == 0 {
		return nil, errors.New("unsupported Gemini budget")
	}
	count, err := client.Models.CountTokens(ctx, model, contents, nil)
	if err != nil || count == nil || count.TotalTokens <= 0 {
		return nil, errors.New("Gemini pre-count unavailable")
	}
	// Developer API counts contents only. Include serialized config/schema at
	// one token per byte and framing headroom, then reserve the full input band.
	raw, err := json.Marshal(cfg)
	band := geminiInputBand(stage, model, int(count.TotalTokens)+len(raw)+1024)
	if err != nil || band == 0 {
		return nil, errors.New("Gemini input outside budget band")
	}
	if err = b.Reserve(ctx, stage, geminiReservation(model, band, int(cfg.MaxOutputTokens))); err != nil {
		return nil, err
	}
	return client.Models.GenerateContent(ctx, model, contents, cfg)
}
