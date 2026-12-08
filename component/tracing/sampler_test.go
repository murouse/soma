package tracing

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestSampler(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	tracer := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(newSampler(1)),
		sdktrace.WithSpanProcessor(recorder),
	).Tracer("test")
	ctx := context.Background()

	// Клиентский спан без родителя (запрос фоновой задачи) не пишется.
	_, orphan := tracer.Start(ctx, "orphan query", trace.WithSpanKind(trace.SpanKindClient))
	orphan.End()

	// Тот же клиентский спан внутри запроса — пишется вместе с ним.
	reqCtx, request := tracer.Start(ctx, "request", trace.WithSpanKind(trace.SpanKindServer))
	_, query := tracer.Start(reqCtx, "query", trace.WithSpanKind(trace.SpanKindClient))
	query.End()
	request.End()

	var names []string
	for _, span := range recorder.Ended() {
		names = append(names, span.Name())
	}
	assert.ElementsMatch(t, []string{"request", "query"}, names)
}
