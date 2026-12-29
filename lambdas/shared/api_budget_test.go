package shared

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	t.Setenv("API_COUNCIL_MICRO_USD", "760081")
	l := &testLedger{t, 1, map[string]bool{}}
	b := CouncilBudget{DB: l, Table: "test", Council: "one", Document: "a", Hold: "lease", Owner: "owner"}
	for _, s := range []struct {
		stage string
		price int
	}{
		{"pdf_extract", geminiReservation(PDFExtractionModel, 40000, 8192)}, {"pdf_verify", 119480}, {"pdf_recheck", 119480},
		{"newsletter_write", geminiReservation(GeminiFlashModel, 40000, 32768)}, {"newsletter_verify", geminiReservation(GeminiFlashModel, 40000, 16384)},
	} {
		if strings.HasPrefix(s.stage, "newsletter") {
			b.Document = ""
		}
		if b.Reserve(t.Context(), s.stage, s.price) != nil || b.Reserve(t.Context(), s.stage, s.price) == nil {
			t.Fatal(s.stage)
		}
	}
	if l.charged != 760081 || b.Reserve(t.Context(), "extra", 1) == nil || geminiReservation("unknown", 10, 100) > 0 {
		t.Fatal(l.charged)
	}
}

func TestFullPDFBand(t *testing.T) {
	for input, want := range map[int]int{0: 0, 40000: 40000, 40001: 120000, 120000: 120000, 120001: 0} {
		if got := geminiInputBand("pdf_extract", PDFExtractionModel, input); got != want {
			t.Fatalf("%d: %d", input, got)
		}
	}
	if geminiInputBand("newsletter_write", GeminiFlashModel, 40001) != 0 || geminiInputBand("pdf_verify", PDFExtractionModel, 40001) != 0 {
		t.Fatal("extended unrelated stage")
	}
	price := geminiReservation(PDFExtractionModel, 120000, 8192)
	if price != 56480 {
		t.Fatal(price)
	}
	t.Setenv("API_COUNCIL_MICRO_USD", "56480")
	l := &testLedger{t, 1, map[string]bool{}}
	b := CouncilBudget{DB: l, Table: "test", Council: "one", Document: "b", Hold: "lease", Owner: "owner"}
	if b.Reserve(t.Context(), "pdf_extract", price) == nil || l.charged != 1 {
		t.Fatal("over budget")
	}
}

type lockedLedger struct {
	sync.Mutex
	*testLedger
}

func (l *lockedLedger) UpdateItem(ctx context.Context, u *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	l.Lock()
	defer l.Unlock()
	return l.testLedger.UpdateItem(ctx, u, opts...)
}

func TestSimultaneousReservationsAndNewsletterHeadroom(t *testing.T) {
	// Simulate DynamoDB atomic evaluation and both pilot Lambda limits.
	t.Setenv("API_COUNCIL_MICRO_USD", "3511360")
	l := &lockedLedger{testLedger: &testLedger{t, 3511360 - 32480, map[string]bool{}}}
	b := CouncilBudget{DB: l, Table: "test", Council: "one", Hold: "lease", Owner: "worker"}
	var wg sync.WaitGroup
	var successes atomic.Int32
	for i := range 32 {
		wg.Go(func() {
			doc := b
			doc.Document = strconv.Itoa(i % 4)
			if doc.Reserve(t.Context(), "pdf_extract", 32480) == nil {
				successes.Add(1)
			}
		})
	}
	wg.Wait()
	if successes.Load() != 1 || l.charged != 3511360 {
		t.Fatal("overspend")
	}
	t.Setenv("API_COUNCIL_MICRO_USD", "4000000")
	if b.Reserve(t.Context(), "newsletter_write", geminiReservation(GeminiFlashModel, 40000, 32768)) != nil || b.Reserve(t.Context(), "newsletter_verify", geminiReservation(GeminiFlashModel, 40000, 16384)) != nil || l.charged != 4000000 {
		t.Fatal("letter reserve lost")
	}
}
