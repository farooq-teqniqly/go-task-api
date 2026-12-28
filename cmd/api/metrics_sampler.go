package main

import (
	"context"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"time"

	"github.com/getsentry/sentry-go"
)

// sampleInterval is how often the gauges and GC pauses are sent.
const sampleInterval = 10 * time.Second

// startSampler sends the pool's and the Go runtime's metrics to ctx's Sentry hub every
// interval, until ctx is done or the returned function is called. That function waits for the
// sampling goroutine to exit. acquiredConns returns how many of the pool's connections are in
// use.
func startSampler(ctx context.Context, interval time.Duration, acquiredConns func() int32) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	// Read before the goroutine starts, so that every later collection is reported.
	var gc debug.GCStats
	debug.ReadGCStats(&gc)

	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		meter := sentry.NewMeter(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
			meter.Gauge("db.pool.acquired_connections", float64(acquiredConns()))
			meter.Gauge("runtime.memory_bytes", float64(memoryBytes()), sentry.WithUnit(sentry.UnitByte))
			meter.Gauge("runtime.goroutines", float64(runtime.NumGoroutine()))

			last := gc.NumGC
			debug.ReadGCStats(&gc)
			for _, pause := range newPauses(gc, last) {
				meter.Distribution("runtime.gc_pause", milliseconds(pause), sentry.WithUnit(sentry.UnitMillisecond))
			}
		}
	}()

	return func() {
		cancel()
		<-done
	}
}

// memoryBytes is the memory the Go runtime holds and has not returned to the operating
// system, which is what counts against a container's memory limit and what GOMEMLIMIT
// bounds.
func memoryBytes() uint64 {
	samples := []metrics.Sample{
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
	}
	metrics.Read(samples)

	return samples[0].Value.Uint64() - samples[1].Value.Uint64()
}

// newPauses returns the pauses of the collections after the first last ones, most recent
// first. The runtime keeps a limited history, so older ones can be lost.
func newPauses(stats debug.GCStats, last int64) []time.Duration {
	return stats.Pause[:min(stats.NumGC-last, int64(len(stats.Pause)))]
}

func milliseconds(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}
