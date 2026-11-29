package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/genai"
)

var errEmptyComparisonResponse = errors.New("SDK returned no response")

// The original error remains available through Unwrap. SDK messages and
// response bodies may include credentials or document content.
type comparisonCallError struct {
	class string
	cause error
}

func (e *comparisonCallError) Error() string { return "comparison stopped: " + e.class }
func (e *comparisonCallError) Unwrap() error { return e.cause }

func recordComparisonError(row map[string]any, dispatch extractionDispatch, err error) error {
	if err == nil {
		err = errEmptyComparisonResponse
	}
	status := dispatch.status
	api, apiErr := errors.AsType[genai.APIError](err)
	if ptr, ok := errors.AsType[*genai.APIError](err); !apiErr && ok && ptr != nil {
		api, apiErr = *ptr, true
	}
	if apiErr {
		row["api_code"] = api.Code
		if status == 0 {
			status = api.Code
		}
		recordComparisonAPIStatus(row, api)
	}
	if status != 0 {
		row["http_status"] = status
	}
	root := err
	for next := errors.Unwrap(root); next != nil; next = errors.Unwrap(root) {
		root = next
	}
	row["error_type"] = fmt.Sprintf("%T", root)
	if syntax, ok := errors.AsType[*json.SyntaxError](err); ok {
		row["json_error_offset"] = syntax.Offset
	}
	class := comparisonErrorClass(dispatch, status, err)
	if class == "network" || class == "timeout" {
		if reason := comparisonNetworkReason(err); reason != "" {
			row["network_reason"] = reason
		}
	}
	row["error_class"] = class
	return &comparisonCallError{class: class, cause: err}
}

func comparisonErrorClass(dispatch extractionDispatch, status int, err error) string {
	switch {
	case status == http.StatusBadRequest:
		return "api_bad_request"
	case status == http.StatusUnauthorized:
		return "api_unauthenticated"
	case status == http.StatusPaymentRequired:
		return "api_payment_required"
	case status == http.StatusForbidden:
		return "api_forbidden"
	case status == http.StatusTooManyRequests:
		return "api_rate_limited"
	case status >= 500:
		return "api_server_error"
	case status >= 300:
		return "api_rejected"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errEmptyComparisonResponse):
		return "empty_response"
	case errors.Is(err, errComparisonEndpoint), !dispatch.used:
		return "client_configuration"
	}
	if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
		return "timeout"
	}
	if status > 0 {
		return "invalid_response"
	}
	return "network"
}

func comparisonNetworkReason(err error) string {
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection_refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection_reset"
	case errors.Is(err, syscall.EPIPE):
		return "broken_pipe"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "network_unreachable"
	case errors.Is(err, syscall.EPERM), errors.Is(err, syscall.EACCES):
		return "network_access_denied"
	case errors.Is(err, syscall.ETIMEDOUT), errors.Is(err, context.DeadlineExceeded):
		return "deadline_exceeded"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "connection_closed"
	}
	if e, ok := errors.AsType[*net.DNSError](err); ok {
		if e.IsNotFound {
			return "dns_not_found"
		}
		return "dns_failure"
	}
	if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		return "tls_certificate_verification"
	}
	if _, ok := errors.AsType[x509.UnknownAuthorityError](err); ok {
		return "tls_unknown_authority"
	}
	if _, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return "tls_record_invalid"
	}
	return ""
}

func recordComparisonAPIStatus(row map[string]any, api genai.APIError) {
	switch api.Status {
	case "CANCELLED", "UNKNOWN", "INVALID_ARGUMENT", "DEADLINE_EXCEEDED", "NOT_FOUND",
		"ALREADY_EXISTS", "PERMISSION_DENIED", "RESOURCE_EXHAUSTED", "FAILED_PRECONDITION",
		"ABORTED", "OUT_OF_RANGE", "UNIMPLEMENTED", "INTERNAL", "UNAVAILABLE", "DATA_LOSS", "UNAUTHENTICATED":
		row["api_status"] = api.Status
	}
	for _, detail := range api.Details {
		if detail["@type"] != "type.googleapis.com/google.rpc.ErrorInfo" {
			continue
		}
		switch detail["reason"] {
		case "API_KEY_INVALID", "API_KEY_EXPIRED", "API_KEY_SERVICE_BLOCKED", "API_KEY_IP_ADDRESS_BLOCKED",
			"API_KEY_HTTP_REFERRER_BLOCKED", "BILLING_DISABLED", "CONSUMER_INVALID", "SERVICE_DISABLED",
			"RATE_LIMIT_EXCEEDED", "QUOTA_EXCEEDED":
			row["api_reason"] = detail["reason"]
			return
		}
	}
}

