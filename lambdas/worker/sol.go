package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/watchdog/shared"
	"google.golang.org/genai"
)

const solModel = "gpt-6.2-sol"
const solURL = "https://api.openai.com/v1/responses"

const (
	solCountTimeout  = 45 * time.Second
	solReviewTimeout = 210 * time.Second
	solSaveMargin    = 20 * time.Second
)

// Keep the full PDF, including images, below the short-context tariff
// even with pre-count headroom. Zero means no generation.
func solOutputLimit(input int) int {
	switch {
	case input <= 0 || input > 200000:
		return 0
	case input > 12000:
		return 12288
	default:
		return 8192
	}
}

// Standard short context, conservative cache writes. Amounts in micro-USD.
// Reserve headroom for 4000 input and 256 output tokens, as in the bench.
func solReservation(input, limit int) int {
	// At most $2.50/M input (including short writes), $10/M output.
	// Round up the input half micro-dollar, never round down.
	return ((input+4000)*5+1)/2 + (limit+256)*10
}

// Translate only the subset actually used. Optional fields become required
// nullable fields. Never silently discard a new constraint from the common schema.
func strictShape(schema *genai.Schema) (map[string]any, error) {
	raw, e := json.Marshal(schema)
	var node map[string]any
	if e != nil || json.Unmarshal(raw, &node) != nil || !closeShape(node, false) {
		return nil, errFactCheckReview
	}
	return node, nil
}
func closeShape(n map[string]any, optional bool) bool {
	for key := range n {
		if !slices.Contains([]string{"type", "properties", "items", "required", "enum", "format"}, key) {
			return false
		}
	}
	if f, ok := n["format"]; ok && f != "enum" {
		return false
	}
	delete(n, "format")
	if n == nil {
		return false
	}
	typ, _ := n["type"].(string)
	typ = strings.ToLower(typ)
	n["type"] = typ
	if optional {
		n["type"] = []string{typ, "null"}
		if choices, ok := n["enum"].([]any); ok {
			n["enum"] = append(choices, nil)
		}
	}
	switch typ {
	case "object":
		props, _ := n["properties"].(map[string]any)
		required, _ := n["required"].([]any)
		for _, name := range required {
			k, ok := name.(string)
			if !ok || props[k] == nil {
				return false
			}
		}
		var keys []string
		for k, v := range props {
			child, _ := v.(map[string]any)
			if !closeShape(child, !slices.Contains(required, any(k))) {
				return false
			}
			keys = append(keys, k)
		}
		slices.Sort(keys)
		n["additionalProperties"], n["required"] = false, keys
		return len(keys) > 0
	case "array":
		child, _ := n["items"].(map[string]any)
		return closeShape(child, false)
	case "integer", "boolean", "number", "string":
		return true
	}
	return false
}

func solBody(q documentRequest) (map[string]any, error) {
	shape, e := strictShape(q.Schema)
	if e != nil {
		return nil, e
	}
	content := []any{map[string]any{"type": "input_file", "filename": "source.pdf", "detail": "high", "file_data": "data:application/pdf;base64," + base64.StdEncoding.EncodeToString(q.PDF)}, map[string]any{"type": "input_text", "text": q.Prompt}}
	return map[string]any{"model": solModel, "reasoning": map[string]string{"effort": "medium"}, "input": []any{map[string]any{"role": "user", "content": content}}, "text": map[string]any{"format": map[string]any{"name": "review", "type": "json_schema", "strict": true, "schema": shape}}}, nil
}

// No redirects, SDK retries, provider error bodies or request data in logs.
func solPost(ctx context.Context, client *http.Client, path string, body []byte, dst any) error {
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, solURL+path, bytes.NewReader(body))
	if e != nil {
		return errFactCheckReview
	}
	req.Header.Set("Authorization", "Bearer "+os.Getenv("OPENAI_API_KEY"))
	req.Header.Set("Content-Type", "application/json")
	r, e := client.Do(req)
	if e != nil {
		return fmt.Errorf("Sol headers: %s", solTransportCause(e))
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("Sol HTTP %d", r.StatusCode)
	}
	raw, e := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if e != nil {
		return fmt.Errorf("%w: Sol body: %s", errFactCheckIncomplete, solTransportCause(e))
	}
	if len(raw) >= 2<<20 || !shared.UniqueJSONKeys(string(raw)) || json.Unmarshal(raw, dst) != nil {
		return errFactCheckIncomplete
	}
	return nil
}

