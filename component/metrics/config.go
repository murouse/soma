package metrics

import (
	"fmt"
	"log/slog"
	"time"

	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
)

type Config struct {
	Host            string // пустой — слушать на всех интерфейсах: сборщик ходит из соседнего контейнера
	Port            int
	Path            string
	ShutdownTimeout time.Duration
	// ProviderOptions — опции MeterProvider: ресурс (service.name), views (свои границы гистограмм).
	ProviderOptions []sdkmetric.Option
	// ExporterOptions — опции экспортера Prometheus: префикс имен (WithNamespace) и т.п.
	ExporterOptions []otelprom.Option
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

func WithHost(host string) Option {
	return func(c *Config) error {
		c.Host = host
		return nil
	}
}

func WithPort(port int) Option {
	return func(c *Config) error {
		c.Port = port
		return nil
	}
}

func WithPath(path string) Option {
	return func(c *Config) error {
		c.Path = path
		return nil
	}
}

func WithShutdownTimeout(shutdownTimeout time.Duration) Option {
	return func(c *Config) error {
		c.ShutdownTimeout = shutdownTimeout
		return nil
	}
}

func WithProviderOptions(opts ...sdkmetric.Option) Option {
	return func(c *Config) error {
		c.ProviderOptions = append(c.ProviderOptions, opts...)
		return nil
	}
}

func WithExporterOptions(opts ...otelprom.Option) Option {
	return func(c *Config) error {
		c.ExporterOptions = append(c.ExporterOptions, opts...)
		return nil
	}
}

func WithLogger(logger *slog.Logger) Option {
	return func(c *Config) error {
		c.Logger = logger
		return nil
	}
}
