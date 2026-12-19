package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

// Synthetic PDF and model responses. Exercise the real SDK, expiry, SQS
// redelivery and the conditional commit without any external calls.
func TestPrivateReviewResume(t *testing.T) {
	for _, mode := range []string{"max", "expanded invalid", "expanded negative", "capped", "missing", "twice", "repair", "rejected", "invalid report", "expired", "changed PDF"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("GOOGLE_GEMINI_BASE_URL", "https://fixture.invalid")
			t.Setenv("GEMINI_API_KEY", "fixture")
			db := newConcurrentMock(1)
			msg := SQSPayload{CouncilID: "C", PDFURL: "https://fixture.invalid/source.pdf"}
			field := reviewHoldField(msg)
			want := "2"
			if mode == "capped" || mode == "missing" || mode == "twice" || mode == "expired" || mode == "changed PDF" {
				db.council[field+"_tries"] = &types.AttributeValueMemberN{Value: "4"}
				want = "5"
			}
			run := func() error { h := WorkerHandler{ddb: db}; return h.processPDF(t.Context(), msg, h.reviewPDF) }
			original := sectionCandidate(1)
			original.BudgetImpact, original.BudgetType, original.BudgetBreakdown, original.BudgetNote = 0, "AUCUN", nil, ""
			original.CriticalFacts = reviewCandidate().CriticalFacts
			original.Summary = "Le conseil refuse la décision."
			wire, err := json.Marshal(original)
			require.NoError(t, err)
			report := fundingFixtureResponse(t, original.CriticalFacts, false, []fundingCoverageCheck{})
			var bad factCheckResult
			require.NoError(t, json.Unmarshal([]byte(report), &bad))
			bad.Findings = []factCheckFinding{{Field: "summary", Claim: original.Summary, Reason: "Erreur de verbe", Kind: "CONTRADICTION", Resolution: "BLOCK", Evidence: &original.CriticalFacts[0].Evidence}}
			rejected, err := json.Marshal(bad)
			require.NoError(t, err)
			pdf := string(sectionPDF())
			var limits []int
			var initialRequest map[string]any
			transport := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = transport })
			http.DefaultTransport = workerMigrationTransport(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, "fixture.invalid", req.URL.Host)
				reply := func(body string) *http.Response {
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
				}
				if req.Method == "GET" {
					return reply(pdf), nil
				}
				var b struct{ GenerationConfig struct{ MaxOutputTokens int } }
				body, err := io.ReadAll(req.Body)
				require.NoError(t, err)
				require.NoError(t, json.Unmarshal(body, &b))
				n := b.GenerationConfig.MaxOutputTokens
				limits = append(limits, n)
				if mode == "max" && len(limits) >= 2 {
					var request map[string]any
					require.NoError(t, json.Unmarshal(body, &request))
					config := request["generationConfig"].(map[string]any)
					require.Equal(t, "MEDIUM", config["thinkingConfig"].(map[string]any)["thinkingLevel"])
					delete(config, "maxOutputTokens")
					if initialRequest == nil {
						initialRequest = request
					} else {
						require.Equal(t, initialRequest, request)
					}
				}
				finish, text := "STOP", report
				switch {
				case len(limits) == 1:
					text = string(wire)
				case mode == "invalid report":
					text = "{}"
				case mode == "repair" || mode == "rejected":
					switch len(limits) {
					case 2:
						text = string(rejected)
					case 3:
						text = `{"before":"refuse","after":"approuve"}`
					case 4:
						require.Contains(t, string(body), "Le conseil approuve la décision.")
						if mode == "rejected" {
							text = string(rejected)
						}
					}
				case len(limits) == 3 && mode == "expanded invalid":
					text = "{}"
				case len(limits) == 3 && mode == "expanded negative":
					bad.Findings[0].Resolution, bad.Findings[0].Kind = "REVIEW", "SOURCE_AMBIGUITY"
					negative, err := json.Marshal(bad)
					require.NoError(t, err)
					text = string(negative)
				case len(limits) == 2 || mode == "twice":
					finish, text = "MAX_TOKENS", "{"
				}
				return reply(fmt.Sprintf(`{"candidates":[{"finishReason":"%s","content":{"parts":[{"text":%q}]}}]}`, finish, text)), nil
			})
			if mode == "invalid report" {
				require.NoError(t, run())
				require.NotNil(t, db.council[field])
				require.Nil(t, db.council[field+"_repair"])
				require.Equal(t, []int{8192, 4096, 4096}, limits)
				return
			}
			require.ErrorIs(t, run(), errResume)
			require.Zero(t, db.processed)
			require.True(t, strings.HasPrefix(db.private["council_id"].(*types.AttributeValueMemberS).Value, "metadata#pdf#"))
			require.Nil(t, db.private["qc_status"])
			require.Nil(t, db.council["pdf_expires_at"])
			if mode == "missing" {
				db.private = nil
			}
			if mode == "expired" {
				db.private["pdf_expires_at"] = &types.AttributeValueMemberN{Value: "1"}
			}
			if mode == "changed PDF" {
				pdf += "changed"
			}
			require.NoError(t, run())
			require.Equal(t, want, db.council[field+"_tries"].(*types.AttributeValueMemberN).Value)
			switch mode {
			case "missing", "expired", "changed PDF":
				require.Equal(t, []int{8192, 4096}, limits)
			case "repair", "rejected":
				require.Equal(t, []int{8192, 4096, 1024, 4096}, limits)
				require.NotNil(t, db.council[field+"_repair"])
			default:
				require.Equal(t, []int{8192, 4096, 8192}, limits)
			}
			if want == "5" {
				require.NotNil(t, db.council[field+"_continued"])
				require.Nil(t, db.council[field+"_resume"])
			}
			if mode == "repair" || mode == "max" || mode == "capped" {
				require.Equal(t, 1, db.processed)
				d := db.delibs["source.pdf"]
				require.Nil(t, d["pdf_review"])
				if mode == "repair" {
					require.Equal(t, "Le conseil approuve la décision.", d["summary"].(*types.AttributeValueMemberS).Value)
				}
			} else {
				require.Zero(t, db.processed)
				require.NotNil(t, db.council["pdf_review_held"])
			}
			require.NoError(t, run())
			require.Equal(t, want, db.council[field+"_tries"].(*types.AttributeValueMemberN).Value)
		})
	}
}

