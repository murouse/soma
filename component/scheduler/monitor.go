package scheduler

import (
	"context"
	"fmt"
	"time"

	"github.com/go-co-op/gocron/v2"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const meterName = "github.com/murouse/soma/component/scheduler"

// monitor пишет запуски и длительность задач в метрики. В Prometheus:
// soma_scheduler_job_runs_total{job_name,status} и soma_scheduler_job_duration_seconds{job_name,status},
// status — success | fail, у счетчика еще skip | singleton_rescheduled.
type monitor struct {
	runs     metric.Int64Counter
	duration metric.Float64Histogram
}

var _ gocron.MonitorStatus = (*monitor)(nil)

func newMonitor(provider metric.MeterProvider) (*monitor, error) {
	meter := provider.Meter(meterName)

	runs, err := meter.Int64Counter("soma.scheduler.job.runs",
		metric.WithDescription("Запуски задач планировщика по итогу."),
		metric.WithUnit("{run}"),
	)
	if err != nil {
		return nil, fmt.Errorf("runs counter: %w", err)
	}

	duration, err := meter.Float64Histogram("soma.scheduler.job.duration",
		metric.WithDescription("Длительность выполнения задач планировщика."),
		metric.WithUnit("s"),
	)
	if err != nil {
		return nil, fmt.Errorf("duration histogram: %w", err)
	}

	return &monitor{runs: runs, duration: duration}, nil
}

func (m *monitor) IncrementJob(_ uuid.UUID, name string, _ []string, status gocron.JobStatus) {
	m.runs.Add(context.Background(), 1, metric.WithAttributes(jobAttrs(name, status)...))
}

// RecordJobTiming не используется: длительность со статусом пишет RecordJobTimingWithStatus.
func (m *monitor) RecordJobTiming(time.Time, time.Time, uuid.UUID, string, []string) {}

func (m *monitor) RecordJobTimingWithStatus(start, end time.Time, _ uuid.UUID, name string, _ []string, status gocron.JobStatus, _ error) {
	m.duration.Record(context.Background(), end.Sub(start).Seconds(), metric.WithAttributes(jobAttrs(name, status)...))
}

func jobAttrs(name string, status gocron.JobStatus) []attribute.KeyValue {
	return []attribute.KeyValue{
		attribute.String("job_name", name), // не job: ее ставит сборщик (имя сервиса в scrape-конфиге)
		attribute.String("status", string(status)),
	}
}
