package tracing

import (
	"fmt"
	"log/slog"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

type Config struct {
	// ServiceName — service.name в трейсах (имя сервиса в Jaeger); пустое — OTEL_SERVICE_NAME или имя бинаря.
	ServiceName string
	// ResourceAttributes — атрибуты сервиса у всех спанов: контур (deployment.environment.name), версия.
	ResourceAttributes []attribute.KeyValue
	// SampleRatio — доля записываемых трейсов, 0..1. Решение принимается у корня и наследуется (ParentBased).
	SampleRatio float64
	// ExporterOptions — опции OTLP/gRPC: адрес коллектора (WithEndpoint), TLS. Без адреса —
	// OTEL_EXPORTER_OTLP_ENDPOINT или localhost:4317.
	ExporterOptions []otlptracegrpc.Option
	// ProviderOptions — опции TracerProvider; применяются после встроенных (свой WithSampler заменит встроенный).
	ProviderOptions []sdktrace.TracerProviderOption
	Logger          *slog.Logger // nil — slog.Default()
}

func (c *Config) Apply(opts ...Option) error {
	for _, opt := range opts {
		if err := opt(c); err != nil {
			return fmt.Errorf("apply option: %w", err)
		}
	}

	return nil
}

type Option func(*Config) error

func WithServiceName(name string) Option {
	return func(c *Config) error {
		c.ServiceName = name
		return nil
	}
}

func WithResourceAttributes(attrs ...attribute.KeyValue) Option {
	return func(c *Config) error {
		c.ResourceAttributes = append(c.ResourceAttributes, attrs...)
		return nil
	}
}

func WithSampleRatio(ratio float64) Option {
	return func(c *Config) error {
		c.SampleRatio = ratio
		return nil
	}
}

func WithExporterOptions(opts ...otlptracegrpc.Option) Option {
	return func(c *Config) error {
		c.ExporterOptions = append(c.ExporterOptions, opts...)
		return nil
	}
}

func WithProviderOptions(opts ...sdktrace.TracerProviderOption) Option {
	return func(c *Config) error {
		c.ProviderOptions = append(c.ProviderOptions, opts...)
		return nil
	}
}

func WithLogger(logger *slog.Logger) Option {
	return func(c *Config) error {
		c.Logger = logger
		return nil
	}
}