func TestExtractionComparisonFailureDiagnostics(t *testing.T) {
	const key = "fixture-key-do-not-log"
	const privateText = "sensitive text returned by the server"
	arm := extractionArms[0]
	underlyingNetwork := &net.OpError{Op: "write", Net: "tcp", Err: &os.SyscallError{Syscall: "write", Err: syscall.ECONNRESET}}
	underlyingDNS := &net.DNSError{Err: privateText, Name: key, IsNotFound: true}
	for _, tc := range []struct {
		name, class, apiStatus, reason string
		status                         int
		body                           string
		readErr, transportErr          error
	}{
		{name: "400", status: 400, apiStatus: "INVALID_ARGUMENT", class: "api_bad_request"},
		{name: "401", status: 401, apiStatus: "UNAUTHENTICATED", class: "api_unauthenticated"},
		{name: "402", status: 402, apiStatus: "FAILED_PRECONDITION", class: "api_payment_required"},
		{name: "403 with billing reason", status: 403, apiStatus: "PERMISSION_DENIED", class: "api_forbidden", reason: "BILLING_DISABLED"},
		{name: "429", status: 429, apiStatus: "RESOURCE_EXHAUSTED", class: "api_rate_limited"},
		{name: "500", status: 500, apiStatus: "INTERNAL", class: "api_server_error"},
		{name: "403 body cannot be read", status: 403, class: "api_forbidden", readErr: io.ErrUnexpectedEOF},
		{name: "network reset", class: "network", reason: "connection_reset", transportErr: underlyingNetwork},
		{name: "dns", class: "network", reason: "dns_not_found", transportErr: underlyingDNS},
		{name: "timeout", class: "timeout", reason: "deadline_exceeded", transportErr: context.DeadlineExceeded},
		{name: "empty 200 response", status: 200, class: "empty_generation"},
		{name: "malformed HTTP response", status: 200, body: `{` + privateText, class: "invalid_response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var wireCalls int
			gate := extractionTransport{next: workerMigrationTransport(func(req *http.Request) (*http.Response, error) {
				wireCalls++
				require.Equal(t, key, req.Header.Get("x-goog-api-key"))
				if tc.transportErr != nil {
					return nil, tc.transportErr
				}
				if tc.readErr != nil {
					return &http.Response{StatusCode: tc.status, Body: failingComparisonBody{tc.readErr}}, nil
				}
				body := tc.body
				if tc.apiStatus != "" {
					body = fmt.Sprintf(`{"error":{"code":%d,"status":%q,"message":%q,"details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":%q,"metadata":{"secret":%q}}]}}`,
						tc.status, tc.apiStatus, privateText+" "+key, tc.reason, key)
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {"application/json"}},
					Body: io.NopCloser(strings.NewReader(body))}, nil
			})}
			ctx := context.Background()
			client, err := genai.NewClient(ctx, &genai.ClientConfig{APIKey: key, Backend: genai.BackendGeminiAPI,
				HTTPOptions: genai.HTTPOptions{APIVersion: "v1beta", BaseURL: "https://" + comparisonHost},
				HTTPClient:  &http.Client{Transport: &gate}})
			require.NoError(t, err)
			var log strings.Builder
			ledger := extractionLedger{now: time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC)}
			doc := comparisonDocument{pilotDocument: pilotDocument{ID: "fixture"}, pdf: []byte("%PDF-fixture")}
			err = runExtractionComparisonCall(ctx, json.NewEncoder(&log), &ledger, &gate, client, arm, doc)
			require.Error(t, err)
			require.NotContains(t, err.Error(), privateText)
			require.NotContains(t, err.Error(), key)
			if tc.transportErr != nil {
				require.ErrorIs(t, err, tc.transportErr)
			}
			if tc.readErr != nil {
				require.ErrorIs(t, err, tc.readErr)
			}
			if tc.apiStatus != "" {
				api, ok := errors.AsType[genai.APIError](err)
				require.True(t, ok)
				require.Equal(t, tc.apiStatus, api.Status)
			}
			if tc.name == "malformed HTTP response" {
				_, ok := errors.AsType[*json.SyntaxError](err)
				require.True(t, ok)
			}
			lines := strings.Split(strings.TrimSpace(log.String()), "\n")
			require.Len(t, lines, 2)
			require.NotContains(t, log.String(), privateText)
			require.NotContains(t, log.String(), key)
			var row map[string]any
			require.NoError(t, json.Unmarshal([]byte(lines[1]), &row))
			require.Equal(t, tc.class, row["error_class"])
			if tc.status != 0 {
				require.EqualValues(t, tc.status, row["http_status"])
			} else {
				require.NotContains(t, row, "http_status")
			}
			if tc.apiStatus != "" {
				require.Equal(t, tc.apiStatus, row["api_status"])
				require.EqualValues(t, tc.status, row["api_code"])
			}
			if tc.reason != "" {
				field := "network_reason"
				if tc.apiStatus != "" {
					field = "api_reason"
				}
				require.Equal(t, tc.reason, row[field])
			}
			require.ErrorContains(t, runExtractionComparisonCall(ctx, json.NewEncoder(&log), &ledger, &gate, client, arm, doc),
				"previous usage unavailable")
			require.Equal(t, 1, wireCalls)
			require.Equal(t, 1, ledger.calls)
			require.Zero(t, ledger.spent, "no amount is settled without usage")
			require.Positive(t, ledger.reserved)
		})
	}
}