// Classify errors without including URLs, headers, or provider bodies.
func solTransportCause(err error) string {
	var network net.Error
	var tlsVerification *tls.CertificateVerificationError
	switch {
	case errors.Is(err, context.Canceled):
		return "context canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline exceeded"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection reset"
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "unexpected EOF"
	case errors.As(err, &tlsVerification):
		return "TLS certificate"
	case errors.As(err, &network) && network.Timeout():
		return "network timeout"
	default:
		return "transport error"
	}
}

type solResponse struct {
	ID, Model, Status string
	Store             *bool
	Tier              string `json:"service_tier"`
	Error             any
	Incomplete        any `json:"incomplete_details"`
	Reasoning         struct{ Effort string }
	Output            []struct {
		Type, Status, Role string
		Content            []struct{ Type, Text string }
	}
	Usage struct {
		Input   int `json:"input_tokens"`
		Output  int `json:"output_tokens"`
		Total   int `json:"total_tokens"`
		Details struct {
			Writes struct {
				Long int `json:"ttl_12h_tokens"`
			} `json:"cache_write_tokens_details"`
		} `json:"input_tokens_details"`
		Generated struct {
			Reasoning int `json:"reasoning_tokens"`
		} `json:"output_tokens_details"`
	}
}

func (r solResponse) message(count, limit int) (string, error) {
	u := r.Usage
	if r.ID == "" || r.Model != solModel || r.Status != "completed" || r.Error != nil || r.Incomplete != nil || r.Store == nil || *r.Store || (r.Tier != "default" && r.Tier != "standard") || r.Reasoning.Effort != "medium" || u.Input != count || count < 1 || u.Output < 1 || u.Output > limit || u.Generated.Reasoning < 0 || u.Generated.Reasoning > u.Output || u.Total != count+u.Output || u.Details.Writes.Long != 0 {
		return "", errFactCheckIncomplete
	}
	var text string
	for _, m := range r.Output {
		if m.Type == "reasoning" {
			continue
		}
		if text != "" || m.Type != "message" || m.Role != "assistant" || m.Status != "completed" || len(m.Content) != 1 || m.Content[0].Type != "output_text" || m.Content[0].Text == "" {
			return "", errFactCheckIncomplete
		}
		text = m.Content[0].Text
	}
	if text == "" {
		return "", errFactCheckIncomplete
	}
	return text, nil
}

// Survives private checkpoint expiry and concurrent SQS deliveries. A lost
// response or failed save consumes the reservation, never another generation.
func (s *pdfSession) budget() *shared.CouncilBudget {
	if s == nil || (os.Getenv("API_COUNCIL_MICRO_USD") == "" && os.Getenv("AWS_LAMBDA_FUNCTION_NAME") == "" && !s.document) {
		return nil
	}
	return &shared.CouncilBudget{DB: s.db, Table: os.Getenv("COUNCILS_TABLE"), Council: s.msg.CouncilID, Document: digest([]byte(deliberationID(s.msg.PDFURL) + "|" + s.PDFSHA256)), Hold: reviewHoldField(s.msg), Owner: s.msg.owner}
}

