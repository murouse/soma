package soma

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/murouse/soma/component/grpcconnect"
	"github.com/murouse/soma/component/grpcgateway"
	"github.com/murouse/soma/component/grpcserver"
	"github.com/murouse/soma/component/httpserver"
	"github.com/murouse/soma/component/metrics"
	"github.com/murouse/soma/component/profiler"
	"github.com/murouse/soma/component/scheduler"
	"github.com/murouse/soma/component/tracing"
)

type EntrypointConfig struct {
	scheduler       *scheduler.Config
	grpcServer      *grpcserver.Config
	grpcGateway     *grpcgateway.Config
	grpcConnect     *grpcconnect.Config
	profiler        *profiler.Config
	metrics         *metrics.Config
	tracing         *tracing.Config
	httpServers     []*httpserver.Config
	customProcesses []Process // процессы, добавляемые пользователем через WithProcesses
	prepareTimeout  time.Duration
	shutdownDelay   time.Duration
	shutdownTimeout time.Duration
	closeTimeout    time.Duration
	closures        []func() error
	logger          *slog.Logger // nil — slog.Default()
}

// ErrGatewayRequiresGRPCServer возвращается, если gRPC-Gateway включен без gRPC-сервера.
var ErrGatewayRequiresGRPCServer = errors.New("grpc gateway requires grpc server: add WithGRPCServer")

// ErrConnectRequiresGRPCServer возвращается, если Connect-шлюз включен без gRPC-сервера.
var ErrConnectRequiresGRPCServer = errors.New("grpc connect requires grpc server: add WithGRPCServer")

func (c *EntrypointConfig) Validate() error {
	if c.grpcServer == nil && c.grpcGateway != nil {
		return ErrGatewayRequiresGRPCServer
	}
	if c.grpcServer == nil && c.grpcConnect != nil {
		return ErrConnectRequiresGRPCServer
	}

	return nil
}

func (c *EntrypointConfig) Apply(opts ...EntrypointOption) error {
	for _, opt := range opts {
		if err := opt(c); err != nil {
			return fmt.Errorf("apply option: %w", err)
		}
	}

	return nil
}

// inheritLogger передает логгер точки входа компонентам, у которых нет собственного.
// Без логгера точки входа компоненты сами берут slog.Default().
func (c *EntrypointConfig) inheritLogger() {
	if c.logger == nil {
		return
	}

	if c.scheduler != nil {
		c.scheduler.Logger = cmp.Or(c.scheduler.Logger, c.logger)
	}
	if c.grpcServer != nil {
		c.grpcServer.Logger = cmp.Or(c.grpcServer.Logger, c.logger)
	}
	if c.grpcGateway != nil {
		c.grpcGateway.Logger = cmp.Or(c.grpcGateway.Logger, c.logger)
	}
	if c.grpcConnect != nil {
		c.grpcConnect.Logger = cmp.Or(c.grpcConnect.Logger, c.logger)
	}
	if c.profiler != nil {
		c.profiler.Logger = cmp.Or(c.profiler.Logger, c.logger)
	}
	if c.metrics != nil {
		c.metrics.Logger = cmp.Or(c.metrics.Logger, c.logger)
	}
	if c.tracing != nil {
		c.tracing.Logger = cmp.Or(c.tracing.Logger, c.logger)
	}
	for _, httpServer := range c.httpServers {
		httpServer.Logger = cmp.Or(httpServer.Logger, c.logger)
	}
}

// inheritMeterProvider передает провайдер метрик компонентам, у которых нет собственного.
// Профайлер и сам сервер метрик не инструментируются.
func (c *EntrypointConfig) inheritMeterProvider(provider metric.MeterProvider) {
	if c.scheduler != nil && c.scheduler.MeterProvider == nil {
		c.scheduler.MeterProvider = provider
	}
	if c.grpcServer != nil && c.grpcServer.MeterProvider == nil {
		c.grpcServer.MeterProvider = provider
	}
	if c.grpcGateway != nil && c.grpcGateway.MeterProvider == nil {
		c.grpcGateway.MeterProvider = provider
	}
	if c.grpcConnect != nil && c.grpcConnect.MeterProvider == nil {
		c.grpcConnect.MeterProvider = provider
	}
	for _, httpServer := range c.httpServers {
		if httpServer.MeterProvider == nil {
			httpServer.MeterProvider = provider
		}
	}
}

