package scheduler

import (
	"context"
	"testing"
	"time"

	"github.com/go-co-op/gocron/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestMonitor(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	m, err := newMonitor(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	require.NoError(t, err)

	start := time.Now()
	m.IncrementJob(uuid.New(), "cleaner", nil, gocron.Success)
	m.IncrementJob(uuid.New(), "cleaner", nil, gocron.Skip)
	m.RecordJobTimingWithStatus(start, start.Add(2*time.Second), uuid.New(), "cleaner", nil, gocron.Success, nil)

	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(context.Background(), &rm))
	require.Len(t, rm.ScopeMetrics, 1)

	byName := map[string]metricdata.Aggregation{}
	for _, metric := range rm.ScopeMetrics[0].Metrics {
		byName[metric.Name] = metric.Data
	}

	runs, ok := byName["soma.scheduler.job.runs"].(metricdata.Sum[int64])
	require.True(t, ok)
	require.Len(t, runs.DataPoints, 2) // success и skip — разные ряды

	duration, ok := byName["soma.scheduler.job.duration"].(metricdata.Histogram[float64])
	require.True(t, ok)
	require.Len(t, duration.DataPoints, 1)
	point := duration.DataPoints[0]
	require.InDelta(t, 2.0, point.Sum, 1e-9)
	status, _ := point.Attributes.Value(attribute.Key("status"))
	require.Equal(t, "success", status.AsString())
}
