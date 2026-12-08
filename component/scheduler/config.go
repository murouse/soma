package scheduler

import (
	"fmt"
	"log/slog"

	"github.com/go-co-op/gocron/v2"
	"go.opentelemetry.io/otel/metric"
)

type Config struct {
	Jobs              []Job
	SchedulerOptions  []gocron.SchedulerOption
	GlobalJobOptions  []gocron.JobOption
	LoggingJobEnabled bool         // логировать старт, завершение и ошибки задач
	Logger            *slog.Logger // nil — slog.Default()
	// MeterProvider — метрики задач (soma.scheduler.job.*); nil — без них.
	// Точка входа подставляет провайдер из soma.WithMetrics.
	MeterProvider metric.MeterProvider
}

type Job struct {
	Definition gocron.JobDefinition
	Task       gocron.Task
	Options    []gocron.JobOption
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

func WithJobs(jobs ...Job) Option {
	return func(config *Config) error {
		config.Jobs = append(config.Jobs, jobs...)
		return nil
	}
}

func WithSchedulerOptions(opts ...gocron.SchedulerOption) Option {
	return func(config *Config) error {
		config.SchedulerOptions = append(config.SchedulerOptions, opts...)
		return nil
	}
}

func WithLogger(logger *slog.Logger) Option {
	return func(config *Config) error {
		config.Logger = logger
		return nil
	}
}

// WithGlobalJobOptions задает опции для всех задач. Используйте ее вместо gocron.WithGlobalJobOptions:
// та перезаписывается встроенными опциями логирования.
func WithGlobalJobOptions(opts ...gocron.JobOption) Option {
	return func(config *Config) error {
		config.GlobalJobOptions = append(config.GlobalJobOptions, opts...)
		return nil
	}
}

func WithLoggingJobEnabled(enabled bool) Option {
	return func(config *Config) error {
		config.LoggingJobEnabled = enabled
		return nil
	}
}

// WithMeterProvider включает метрики задач. Через soma.WithMetrics задавать не нужно — точка входа
// подставит провайдер сама.
func WithMeterProvider(provider metric.MeterProvider) Option {
	return func(config *Config) error {
		config.MeterProvider = provider
		return nil
	}
}