func TestRoundingAndDurableRepair(t *testing.T) {
	db := newConcurrentMock(1)
	h := WorkerHandler{ddb: db}
	msg := SQSPayload{CouncilID: "C", PDFURL: "A.pdf", owner: "worker"}
	ctx := context.Background()
	require.NoError(t, h.claimReview(ctx, msg, msg.owner))
	pdf := sectionPDF()
	s, err := h.loadSession(ctx, msg, pdf)
	require.NoError(t, err)
	r := sectionCandidate(1)
	r.BudgetBreakdown = nil
	r.CriticalFacts = r.CriticalFacts[:2]
	m := r.CriticalFacts[1].Money
	m.Category = "DEPENSE"
	*m.Cents += 54
	r.BudgetImpact = *m.Cents / 100
	wire, err := json.Marshal(r)
	require.NoError(t, err)
	response := factCheckResponse(string(wire))
	s.Calls = []pdfReply{{Stage: "pdf_extract", Response: response}}
	fixed, err := s.prepare(ctx, response, pdf)
	require.NoError(t, err)
	require.Equal(t, r.BudgetImpact+1, fixed.BudgetImpact)
	require.Equal(t, r.CriticalFacts, fixed.CriticalFacts)
	require.False(t, fixed.SourceFacts.Reviewed())
	db.private = nil // asynchronous TTL deletion
	session, err := h.loadSession(ctx, msg, pdf)
	require.NoError(t, err)
	require.ErrorIs(t, session.reserveRepair(ctx), errFactCheckReview)
	require.Equal(t, "1", db.council[reviewHoldField(msg)+"_tries"].(*types.AttributeValueMemberN).Value)
	require.NoError(t, h.finishAttempt(ctx, msg, msg.owner, nil, nil))
	require.Error(t, s.save(ctx))
}

// Synthetic amounts, no beneficiary data. Exercise the durable reservation,
// never bypass the later review of the exact corrected payload.
func TestRoundingDocumentedPartition(t *testing.T) {
	for _, mode := range []string{"exact", "permuted", "partial", "reference year", "different period", "double counted", "wrong cents"} {
		t.Run(mode, func(t *testing.T) {
			db := newConcurrentMock(1)
			h := WorkerHandler{ddb: db}
			msg := SQSPayload{CouncilID: "C", PDFURL: "A.pdf", owner: "worker"}
			ctx := t.Context()
			require.NoError(t, h.claimReview(ctx, msg, msg.owner))
			pdf := sectionPDF()
			s, err := h.loadSession(ctx, msg, pdf)
			require.NoError(t, err)
			r := sectionCandidate(1)
			r.BudgetImpact = 435378
			r.BudgetBreakdown = []BudgetBreakdownItem{{Label: "A", TopicTag: "Sport", Amount: 350000}, {Label: "B", TopicTag: "Sport", Amount: 85379}}
			r.CriticalFacts = r.CriticalFacts[:1]
			for i, cents := range []int64{43537854, 35000000, 8537854} {
				id := []string{"total", "A", "B"}[i]
				m := &shared.SourceMoney{Category: "DEPENSE", Role: "COMPOSANTE", Cents: &cents, Period: "2027"}
				if i == 0 {
					m.Role = "TOTAL"
					m.TotalOf = []string{"A", "B"}
				}
				r.CriticalFacts = append(r.CriticalFacts, shared.SourceFact{ID: id, Label: id, Kind: "FINANCE", Status: "ADOPTE", Audience: "SITE", Money: m, Evidence: shared.PDFPassage{Page: 1, Excerpt: "Premier versement voté"}})
			}
			switch mode {
			case "permuted":
				r.BudgetBreakdown[0].Label, r.BudgetBreakdown[1].Label = "B", "A"
			case "partial":
				r.CriticalFacts[1].Money.TotalOf = nil
			case "reference year":
				f := r.CriticalFacts[1]
				m := *f.Money
				m.TotalOf = nil
				m.Period = "2026"
				f.ID = "ref"
				f.Money = &m
				r.CriticalFacts = append(r.CriticalFacts, f)
			case "different period":
				r.CriticalFacts[2].Money.Period = "2026"
			case "double counted":
				r.CriticalFacts[1].Money.TotalOf = []string{"B", "A", "B"}
			case "wrong cents":
				*r.CriticalFacts[2].Money.Cents++
			}
			wire, err := json.Marshal(r)
			require.NoError(t, err)
			response := factCheckResponse(string(wire))
			s.Calls = []pdfReply{{Stage: "pdf_extract", Response: response}}
			fixed, err := s.prepare(ctx, response, pdf)
			if mode != "exact" {
				require.Error(t, err)
				require.Nil(t, db.council[reviewHoldField(msg)+"_repair"])
				return
			}
			require.NoError(t, err)
			require.EqualValues(t, 435379, fixed.BudgetImpact)
			require.Contains(t, fixed.BudgetNote, "435 378,54 €")
			require.Equal(t, r.CriticalFacts, fixed.CriticalFacts)
			require.False(t, fixed.SourceFacts.Reviewed())
			require.NotNil(t, db.council[reviewHoldField(msg)+"_repair"])
		})
	}
}
