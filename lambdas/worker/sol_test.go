package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

func TestSolHTTPResponse(t *testing.T) {
	payload := strings.Repeat("a", 256<<10)
	for _, tc := range []struct {
		name, failure string
	}{
		{"long", ""},
		{"truncated", "body: unexpected EOF"},
		{"headers deadline", "headers: deadline exceeded"},
		{"body deadline", "body: deadline exceeded"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listen, err := net.Listen("tcp4", "127.0.0.1:0")
			if errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) {
				t.Skip("loopback listener forbidden")
			}
			require.NoError(t, err)
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				if tc.name == "headers deadline" {
					<-r.Context().Done()
					return
				}
				if tc.name == "truncated" {
					w.Header().Set("Content-Length", "1024")
					fmt.Fprint(w, "{}")
					return
				}
				w.Header().Set("Content-Length", strconv.Itoa(len(payload)+2))
				fmt.Fprint(w, "\"")
				w.(http.Flusher).Flush()
				if tc.name == "body deadline" {
					<-r.Context().Done()
					return
				}
				time.Sleep(25 * time.Millisecond)
				fmt.Fprint(w, payload+"\"")
			})
			srv := &httptest.Server{Listener: listen, Config: &http.Server{Handler: handler}}
			srv.Start()
			defer srv.Close()
			client := srv.Client()
			transport := client.Transport
			client.Transport = workerMigrationTransport(func(req *http.Request) (*http.Response, error) {
				req.URL.Scheme, req.URL.Host = "http", strings.TrimPrefix(srv.URL, "http://")
				return transport.RoundTrip(req)
			})
			t.Setenv("COUNCILS_TABLE", "test")
			t.Setenv("OPENAI_API_KEY", "synthetic")
			ctx := t.Context()
			if strings.Contains(tc.name, "deadline") {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 250*time.Millisecond)
				defer cancel()
			}
			var got string
			err = solPost(ctx, client, "", []byte("{}"), &got)
			if tc.failure == "" {
				require.NoError(t, err)
				require.Equal(t, payload, got)
			} else {
				require.ErrorContains(t, err, tc.failure)
				require.Empty(t, got)
			}
		})
	}
}

type solTestDB struct {
	*concurrentMockDDB
	t         *testing.T
	reserved  bool
	rechecked bool
}

func (db *solTestDB) UpdateItem(ctx context.Context, in *dynamodb.UpdateItemInput, opts ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	if in.ExpressionAttributeNames["#request"] == "" {
		return db.concurrentMockDDB.UpdateItem(ctx, in, opts...)
	}
	require.Contains(db.t, *in.ConditionExpression, "#hold = :owner AND attribute_not_exists(#request)")
	require.Contains(db.t, *in.ConditionExpression, "sol_reserved_micro_usd <= :before")
	if strings.HasPrefix(in.ExpressionAttributeNames["#request"], "api_pdf_extract_") {
		require.Equal(db.t, "32480", in.ExpressionAttributeValues[":cost"].(*types.AttributeValueMemberN).Value)
		return &dynamodb.UpdateItemOutput{}, nil
	}
	require.Contains(db.t, *in.ConditionExpression, "attribute_not_exists(#legacy)")
	require.Equal(db.t, "119480", in.ExpressionAttributeValues[":cost"].(*types.AttributeValueMemberN).Value)
	if strings.HasPrefix(in.ExpressionAttributeNames["#request"], "api_pdf_recheck_") {
		if !db.reserved || db.rechecked {
			return nil, &types.ConditionalCheckFailedException{}
		}
		db.rechecked = true
		return &dynamodb.UpdateItemOutput{}, nil
	}
	if db.reserved {
		return nil, &types.ConditionalCheckFailedException{}
	}
	db.reserved = true
	return &dynamodb.UpdateItemOutput{}, nil
}

