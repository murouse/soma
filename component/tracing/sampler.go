package tracing

import (
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// newSampler: у запроса решение принимает корень (доля SampleRatio), дочерние спаны его наследуют.
// Корневые клиентские спаны (запрос в базу, redis, HTTP наружу без входящего запроса — фоновые задачи,
// опросы outbox) не пишутся: иначе каждый такой запрос — отдельный трейс из одного спана, и они тонут в шуме.
func newSampler(ratio float64) sdktrace.Sampler {
	return sdktrace.ParentBased(orphanClientDropper{next: sdktrace.TraceIDRatioBased(ratio)})
}

type orphanClientDropper struct {
	next sdktrace.Sampler
}

func (s orphanClientDropper) ShouldSample(p sdktrace.SamplingParameters) sdktrace.SamplingResult {
	if p.Kind == trace.SpanKindClient {
		return sdktrace.SamplingResult{
			Decision:   sdktrace.Drop,
			Tracestate: trace.SpanContextFromContext(p.ParentContext).TraceState(),
		}
	}
	return s.next.ShouldSample(p)
}

func (s orphanClientDropper) Description() string {
	return "OrphanClientDropper{" + s.next.Description() + "}"
}
