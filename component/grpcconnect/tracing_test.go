package grpcconnect

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/murouse/soma/component/grpcserver"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

// Запрос через шлюз — один трейс: HTTP-спан шлюза → клиентский спан вызова → серверный спан RPC.
func TestServer_Tracing(t *testing.T) {
	ctx := context.Background()
	logger := slog.New(slog.DiscardHandler)

	otel.SetTextMapPropagator(propagation.TraceContext{})
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))

	grpcCfg, err := grpcserver.DefaultWith(
		grpcserver.WithPort(0),
		grpcserver.WithServices(echo{}),
		grpcserver.WithTracerProvider(provider),
		grpcserver.WithLogger(logger),
	)
	require.NoError(t, err)
	grpcSrv := grpcserver.New(grpcCfg)
	require.NoError(t, grpcSrv.Prepare(ctx))
	go func() { _ = grpcSrv.Run(ctx) }()
	defer func() { assert.NoError(t, grpcSrv.Shutdown(ctx)) }()

	cfg, err := DefaultWith(WithPort(0), WithLogger(logger))
	require.NoError(t, err)
	cfg.TracerProvider = provider
	grpcTarget := net.JoinHostPort("localhost", strconv.Itoa(grpcSrv.Addr().(*net.TCPAddr).Port))
	s := New(cfg, grpcSrv, grpcTarget)
	require.NoError(t, s.Prepare(ctx))
	go func() { _ = s.Run(ctx) }()
	defer func() { assert.NoError(t, s.Shutdown(ctx)) }()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+s.Addr().String()+"/"+echoService+"/Echo", strings.NewReader(`"hello"`))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var gateway, client, server sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		switch {
		case span.SpanKind() == trace.SpanKindServer && span.Name() == "grpc-connect POST":
			gateway = span
		case span.SpanKind() == trace.SpanKindClient:
			client = span
		case span.SpanKind() == trace.SpanKindServer && span.Name() == echoService+"/Echo":
			server = span
		}
	}
	require.NotNil(t, gateway, "http span of gateway")
	require.NotNil(t, client, "client span of upstream call")
	require.NotNil(t, server, "server span of rpc")

	assert.Equal(t, gateway.SpanContext().TraceID(), server.SpanContext().TraceID())
	assert.Equal(t, gateway.SpanContext().SpanID(), client.Parent().SpanID())
	assert.Equal(t, client.SpanContext().SpanID(), server.Parent().SpanID())
}
