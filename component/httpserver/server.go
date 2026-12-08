package httpserver

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"

	"github.com/murouse/golgi/attr"
	"github.com/murouse/soma/accessor/middleware/httpmiddleware"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

type Server struct {
	cfg      *Config
	logger   *slog.Logger
	server   *http.Server
	listener net.Listener
}

func New(cfg *Config) *Server {
	logger := cmp.Or(cfg.Logger, slog.Default()).With(attr.Component(cfg.Name))

	handler := cfg.Handler
	for _, middleware := range slices.Backward(cfg.Middlewares) {
		handler = middleware(handler)
	}

	// Встроенные middleware снаружи пользовательских: их паники и статусы тоже попадают в лог.
	mw := httpmiddleware.NewManager(logger)
	handler = mw.LoggingAttrsMiddleware(mw.LoggingMiddleware(mw.RecoveryMiddleware(handler)))

	// Метрики и трейсы — снаружи всего: 500 после паники тоже попадает в счетчики и спан. Health-проверки,
	// как и в логах, не считаем: их частота задается балансировщиком, а не нагрузкой.
	if cfg.MeterProvider != nil || cfg.TracerProvider != nil {
		handler = instrument(handler, cfg)
	}

	return &Server{
		cfg:    cfg,
		logger: logger,
		server: &http.Server{
			Handler:           handler,
			TLSConfig:         cfg.TLSConfig,
			ReadTimeout:       cfg.ReadTimeout,
			ReadHeaderTimeout: cfg.ReadHeaderTimeout,
			WriteTimeout:      cfg.WriteTimeout,
			IdleTimeout:       cfg.IdleTimeout,
			MaxHeaderBytes:    cfg.MaxHeaderBytes,
		},
	}
}

func (s *Server) Name() string {
	return s.cfg.Name
}

// Prepare занимает порт: если он занят, приложение упадет до старта остальных процессов.
func (s *Server) Prepare(ctx context.Context) error {
	address := net.JoinHostPort(s.cfg.Host, strconv.Itoa(s.cfg.Port))
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", address)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}

	s.listener = listener
	return nil
}

// Addr возвращает фактический адрес после Prepare (полезно при порте 0).
func (s *Server) Addr() net.Addr {
	return s.listener.Addr()
}

func (s *Server) Run(ctx context.Context) error {
	s.logger.InfoContext(ctx, "serving http", slog.String("addr", s.Addr().String()))

	var err error
	if s.server.TLSConfig != nil {
		// Пустые пути: сертификаты берутся из TLSConfig.
		err = s.server.ServeTLS(s.listener, "", "")
	} else {
		err = s.server.Serve(s.listener)
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}

	return nil
}

// Shutdown закрывает листенер и ждет завершения активных запросов. Ожидание ограничено
// переданным ctx и, если задан, ShutdownTimeout. Если запросы не успели завершиться,
// соединения закрываются принудительно.
func (s *Server) Shutdown(ctx context.Context) error {
	if s.cfg.ShutdownTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.cfg.ShutdownTimeout)
		defer cancel()
	}

	var errs []error
	if err := s.server.Shutdown(ctx); err != nil {
		s.logger.WarnContext(ctx, "graceful shutdown failed, forcing close", attr.Error(err))
		errs = append(errs, fmt.Errorf("shutdown server: %w", err), s.server.Close())
	}

	// Если Run не успел вызвать Serve, http.Server не знает о листенере — закрываем сами.
	if err := s.listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		errs = append(errs, fmt.Errorf("close listener: %w", err))
	}

	return errors.Join(errs...)
}

// instrument оборачивает хендлер otelhttp. Метка server — имя компонента (grpc-gateway, grpc-connect, …):
// иначе их запросы не различить; имя спана — «<server> <метод>», путь — в атрибутах (в нем бывают id).
func instrument(handler http.Handler, cfg *Config) http.Handler {
	inner, server := handler, attribute.String("server", cfg.Name)
	labeled := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if labeler, ok := otelhttp.LabelerFromContext(r.Context()); ok {
			labeler.Add(server)
		}
		inner.ServeHTTP(w, r)
	})

	return otelhttp.NewHandler(labeled, cfg.Name,
		otelhttp.WithMeterProvider(cmp.Or[metric.MeterProvider](cfg.MeterProvider, metricnoop.NewMeterProvider())),
		otelhttp.WithTracerProvider(cmp.Or[trace.TracerProvider](cfg.TracerProvider, tracenoop.NewTracerProvider())),
		otelhttp.WithSpanNameFormatter(func(operation string, r *http.Request) string {
			return operation + " " + r.Method
		}),
		otelhttp.WithFilter(func(r *http.Request) bool {
			return r.URL.Path != "/healthz" && r.URL.Path != "/readyz"
		}),
	)
}
