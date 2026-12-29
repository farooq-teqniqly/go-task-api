package main

import (
	"runtime"
	"runtime/debug"
	"slices"
	"testing"
	"time"

	"github.com/getsentry/sentry-go"
)

func TestStartSampler_Running_RecordsGaugesAndPausesUntilStopped(t *testing.T) {
	t.Parallel()
	ctx, client, transport := contextWithProductionSentry(t)
	stop := startSampler(ctx, time.Millisecond, func() int32 { return 3 })
	t.Cleanup(stop)

	// Each collection pauses at least once, so the sampler has pauses to report.
	deadline := time.Now().Add(5 * time.Second)
	for len(metricsNamed(client, transport, "runtime.gc_pause")) == 0 && time.Now().Before(deadline) {
		runtime.GC()
		time.Sleep(5 * time.Millisecond)
	}
	stop()

	tests := []struct {
		name  string
		kind  sentry.MetricType
		unit  string
		check func(float64) bool
	}{
		{name: "db.pool.acquired_connections", kind: sentry.MetricTypeGauge, check: func(v float64) bool { return v == 3 }},
		{name: "runtime.memory_bytes", kind: sentry.MetricTypeGauge, unit: sentry.UnitByte, check: func(v float64) bool { return v > 0 }},
		{name: "runtime.goroutines", kind: sentry.MetricTypeGauge, check: func(v float64) bool { return v >= 1 }},
		{name: "runtime.gc_pause", kind: sentry.MetricTypeDistribution, unit: sentry.UnitMillisecond, check: func(v float64) bool { return v >= 0 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			found := metricsNamed(client, transport, tt.name)
			if len(found) == 0 {
				t.Fatal("not recorded")
			}
			value, _ := found[0].Value.Float64()
			if found[0].Type != tt.kind || found[0].Unit != tt.unit || !tt.check(value) {
				t.Errorf("metric = %s %v %q", found[0].Type, value, found[0].Unit)
			}
		})
	}

	before := len(metricsNamed(client, transport, "runtime.goroutines"))
	time.Sleep(20 * time.Millisecond)
	if after := len(metricsNamed(client, transport, "runtime.goroutines")); after != before {
		t.Errorf("recorded %d more samples after stop", after-before)
	}
}

func TestNewPauses_SinceTheLastSample_ReturnsEachOnce(t *testing.T) {
	t.Parallel()

	// Pause is most recent first, as debug.ReadGCStats returns it.
	recent := []time.Duration{3, 2, 1}
	tests := []struct {
		name  string
		total int64
		last  int64
		want  []time.Duration
	}{
		{name: "no collection", total: 5, last: 5},
		{name: "one", total: 5, last: 4, want: []time.Duration{3}},
		{name: "two", total: 5, last: 3, want: []time.Duration{3, 2}},
		{name: "more than are kept", total: 500, last: 0, want: []time.Duration{3, 2, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := newPauses(debug.GCStats{NumGC: tt.total, Pause: recent}, tt.last)

			if !slices.Equal(got, tt.want) {
				t.Errorf("newPauses = %v, want %v", got, tt.want)
			}
		})
	}
}
