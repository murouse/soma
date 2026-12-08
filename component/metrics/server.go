// Package metrics — метрики OpenTelemetry с отдачей в формате Prometheus.
//
// Server собирает MeterProvider (его получают остальные компоненты soma и библиотеки через
// otel.GetMeterProvider) и отдает накопленное по HTTP на отдельном порту — по умолчанию
// :1484/metrics. Наружу этот порт не публикуется: его опрашивает сборщик (Prometheus,
// VictoriaMetrics) из той же сети.
package metrics

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"

	"github.com/murouse/soma/component/httpserver"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
)

// Server представляет собой HTTP-сервер метрик и владеет MeterProvider.
type Server struct {
	cfg        *Config
	provider   *sdkmetric.MeterProvider
	registry   *prometheus.Registry
	httpServer *httpserver.Server
}

// New собирает MeterProvider с экспортером Prometheus. Реестр — свой, а не глобальный
// prometheus.DefaultRegisterer: в /metrics попадает только то, что прошло через soma.
// Метрики Go runtime и процесса — стандартными коллекторами Prometheus (go_*, process_*).
func New(cfg *Config) (*Server, error) {
	registry := prometheus.NewRegistry()
	registry.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	exporter, err := otelprom.New(append([]otelprom.Option{otelprom.WithRegisterer(registry)}, cfg.ExporterOptions...)...)
	if err != nil {
		return nil, fmt.Errorf("new prometheus exporter: %w", err)
	}

	return &Server{
		cfg:      cfg,
		provider: sdkmetric.NewMeterProvider(append([]sdkmetric.Option{sdkmetric.WithReader(exporter)}, cfg.ProviderOptions...)...),
		registry: registry,
	}, nil
}

func (s *Server) Name() string {
	return "metrics"
}

// MeterProvider — провайдер, через который компоненты и приложение создают свои инструменты.
func (s *Server) MeterProvider() metric.MeterProvider {
	return s.provider
}

func (s *Server) Prepare(ctx context.Context) error {
	mux := http.NewServeMux()
	mux.Handle(s.cfg.Path, promhttp.HandlerFor(s.registry, promhttp.HandlerOpts{}))

	var err error
	s.httpServer, err = httpserver.NewDefaultWith(s.cfg.Port, mux,
		httpserver.WithName(s.Name()),
		httpserver.WithLogger(s.cfg.Logger),
		httpserver.WithHost(s.cfg.Host),
		httpserver.WithShutdownTimeout(s.cfg.ShutdownTimeout),
	)
	if err != nil {
		return fmt.Errorf("new http server: %w", err)
	}

	if err = s.httpServer.Prepare(ctx); err != nil {
		return fmt.Errorf("prepare http server: %w", err)
	}

	return nil
}

// Addr возвращает фактический адрес после Prepare (полезно при порте 0).
func (s *Server) Addr() net.Addr {
	return s.httpServer.Addr()
}

func (s *Server) Run(ctx context.Context) error {
	return s.httpServer.Run(ctx)
}

// Shutdown останавливает HTTP-сервер и MeterProvider. Процесс метрик регистрируется первым и
// останавливается последним: пока остальные дорабатывают, сборщик еще может их опросить.
func (s *Server) Shutdown(ctx context.Context) error {
	var errs []error
	if s.httpServer != nil {
		errs = append(errs, s.httpServer.Shutdown(ctx))
	}
	if err := s.provider.Shutdown(ctx); err != nil {
		errs = append(errs, fmt.Errorf("shutdown meter provider: %w", err))
	}
	return errors.Join(errs...)
}
