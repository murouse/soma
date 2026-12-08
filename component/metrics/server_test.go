package metrics_test

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/murouse/soma/component/httpserver"
	"github.com/murouse/soma/component/metrics"
	"github.com/stretchr/testify/require"
)

// Запрос к инструментированному HTTP-серверу виден в /metrics вместе с метриками Go runtime.
func TestServer_Metrics(t *testing.T) {
	ctx := context.Background()

	cfg, err := metrics.DefaultWith(metrics.WithHost("127.0.0.1"), metrics.WithPort(0))
	require.NoError(t, err)
	server, err := metrics.New(cfg)
	require.NoError(t, err)
	require.NoError(t, server.Prepare(ctx))
	go func() { _ = server.Run(ctx) }()
	t.Cleanup(func() { _ = server.Shutdown(ctx) })

	app, err := httpserver.NewDefaultWith(0, http.NotFoundHandler(),
		httpserver.WithHost("127.0.0.1"),
		httpserver.WithMeterProvider(server.MeterProvider()),
	)
	require.NoError(t, err)
	require.NoError(t, app.Prepare(ctx))
	go func() { _ = app.Run(ctx) }()
	t.Cleanup(func() { _ = app.Shutdown(ctx) })

	_ = get(t, "http://"+app.Addr().String()+"/missing")
	body := get(t, "http://"+server.Addr().String()+"/metrics")

	require.Contains(t, body, "http_server_request_duration_seconds_count{")
	require.Contains(t, body, `http_response_status_code="404"`)
	require.Contains(t, body, `server="http-server"`)
	require.Contains(t, body, "go_goroutines ")
}

func get(t *testing.T, url string) string {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	require.NoError(t, err)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	return string(body)
}