// inheritTracerProvider передает провайдер трейсов компонентам, у которых нет собственного.
// Планировщик спанов не пишет: задача — не запрос, ее запросы в базы без корня не записываются (см. tracing).
func (c *EntrypointConfig) inheritTracerProvider(provider trace.TracerProvider) {
	if c.grpcServer != nil && c.grpcServer.TracerProvider == nil {
		c.grpcServer.TracerProvider = provider
	}
	if c.grpcGateway != nil && c.grpcGateway.TracerProvider == nil {
		c.grpcGateway.TracerProvider = provider
	}
	if c.grpcConnect != nil && c.grpcConnect.TracerProvider == nil {
		c.grpcConnect.TracerProvider = provider
	}
	for _, httpServer := range c.httpServers {
		if httpServer.TracerProvider == nil {
			httpServer.TracerProvider = provider
		}
	}
}

type EntrypointOption func(*EntrypointConfig) error

// WithLogger задает логгер точки входа. Компоненты без собственного логгера наследуют его.
func WithLogger(logger *slog.Logger) EntrypointOption {
	return func(e *EntrypointConfig) error {
		e.logger = logger
		return nil
	}
}

// WithProcesses регистрирует пользовательские фоновые процессы, реализующие интерфейс Process.
func WithProcesses(processes ...Process) EntrypointOption {
	return func(cfg *EntrypointConfig) error {
		cfg.customProcesses = append(cfg.customProcesses, processes...)
		return nil
	}
}

// WithPrepareTimeout задает максимальное время на выполнение фазы инициализации Prepare для всех компонентов.
func WithPrepareTimeout(prepareTimeout time.Duration) EntrypointOption {
	return func(cfg *EntrypointConfig) error {
		cfg.prepareTimeout = prepareTimeout
		return nil
	}
}

// WithShutdownDelay задает паузу между Drain (health переходит в NOT_SERVING) и Shutdown.
// За это время балансировщик (например, Kubernetes) перестает слать трафик на экземпляр,
// и остановка проходит без ошибок у клиентов.
func WithShutdownDelay(shutdownDelay time.Duration) EntrypointOption {
	return func(cfg *EntrypointConfig) error {
		cfg.shutdownDelay = shutdownDelay
		return nil
	}
}

// WithShutdownTimeout задает максимальное время на остановку процессов: Shutdown всех процессов
// и ожидание завершения их Run.
func WithShutdownTimeout(shutdownTimeout time.Duration) EntrypointOption {
	return func(cfg *EntrypointConfig) error {
		cfg.shutdownTimeout = shutdownTimeout
		return nil
	}
}

// WithCloseTimeout задает максимальное время на закрытие ресурсов из WithClosers.
// Отсчитывается отдельно от WithShutdownTimeout, после остановки процессов.
func WithCloseTimeout(closeTimeout time.Duration) EntrypointOption {
	return func(cfg *EntrypointConfig) error {
		cfg.closeTimeout = closeTimeout
		return nil
	}
}

// WithClosers регистрирует ресурсы (бд, брокеры, соединения), которые должны быть закрыты после остановки серверов.
func WithClosers(closers ...io.Closer) EntrypointOption {
	return func(cfg *EntrypointConfig) error {
		for _, closer := range closers {
			cfg.closures = append(cfg.closures, closer.Close)
		}
		return nil
	}
}

// WithScheduler активирует и настраивает планировщик задач gocron на основе переданных опций.
func WithScheduler(opts ...scheduler.Option) EntrypointOption {
	return func(c *EntrypointConfig) error {
		cfg, err := scheduler.DefaultWith(opts...)
		if err != nil {
			return fmt.Errorf("scheduler: %w", err)
		}
		c.scheduler = cfg
		return nil
	}
}

