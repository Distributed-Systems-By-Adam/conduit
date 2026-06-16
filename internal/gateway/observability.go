package gateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

const (
	traceIDByteLength = 16
	microsPerMilli    = 1000.0
	unknownTraceID    = "trace-unknown"
)

// traceContextKey scopes the per-request trace stored on the request context.
type traceContextKey struct{}

// pluginTiming records how long a single plugin hook round trip took.
type pluginTiming struct {
	plugin   string
	hook     string
	duration time.Duration
}

// pluginTimingLog is the JSON/text-friendly projection of a pluginTiming.
type pluginTimingLog struct {
	Plugin string  `json:"plugin"`
	Hook   string  `json:"hook"`
	Ms     float64 `json:"ms"`
}

// String renders a compact per-plugin timing for slog's text handler.
func (timing pluginTimingLog) String() string {
	return fmt.Sprintf("%s:%s=%.3fms", timing.Plugin, timing.Hook, timing.Ms)
}

// requestTrace accumulates per-request timing for one structured log line.
type requestTrace struct {
	id            string
	start         time.Time
	upstream      time.Duration
	pluginTimings []pluginTiming
}

// newRequestTrace starts a trace clock for the given trace id.
func newRequestTrace(traceID string) *requestTrace {
	return &requestTrace{id: traceID, start: time.Now()}
}

// recordPlugin appends one plugin hook round-trip duration.
func (trace *requestTrace) recordPlugin(hook, plugin string, duration time.Duration) {
	if trace == nil {
		return
	}
	trace.pluginTimings = append(trace.pluginTimings, pluginTiming{
		plugin:   plugin,
		hook:     hook,
		duration: duration,
	})
}

// recordUpstream stores how long the upstream proxy call took.
func (trace *requestTrace) recordUpstream(duration time.Duration) {
	if trace == nil {
		return
	}
	trace.upstream = duration
}

// log emits the single structured per-request latency line.
func (trace *requestTrace) log(logger *slog.Logger, request *http.Request, status int) {
	if trace == nil || logger == nil {
		return
	}
	logger.Info(
		"request completed",
		"traceId", trace.id,
		"method", request.Method,
		"path", request.URL.Path,
		"status", status,
		"totalMs", durationMillis(time.Since(trace.start)),
		"upstreamMs", durationMillis(trace.upstream),
		"plugins", trace.pluginTimingLogs(),
	)
}

func (trace *requestTrace) pluginTimingLogs() []pluginTimingLog {
	logs := make([]pluginTimingLog, 0, len(trace.pluginTimings))
	for _, timing := range trace.pluginTimings {
		logs = append(logs, pluginTimingLog{
			Plugin: timing.plugin,
			Hook:   timing.hook,
			Ms:     durationMillis(timing.duration),
		})
	}
	return logs
}

// newTraceID returns a random hex trace id, falling back on a marker on error.
func newTraceID() string {
	buffer := make([]byte, traceIDByteLength)
	if _, err := rand.Read(buffer); err != nil {
		return unknownTraceID
	}
	return hex.EncodeToString(buffer)
}

func durationMillis(duration time.Duration) float64 {
	return float64(duration.Microseconds()) / microsPerMilli
}

func withRequestTrace(ctx context.Context, trace *requestTrace) context.Context {
	return context.WithValue(ctx, traceContextKey{}, trace)
}

func requestTraceFrom(ctx context.Context) *requestTrace {
	trace, _ := ctx.Value(traceContextKey{}).(*requestTrace)
	return trace
}

// statusRecorder wraps a ResponseWriter to capture the final status code.
type statusRecorder struct {
	http.ResponseWriter
	statusCode int
}

func newStatusRecorder(writer http.ResponseWriter) *statusRecorder {
	return &statusRecorder{ResponseWriter: writer, statusCode: http.StatusOK}
}

func (recorder *statusRecorder) WriteHeader(code int) {
	recorder.statusCode = code
	recorder.ResponseWriter.WriteHeader(code)
}

func (recorder *statusRecorder) status() int {
	return recorder.statusCode
}