func TestSolTransportAndCheckpoint(t *testing.T) {
	r, pdf, report := documentFixture(t)
	raw, err := json.Marshal(report)
	require.NoError(t, err)
	t.Setenv("DOCUMENT_REDACTED_SHA256", digest(pdf))
	t.Setenv("API_COUNCIL_MICRO_USD", "119480")
	t.Setenv("COUNCILS_TABLE", "test")
	t.Setenv("OPENAI_API_KEY", "synthetic")
	db := &solTestDB{concurrentMockDDB: newConcurrentMock(1), t: t}
	h := WorkerHandler{ddb: db}
	msg := SQSPayload{CouncilID: "offline", owner: "test", PDFURL: "https://example.invalid/a.pdf"}
	require.NoError(t, h.claimReview(t.Context(), msg, msg.owner))
	s, err := h.loadSession(t.Context(), msg, pdf)
	require.NoError(t, err)
	s.document, s.inventory = true, []sourcePage{{text: fixtureText}}
	s.Calls = []pdfReply{{Stage: "pdf_extract"}}
	var counts, generations int
	rt := workerMigrationTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "api.openai.com", req.URL.Host)
		require.Equal(t, "POST", req.Method)
		var body map[string]any
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		require.Equal(t, solModel, body["model"])
		require.Contains(t, fmt.Sprint(body["input"]), "Recherche les omissions")
		response := `{"input_tokens":10000}`
		switch req.URL.Path {
		case "/v1/responses/input_tokens":
			counts++
			require.Len(t, body, 4)
		case "/v1/responses":
			generations++
			require.True(t, db.reserved)
			require.Equal(t, false, body["store"])
			require.Equal(t, "default", body["service_tier"])
			require.Equal(t, float64(8192), body["max_output_tokens"])
			response = fmt.Sprintf(`{"id":"fixture","status":"completed","model":%q,"service_tier":"default","store":false,"reasoning":{"effort":"medium"},"usage":{"input_tokens":10000,"output_tokens":500,"total_tokens":10500},"output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}]}`, solModel, raw)
		default:
			t.Fatal("unexpected endpoint")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
	})
	previous := http.DefaultTransport
	http.DefaultTransport = rt
	t.Cleanup(func() { http.DefaultTransport = previous })
	verify := func(s *pdfSession, r *GeminiResult) error {
		return s.verify(t.Context(), "synthetic", pdf, r)
	}
	t.Setenv("API_COUNCIL_MICRO_USD", "119479")
	require.Error(t, verify(s, r))
	require.False(t, db.reserved)
	t.Setenv("API_COUNCIL_MICRO_USD", "119480")
	require.NoError(t, verify(s, r))
	require.Equal(t, solModel, r.FactCheckModel)
	require.True(t, r.SourceFacts.Reviewed())
	restored, err := h.loadSession(t.Context(), msg, pdf)
	require.NoError(t, err)
	restored.document, restored.inventory = true, []sourcePage{{text: fixtureText}}
	other, _, _ := documentFixture(t)
	require.NoError(t, verify(restored, other))
	require.Equal(t, 2, counts)
	require.Equal(t, r.SourceFacts, other.SourceFacts)
	before, err := other.ReviewDigest()
	require.NoError(t, err)
	other.SourceFacts.OriginalSHA256 = digest([]byte("separate source"))
	after, err := other.ReviewDigest()
	require.NoError(t, err)
	require.NotEqual(t, before, after)
	other.SourceFacts.OriginalSHA256 = other.SourceFacts.PDFSHA256
	_, err = other.ReviewDigest()
	require.Error(t, err)
	// Response lost after charging. The durable reservation fences a redelivery.
	restored.Sol = nil
	other, _, _ = documentFixture(t)
	require.Error(t, verify(restored, other))
	require.False(t, other.SourceFacts.Reviewed())
	require.Equal(t, 1, generations)
	restored.expires = time.Now().Unix()
	require.Error(t, verify(restored, other))
	require.Equal(t, 3, counts)
}

