// Package tracing — трейсы OpenTelemetry с отправкой по OTLP/gRPC (Jaeger, Tempo, VictoriaTraces, Collector).
//
// Provider собирает TracerProvider, его получают остальные компоненты soma и библиотеки через
// otel.GetTracerProvider. Процесс ничего не слушает: Shutdown дописывает накопленные спаны.
package tracing

import (
	"context"
	"fmt"
	"slices"

	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
	"go.opentelemetry.io/otel/trace"
)

type Provider struct {
	provider *sdktrace.TracerProvider
}

// New создает экспортер и провайдер. Соединение с коллектором ленивое: недоступный коллектор не мешает
// старту, спаны копятся в пачке и отбрасываются, если отправить не удалось.
func New(ctx context.Context, cfg *Config) (*Provider, error) {
	exporter, err := otlptracegrpc.New(ctx, cfg.ExporterOptions...)
	if err != nil {
		return nil, fmt.Errorf("new otlp exporter: %w", err)
	}

	attrs := slices.Clone(cfg.ResourceAttributes)
	if cfg.ServiceName != "" {
		attrs = append(attrs, semconv.ServiceName(cfg.ServiceName))
	}
	res, err := resource.Merge(resource.Default(), resource.NewSchemaless(attrs...))
	if err != nil {
		return nil, fmt.Errorf("merge resource: %w", err)
	}

	options := append([]sdktrace.TracerProviderOption{
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(newSampler(cfg.SampleRatio)),
	}, cfg.ProviderOptions...)

	return &Provider{provider: sdktrace.NewTracerProvider(options...)}, nil
}

func (p *Provider) Name() string {
	return "tracing"
}

// TracerProvider — провайдер, через который компоненты и приложение создают спаны.
func (p *Provider) TracerProvider() trace.TracerProvider {
	return p.provider
}

func (p *Provider) Prepare(context.Context) error {
	return nil
}

// Run ждет остановки: работа провайдера — в фоне пачками.
func (p *Provider) Run(ctx context.Context) error {
	<-ctx.Done()
	return nil
}

// Shutdown отправляет оставшиеся спаны. Процесс регистрируется первым и останавливается последним:
// спаны остановки остальных тоже уходят.
func (p *Provider) Shutdown(ctx context.Context) error {
	if err := p.provider.Shutdown(ctx); err != nil {
		return fmt.Errorf("shutdown tracer provider: %w", err)
	}
	return nil
}
