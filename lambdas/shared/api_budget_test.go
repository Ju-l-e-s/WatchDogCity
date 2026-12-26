package shared

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

type testLedger struct {
	t       *testing.T
	charged int
	seen    map[string]bool
}

func (l *testLedger) UpdateItem(_ context.Context, u *dynamodb.UpdateItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	n := func(k string) int {
		v, _ := strconv.Atoi(u.ExpressionAttributeValues[k].(*types.AttributeValueMemberN).Value)
		return v
	}
	id := u.ExpressionAttributeNames["#request"]
	if !strings.Contains(*u.UpdateExpression, "ADD sol_reserved_micro_usd :cost") || !strings.Contains(*u.ConditionExpression, "sol_reserved_micro_usd <= :before") || !strings.Contains(*u.ConditionExpression, "attribute_not_exists(#request)") {
		l.t.Fatal("unprotected reservation")
	}
	if strings.Contains(id, "newsletter") && !strings.Contains(*u.ConditionExpression, "attribute_not_exists(newsletter_campaign_id)") {
		l.t.Fatal("missing campaign guard")
	}
	if l.seen[id] || l.charged > n(":before") {
		return nil, errors.New("conditional write denied")
	}
	l.charged += n(":cost")
	l.seen[id] = true
	return &dynamodb.UpdateItemOutput{}, nil
}
func TestCouncilBudget(t *testing.T) {
	t.Setenv("API_COUNCIL_MICRO_USD", "640601")
	l := &testLedger{t, 1, map[string]bool{}}
	b := CouncilBudget{DB: l, Table: "test", Council: "one", Document: "a", Hold: "lease", Owner: "owner"}
	for _, s := range []struct {
		stage string
		price int
	}{
		{"pdf_extract", geminiReservation(PDFExtractionModel, 40000, 8192)}, {"pdf_verify", 119480},
		{"newsletter_write", geminiReservation(GeminiFlashModel, 40000, 32768)}, {"newsletter_verify", geminiReservation(GeminiFlashModel, 40000, 16384)},
	} {
		if strings.HasPrefix(s.stage, "newsletter") {
			b.Document = ""
		}
		if b.Reserve(t.Context(), s.stage, s.price) != nil || b.Reserve(t.Context(), s.stage, s.price) == nil {
			t.Fatal(s.stage)
		}
	}
	if l.charged != 640601 || b.Reserve(t.Context(), "extra", 1) == nil || geminiReservation("unknown", 10, 100) > 0 {
		t.Fatal(l.charged)
	}
}