func TestSolUnexpectedResponses(t *testing.T) {
	const good = `{"id":"local","status":"completed","model":"gpt-6.2-sol","service_tier":"default","store":false,"reasoning":{"effort":"medium"},"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15},"output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"ok"}]}]}`
	for old, newValue := range map[string]string{"output_text": "refusal", "completed": "incomplete", "default": "priority", "false": "true", "medium": "high", "15": "16", "assistant": "user", "gpt-6.2-sol": "other"} {
		var r solResponse
		require.NoError(t, json.Unmarshal([]byte(strings.Replace(good, old, newValue, 1)), &r))
		_, err := r.message(10, 8192)
		require.Error(t, err)
	}
}

func TestSolReservationMatchesBench(t *testing.T) {
	require.Equal(t, 124480, solReservation(12000, 8192))
	require.Equal(t, 285440, solReservation(60000, 12288))
	require.Equal(t, 269563, solReservation(53649, 12288))
}

func TestSolWorkerRedelivery(t *testing.T) {
	t.Run("approved", func(t *testing.T) { exerciseRedelivery(t, true) })
	t.Run("second refusal", func(t *testing.T) { exerciseRedelivery(t, false) })
}
func exerciseRedelivery(t *testing.T, approve bool) {
	oldReader := inventoryReader
	t.Cleanup(func() { inventoryReader = oldReader })
	text := "Le conseil approuve le projet. Le projet prévoit un accès gratuit pour les habitants. VOTANTS : 10 VOIX Pour 10 ADOPTÉE À L'UNANIMITÉ"
	pdf := syntheticTextPDF(text)
	pages := []sourcePage{{text: text, vote: &sourceVote{10, map[string]int{"Pour": 10}}}}
	inventoryReader = func(context.Context, []byte) ([]sourcePage, error) { return pages, nil }
	candidate := `{"topic_tag":"Administration","critical_facts":[{"id":"decision","kind":"DECISION","label":"Abandon du projet","evidence":{"page":1,"excerpt":"Le conseil approuve le projet."}}]}`
	s := pdfSession{document: true, inventory: pages, PDFSHA256: digest(pdf)}
	r, err := s.prepare(t.Context(), factCheckResponse(candidate), pdf)
	require.NoError(t, err)
	report := simulatedReport(r, 1)
	fix := r.CriticalFacts[0]
	fix.Audience, fix.Status, fix.Label = "", "", "Approbation du projet"
	report.Verdict = "FAIL"
	impact := shared.SourceFact{ID: "scope", Kind: "CIVIC_SCOPE", Label: "Le projet prévoit un accès gratuit pour les habitants", Evidence: shared.PDFPassage{Page: 1, Excerpt: "Le projet prévoit un accès gratuit pour les habitants."}}
	report.Findings = []objection{{Kind: "ERROR", Reason: "Sens inversé", Proposal: &fix}, {Kind: "OMISSION", Reason: "Accès omis", Proposal: &impact}}
	report.Coverage[0].Status = "ISSUE"
	negative, err := json.Marshal(report)
	require.NoError(t, err)
	final, err := (factDraft{Topic: "Administration", Facts: []shared.SourceFact{fix, impact}}).project(pages)
	require.NoError(t, err)
	second := simulatedReport(final, 1)
	if !approve {
		second.Verdict = "FAIL"
		second.Coverage[0].Status = "ISSUE"
		second.Findings = []objection{{Kind: "ERROR", Reason: "Objet encore contesté", Proposal: &fix}}
	}
	verdict, err := json.Marshal(second)
	require.NoError(t, err)
	t.Setenv("DOCUMENT_REVIEW_CONTRACT", "v3")
	t.Setenv("DOCUMENT_REVIEW_PROVIDER", "sol")
	t.Setenv("DOCUMENT_REDACTED_SHA256", digest(pdf))
	t.Setenv("GOOGLE_GEMINI_BASE_URL", "https://fixture.invalid")
	t.Setenv("GEMINI_API_KEY", "synthetic")
	t.Setenv("COUNCILS_TABLE", "test")
	t.Setenv("OPENAI_API_KEY", "synthetic")
	t.Setenv("API_COUNCIL_MICRO_USD", "271440")
	db := &solTestDB{concurrentMockDDB: newConcurrentMock(1), t: t}
	h := WorkerHandler{ddb: db}
	msg := SQSPayload{CouncilID: "offline", PDFURL: "https://www.mairie-begles.fr/app/uploads/source.pdf"}
	t.Setenv("DOCUMENT_AUTHORIZATION", "council")
	t.Setenv("AWS_LAMBDA_FUNCTION_NAME", "isolated-test")
	t.Setenv("DOCUMENT_API_COUNCIL", msg.CouncilID)
	db.council["expected_pdf_ids"] = &types.AttributeValueMemberL{Value: []types.AttributeValue{&types.AttributeValueMemberS{Value: "source.pdf"}}}
	require.False(t, h.approvedSource(t.Context(), msg, pdf))
	db.council["approved_pdf_sha256"] = &types.AttributeValueMemberM{Value: map[string]types.AttributeValue{msg.PDFURL: &types.AttributeValueMemberS{Value: digest(pdf)}}}
	require.False(t, h.approvedSource(t.Context(), msg, []byte("changed")))
	previous := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = previous })
	var extracts, counts, reviews int
	http.DefaultTransport = workerMigrationTransport(func(req *http.Request) (*http.Response, error) {
		body := string(pdf)
		deadline, _ := req.Context().Deadline()
		switch {
		case req.Method == "GET":
			require.Equal(t, msg.PDFURL, req.URL.String())
		case strings.HasSuffix(req.URL.Path, ":countTokens"):
			body = `{"totalTokens":9200}`
		case req.URL.Host == "fixture.invalid":
			extracts++
			var request struct {
				Config struct {
					Schema json.RawMessage `json:"responseSchema"`
				} `json:"generationConfig"`
			}
			require.NoError(t, json.NewDecoder(req.Body).Decode(&request))
			want, e := json.Marshal(draftSchema())
			require.NoError(t, e)
			require.JSONEq(t, string(want), string(request.Config.Schema))
			body = fmt.Sprintf(`{"responseId":"fixture","modelVersion":%q,"candidates":[{"finishReason":"STOP","content":{"parts":[{"text":%q}]}}]}`, factCheckModel(), candidate)
		case req.URL.String() == solURL+"/input_tokens":
			counts++
			require.InDelta(t, 45, time.Until(deadline).Seconds(), 1)
			body = `{"input_tokens":10000}`
		case req.URL.String() == solURL:
			reviews++
			raw, e := io.ReadAll(req.Body)
			require.NoError(t, e)
			require.Contains(t, string(raw), "proposal")
			reply := verdict
			if reviews == 1 {
				reply = negative
			} else {
				require.True(t, db.rechecked)
				require.Contains(t, string(raw), fix.Label)
				require.NotContains(t, string(raw), r.Title)
			}
			require.True(t, db.reserved)
			require.InDelta(t, 210, time.Until(deadline).Seconds(), 1)
			body = fmt.Sprintf(`{"id":"fixture","status":"completed","model":%q,"service_tier":"default","store":false,"reasoning":{"effort":"medium"},"usage":{"input_tokens":10000,"output_tokens":500,"total_tokens":10500},"output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}]}`, solModel, reply)
		default:
			t.Fatal("unexpected endpoint")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	short, cancel := context.WithTimeout(t.Context(), 220*time.Second)
	defer cancel()
	require.ErrorContains(t, h.processPDF(short, msg, h.reviewPDF), "insufficient time")
	require.False(t, db.reserved)
	require.Zero(t, counts)
	ctx, stop := context.WithTimeout(t.Context(), 480*time.Second)
	defer stop()
	require.ErrorIs(t, h.processPDF(ctx, msg, h.reviewPDF), errResume)
	require.Zero(t, db.processed)
	require.False(t, db.rechecked)
	if !approve {
		require.NoError(t, h.processPDF(ctx, msg, h.reviewPDF))
		require.Zero(t, db.processed)
		require.Empty(t, db.delibs)
		require.True(t, db.rechecked)
		require.NoError(t, h.processPDF(ctx, msg, h.reviewPDF))
		require.Equal(t, []int{1, 2, 2}, []int{extracts, counts, reviews})
		return
	}
	interrupted := errors.New("interrupted before final record")
	err = h.processPDF(ctx, msg, func(ctx context.Context, msg SQSPayload) (*GeminiResult, []byte, error) {
		result, data, err := h.reviewPDF(ctx, msg)
		require.NoError(t, err)
		require.True(t, result.SourceFacts.Reviewed())
		require.Equal(t, fix.Label, result.Title)
		return nil, data, interrupted
	})
	require.ErrorIs(t, err, interrupted)
	require.Zero(t, db.processed)
	payload, err := json.Marshal(msg)
	require.NoError(t, err)
	reply, err := h.HandleRequest(ctx, events.SQSEvent{Records: []events.SQSMessage{{MessageId: "test", Body: string(payload)}}})
	require.NoError(t, err)
	require.Empty(t, reply.BatchItemFailures)
	require.Equal(t, 1, db.processed)
	require.Equal(t, []int{1, 2, 2}, []int{extracts, counts, reviews})
	// Only synthetic DynamoDB items cross the module boundary.
	dir := t.TempDir()
	row, err := attributevalue.MarshalMapJSON(db.delibs["source.pdf"])
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "row"), row, 0600))
	runOfflineModules(t, dir)
}