// WithGRPCServer активирует и настраивает основной gRPC-сервер приложения.
func WithGRPCServer(opts ...grpcserver.Option) EntrypointOption {
	return func(c *EntrypointConfig) error {
		cfg, err := grpcserver.DefaultWith(opts...)
		if err != nil {
			return fmt.Errorf("grpc server: %w", err)
		}
		c.grpcServer = cfg
		return nil
	}
}

// WithGRPCGateway активирует HTTP-шлюз для проксирования REST-запросов в gRPC-сервисы. Требует наличия
// gRPC-сервера и подхватывает те его сервисы, которые реализуют grpcgateway.Service.
func WithGRPCGateway(opts ...grpcgateway.Option) EntrypointOption {
	return func(c *EntrypointConfig) error {
		cfg, err := grpcgateway.DefaultWith(opts...)
		if err != nil {
			return fmt.Errorf("grpc gateway: %w", err)
		}
		c.grpcGateway = cfg
		return nil
	}
}

// WithGRPCConnect активирует Connect-шлюз (Connect, gRPC-Web, gRPC) для проксирования запросов
// в gRPC-сервисы. Требует наличия gRPC-сервера и подхватывает все его сервисы, кроме служебных.
func WithGRPCConnect(opts ...grpcconnect.Option) EntrypointOption {
	return func(c *EntrypointConfig) error {
		cfg, err := grpcconnect.DefaultWith(opts...)
		if err != nil {
			return fmt.Errorf("grpc connect: %w", err)
		}
		c.grpcConnect = cfg
		return nil
	}
}

// WithProfiler активирует служебный HTTP-сервер со стандартными эндпоинтами pprof для профилирования.
func WithProfiler(opts ...profiler.Option) EntrypointOption {
	return func(c *EntrypointConfig) error {
		cfg, err := profiler.DefaultWith(opts...)
		if err != nil {
			return fmt.Errorf("profiler: %w", err)
		}
		c.profiler = cfg
		return nil
	}
}

// WithHTTPServer добавляет экземпляр кастомного HTTP-сервера с заданным обработчиком и портом.
func WithHTTPServer(handler http.Handler, port int, opts ...httpserver.Option) EntrypointOption {
	return func(c *EntrypointConfig) error {
		cfg, err := httpserver.DefaultWith(port, handler, opts...)
		if err != nil {
			return fmt.Errorf("http server: %w", err)
		}
		c.httpServers = append(c.httpServers, cfg)
		return nil
	}
}

// WithMetrics включает метрики OpenTelemetry с отдачей в формате Prometheus на отдельном порту
// (по умолчанию :1484/metrics). gRPC-сервер, шлюзы, HTTP-серверы и планировщик получают провайдер
// автоматически; он же становится глобальным (otel.SetMeterProvider) — библиотеки (pgx, redis) и
// бизнес-метрики приложения берут его через otel.Meter(...).
func WithMetrics(opts ...metrics.Option) EntrypointOption {
	return func(c *EntrypointConfig) error {
		cfg, err := metrics.DefaultWith(opts...)
		if err != nil {
			return fmt.Errorf("metrics: %w", err)
		}
		c.metrics = cfg
		return nil
	}
}

// WithTracing включает трейсы OpenTelemetry с отправкой по OTLP/gRPC (по умолчанию localhost:4317 или
// OTEL_EXPORTER_OTLP_ENDPOINT). gRPC-сервер, шлюзы и HTTP-серверы получают провайдер автоматически, шлюзы
// передают контекст трейса в gRPC-сервер; провайдер и пропагатор W3C (traceparent) становятся глобальными —
// библиотеки (otelpgx, redisotel, otelhttp у клиентов) пишут спаны в тот же трейс.
func WithTracing(opts ...tracing.Option) EntrypointOption {
	return func(c *EntrypointConfig) error {
		cfg, err := tracing.DefaultWith(opts...)
		if err != nil {
			return fmt.Errorf("tracing: %w", err)
		}
		c.tracing = cfg
		return nil
	}
}