func (s *pdfSession) reserveSol(ctx context.Context, id string, amount int) error {
	b := s.budget()
	b.LegacyRequest = id
	stage := "pdf_verify"
	// Only a saved correction can consume one additional reservation.
	// A redelivery, changed prompt or lost response is not a correction.
	if len(s.Sol) != 0 || len(s.Corrected) != 0 {
		if len(s.Sol) != 1 || s.Sol[0].ResponseID == "" || s.Sol[0].Request == id || len(s.Corrected) == 0 || len(s.Added) != 0 || s.RevisionOf != digest([]byte(s.Sol[0].Text)) {
			return inventoryHold("no eligible corrected revision")
		}
		stage = "pdf_recheck"
	}
	if err := b.Reserve(ctx, stage, amount); err != nil {
		return inventoryHold("Sol reservation uncertain or denied")
	}
	return nil
}

type solReceipt struct {
	Request, Revision, Text, ResponseID string
	Input, Output, Reasoning            int
}

func (s *pdfSession) solReviewer() documentReviewer {
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(ctx context.Context, q documentRequest) (documentReply, error) {
		var empty documentReply
		if !s.document || s.db == nil || s.msg.owner == "" || len(s.Calls) == 0 || time.Now().Unix() >= s.expires || q.Model != solModel || q.Revision == "" || digest(q.PDF) != s.PDFSHA256 || (!s.authorized && !approvedDocument(q.PDF)) {
			return empty, errFactCheckReview
		}
		body, e := solBody(q)
		if e != nil {
			return empty, e
		}
		raw, e := json.Marshal(body)
		if e != nil {
			return empty, errFactCheckReview
		}
		id := digest(raw)
		for _, old := range s.Sol {
			if old.Request == id && old.Revision == q.Revision && old.ResponseID != "" {
				if s.RevisionOf != "" && digest([]byte(old.Text)) == s.RevisionOf {
					return empty, inventoryHold("stale correction receipt")
				}
				return documentReply{Model: solModel, Revision: q.Revision, JSON: old.Text, Complete: true}, nil
			}
		}
		deadline, bounded := ctx.Deadline()
		if bounded && time.Until(deadline) < solReviewTimeout+solSaveMargin {
			return empty, fmt.Errorf("insufficient time for Sol review")
		}
		if os.Getenv("OPENAI_API_KEY") == "" || shared.CouncilLimit() == 0 || len(s.Sol) >= 2 {
			return empty, errFactCheckReview
		}
		var count struct {
			Input int `json:"input_tokens"`
		}
		countCtx, cancel := context.WithTimeout(ctx, solCountTimeout)
		e = solPost(countCtx, client, "/input_tokens", raw, &count)
		cancel()
		if e != nil {
			return empty, e
		}
		limit := solOutputLimit(count.Input)
		if limit == 0 {
			return empty, inventoryHold("Sol pre-count out of range")
		}
		body["max_output_tokens"], body["store"], body["service_tier"] = limit, false, "default"
		raw, e = json.Marshal(body)
		if e != nil {
			return empty, errFactCheckReview
		}
		// Leave the parent context alive for the checkpoint even after a long response.
		reserveCtx := ctx
		if bounded {
			reserveCtx, cancel = context.WithDeadline(ctx, deadline.Add(-solReviewTimeout-solSaveMargin))
			defer cancel()
		}
		if reserveCtx.Err() != nil {
			return empty, fmt.Errorf("insufficient time after Sol pre-count")
		}
		if e = s.reserveSol(reserveCtx, id, solReservation(count.Input, limit)); e != nil {
			return empty, e
		}
		var resp solResponse
		reviewCtx, cancel := context.WithTimeout(ctx, solReviewTimeout)
		e = solPost(reviewCtx, client, "", raw, &resp)
		cancel()
		if e != nil {
			return empty, inventoryHold("Sol response unavailable after reservation: " + e.Error())
		}
		text, e := resp.message(count.Input, limit)
		if e != nil {
			return empty, e
		}
		s.Sol = append(s.Sol, solReceipt{id, q.Revision, text, resp.ID, count.Input, resp.Usage.Output, resp.Usage.Generated.Reasoning})
		if e = s.save(ctx); e != nil {
			return empty, e
		}
		return documentReply{Model: q.Model, Revision: q.Revision, JSON: text, Complete: true}, nil
	}
}