type failingComparisonBody struct{ err error }

func (b failingComparisonBody) Read([]byte) (int, error) { return 0, b.err }
func (b failingComparisonBody) Close() error             { return nil }

func TestExtractionComparisonRejectsUnexpectedEndpoint(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "https://forbidden.invalid/v1beta/models/model:generateContent", nil)
	require.NoError(t, err)
	gate := extractionTransport{}
	_, err = gate.RoundTrip(req)
	row := make(map[string]any)
	err = recordComparisonError(row, gate.extractionDispatch, err)
	require.ErrorIs(t, err, errComparisonEndpoint)
	require.Equal(t, "client_configuration", row["error_class"])
	require.NotContains(t, row, "http_status")
}

func TestExtractionComparisonDiscardsUnrecognizedAPIStrings(t *testing.T) {
	row := make(map[string]any)
	api := &genai.APIError{Code: 403, Status: "FAKE_STATUS_PRIVATE", Message: "FAKE_MESSAGE_PRIVATE",
		Details: []map[string]any{{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": "FAKE_REASON_PRIVATE"}}}
	err := recordComparisonError(row, extractionDispatch{used: true}, fmt.Errorf("wrap: %w", api))
	require.ErrorIs(t, err, api)
	text, err := json.Marshal(row)
	require.NoError(t, err)
	require.NotContains(t, string(text), "PRIVATE")
	require.EqualValues(t, 403, row["http_status"])
}

func TestExtractionComparisonTLSNegotiatesHTTP1(t *testing.T) {
	type receivedRequest struct {
		ALPN, Protocol, Method, Body string
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "unreadable fixture body", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(receivedRequest{
			ALPN: r.TLS.NegotiatedProtocol, Protocol: r.Proto, Method: r.Method, Body: string(body),
		})
	})
	listener := &extractionTestListener{incoming: make(chan net.Conn), closed: make(chan struct{})}
	server := &httptest.Server{
		Listener:    listener,
		Config:      &http.Server{Handler: handler},
		EnableHTTP2: true,
		TLS:         &tls.Config{NextProtos: []string{"h2", "http/1.1"}},
	}
	server.StartTLS()
	t.Cleanup(server.Close)

	transport := newExtractionComparisonHTTPTransport()
	t.Cleanup(transport.CloseIdleConnections)
	require.Nil(t, transport.Proxy)
	require.True(t, transport.DisableKeepAlives)
	require.Equal(t, []string{"http/1.1"}, transport.TLSClientConfig.NextProtos)
	transport.TLSClientConfig.RootCAs = server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		conn, err := listener.dial(ctx, network, addr)
		if err == nil {
			// Close the raw pipe before httptest waits on TLS close alerts.
			t.Cleanup(func() { _ = conn.Close() })
		}
		return conn, err
	}
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	for i := 0; i < 2; i++ {
		var negotiated string
		var reused bool
		ctx := httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
			TLSHandshakeDone: func(state tls.ConnectionState, err error) {
				if err == nil {
					negotiated = state.NegotiatedProtocol
				}
			},
			GotConn: func(info httptrace.GotConnInfo) { reused = info.Reused },
		})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, strings.NewReader("fixture"))
		require.NoError(t, err)
		response, err := client.Do(req)
		require.NoError(t, err, "TLS negotiated %q", negotiated)
		var received receivedRequest
		err = json.NewDecoder(response.Body).Decode(&received)
		require.NoError(t, response.Body.Close())
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, response.StatusCode)
		require.Equal(t, "HTTP/1.1", response.Proto)
		require.Equal(t, "http/1.1", negotiated)
		require.False(t, reused)
		require.Equal(t, receivedRequest{ALPN: "http/1.1", Protocol: "HTTP/1.1", Method: "POST", Body: "fixture"}, received)
	}
}

// Use real Go TLS and HTTP on an in-memory pipe. The regression also runs in
// sandboxes where binding even a loopback port is disallowed.
type extractionTestListener struct {
	incoming chan net.Conn
	closed   chan struct{}
	once     sync.Once
}

func (l *extractionTestListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.incoming:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *extractionTestListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (*extractionTestListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 443}
}

func (l *extractionTestListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	var err error
	select {
	case l.incoming <- server:
		return client, nil
	case <-l.closed:
		err = net.ErrClosed
	case <-ctx.Done():
		err = ctx.Err()
	}
	client.Close()
	server.Close()
	return nil, err
}
