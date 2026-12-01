package main

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type inventoryHTTPTraceKey struct{}

type inventoryHTTPTrace struct {
	start                                        time.Time
	dispatch, connect, wrote, firstByte, bodyEnd atomic.Int64
	alpn                                         atomic.Pointer[string]
}

// Store nanoseconds + 1 so an absent event remains distinguishable from an
// event recorded within the first millisecond. Callbacks can arrive on other goroutines.
func (t *inventoryHTTPTrace) mark(dst *atomic.Int64) {
	dst.CompareAndSwap(0, int64(time.Since(t.start))+1)
}

func traceInventoryHTTP(ctx context.Context) (context.Context, *inventoryHTTPTrace) {
	t := &inventoryHTTPTrace{start: time.Now()}
	ctx = context.WithValue(ctx, inventoryHTTPTraceKey{}, t)
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		TLSHandshakeDone: func(s tls.ConnectionState, err error) {
			if err == nil && (s.NegotiatedProtocol == "http/1.1" || s.NegotiatedProtocol == "h2") {
				t.alpn.Store(new(s.NegotiatedProtocol))
			}
		},
		GotConn: func(httptrace.GotConnInfo) { t.mark(&t.connect) },
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				t.mark(&t.wrote)
			}
		},
		GotFirstResponseByte: func() { t.mark(&t.firstByte) },
	}), t
}

type inventoryTimingTransport struct{ http.RoundTripper }

func (tr inventoryTimingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	t, _ := r.Context().Value(inventoryHTTPTraceKey{}).(*inventoryHTTPTrace)
	if t != nil {
		t.mark(&t.dispatch)
	}
	resp, err := tr.RoundTripper.RoundTrip(r)
	if t != nil && resp != nil && resp.Body != nil {
		resp.Body = measuredInventoryBody{ReadCloser: resp.Body, trace: t}
	}
	return resp, err
}

type measuredInventoryBody struct {
	io.ReadCloser
	trace *inventoryHTTPTrace
}

func (b measuredInventoryBody) Read(buf []byte) (int, error) {
	n, err := b.ReadCloser.Read(buf)
	if err == io.EOF {
		b.trace.mark(&b.trace.bodyEnd)
	}
	return n, err
}

func (t *inventoryHTTPTrace) addTo(row map[string]any, duration time.Duration) {
	if p := t.alpn.Load(); p != nil {
		row["alpn"] = *p
	}
	put := func(name string, from, to int64) {
		if from != 0 && to >= from {
			row[name] = time.Duration(to - from).Milliseconds()
		}
	}
	dispatch, connected, written, first, end := t.dispatch.Load(), t.connect.Load(), t.wrote.Load(), t.firstByte.Load(), t.bodyEnd.Load()
	put("sdk_before_dispatch_ms", 1, dispatch)
	put("connection_ready_ms", dispatch, connected)
	put("request_write_ms", connected, written)
	put("wait_first_response_byte_ms", written, first)
	put("response_read_ms", first, end)
	put("sdk_after_body_ms", end, int64(duration)+1)
}

func inventoryTimeoutScope(ctx context.Context) string {
	cause := context.Cause(ctx)
	switch {
	case errors.Is(cause, errInventoryCallDeadline):
		return "call"
	case errors.Is(cause, errInventoryDocumentDeadline):
		return "document"
	case errors.Is(cause, errInventoryLotDeadline):
		return "lot"
	case errors.Is(cause, context.DeadlineExceeded):
		return "parent_deadline"
	case errors.Is(cause, context.Canceled):
		return "canceled"
	default:
		return ""
	}
}

func TestInventoryTimingIntervals(t *testing.T) {
	trace := &inventoryHTTPTrace{}
	trace.dispatch.Store(int64(3*time.Millisecond) + 1)
	trace.connect.Store(int64(11*time.Millisecond) + 1)
	trace.wrote.Store(int64(19*time.Millisecond) + 1)
	trace.firstByte.Store(int64(100*time.Millisecond) + 1)
	trace.bodyEnd.Store(int64(120*time.Millisecond) + 1)
	row := map[string]any{}
	trace.addTo(row, 125*time.Millisecond)
	require.Equal(t, map[string]any{
		"sdk_before_dispatch_ms": int64(3), "connection_ready_ms": int64(8), "request_write_ms": int64(8),
		"wait_first_response_byte_ms": int64(81), "response_read_ms": int64(20), "sdk_after_body_ms": int64(5),
	}, row)
	trace.firstByte.Store(0)
	trace.bodyEnd.Store(0)
	row = map[string]any{}
	trace.addTo(row, 150*time.Millisecond)
	require.NotContains(t, row, "wait_first_response_byte_ms")
	require.NotContains(t, row, "response_read_ms")
}

func TestInventoryTimingTransportOffline(t *testing.T) {
	ctx, trace := traceInventoryHTTP(context.Background())
	tr := inventoryTimingTransport{workerMigrationTransport(func(r *http.Request) (*http.Response, error) {
		hooks := httptrace.ContextClientTrace(r.Context())
		hooks.TLSHandshakeDone(tls.ConnectionState{NegotiatedProtocol: "http/1.1"}, nil)
		hooks.GotConn(httptrace.GotConnInfo{})
		hooks.WroteRequest(httptrace.WroteRequestInfo{})
		hooks.GotFirstResponseByte()
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://example.invalid", nil)
	require.NoError(t, err)
	resp, err := tr.RoundTrip(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	got, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	require.JSONEq(t, "{}", string(got))
	row := map[string]any{}
	trace.addTo(row, time.Since(trace.start))
	require.Equal(t, "http/1.1", row["alpn"])
	require.Contains(t, row, "response_read_ms")
}

func TestInventoryTimingTimeoutScopes(t *testing.T) {
	for _, tc := range []struct {
		want  string
		cause error
	}{
		{"call", errInventoryCallDeadline}, {"document", errInventoryDocumentDeadline},
		{"lot", errInventoryLotDeadline}, {"parent_deadline", context.DeadlineExceeded},
	} {
		t.Run(tc.want, func(t *testing.T) {
			ctx, cancel := context.WithTimeoutCause(context.Background(), time.Millisecond, tc.cause)
			defer cancel()
			<-ctx.Done()
			require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
			require.Equal(t, tc.want, inventoryTimeoutScope(ctx))
		})
	}
}