func runOfflineModules(t *testing.T, dir string) {
	t.Helper()
	for _, mod := range []string{"validator", "publisher", "notifier"} {
		cmd := exec.CommandContext(t.Context(), "go", "-C", "../"+mod, "test", "-count=1", "-run", "^TestOfflineCanonicalPipeline$", "-v", ".")
		cmd.Env = append(os.Environ(), "WDC_SIMULATION_DIR="+dir, "GOPROXY=off", "AWS_EC2_METADATA_DISABLED=true", "AWS_LAMBDA_FUNCTION_NAME=", "API_COUNCIL_MICRO_USD=", "OPENAI_API_KEY=", "GEMINI_API_KEY=")
		output, e := cmd.CombinedOutput()
		require.NoError(t, e, string(output))
		require.Contains(t, string(output), "--- PASS: TestOfflineCanonicalPipeline")
		if mod == "validator" {
			t.Log(string(output))
		}
	}

}

func TestSolFullDocumentLimit(t *testing.T) {
	for input, want := range map[int]int{0: 0, 12000: 8192, 12001: 12288, 60001: 12288, 200000: 12288, 200001: 0} {
		require.Equal(t, want, solOutputLimit(input))
	}
	require.Equal(t, 635440, solReservation(200000, solOutputLimit(200000)))
}

func TestSolCorrectionReservation(t *testing.T) {
	t.Setenv("COUNCILS_TABLE", "test")
	t.Setenv("API_COUNCIL_MICRO_USD", "238960")
	db := &solTestDB{concurrentMockDDB: newConcurrentMock(1), t: t}
	s := pdfSession{db: db, document: true, msg: SQSPayload{CouncilID: "offline", owner: "test", PDFURL: "https://example.invalid/a.pdf"}}
	reserve := func(id string) error { return s.reserveSol(t.Context(), id, 119480) }
	require.NoError(t, reserve("first"))
	require.Error(t, reserve("lost"))
	s.Sol = []solReceipt{{ResponseID: "fixture", Request: "first"}}
	require.Error(t, reserve("drift"))
	s.Corrected = json.RawMessage(`{"revision":2}`)
	s.RevisionOf = digest([]byte(s.Sol[0].Text))
	require.Error(t, reserve("first"))
	require.False(t, db.rechecked)
	require.NoError(t, reserve("second"))
	require.True(t, db.rechecked)
	require.Error(t, reserve("third"))
}
