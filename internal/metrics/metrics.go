// Package metrics defines Relay's Prometheus metrics in one place and
// exposes them on a private registry so tests can build isolated instances.
package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// taskDurationBuckets cover fast replays through slow activity timeouts.
var taskDurationBuckets = []float64{
	0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60,
}

// httpDurationBuckets cover typical API calls. Long-lived SSE streams land
// in the +Inf bucket, which is expected for that route.
var httpDurationBuckets = []float64{
	0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10,
}

// Metrics is a nil-safe recorder backed by its own Prometheus registry.
// Every method tolerates a nil receiver so callers can leave metrics
// unconfigured in tests without branching.
type Metrics struct {
	registry *prometheus.Registry

	executionsTotal    *prometheus.CounterVec
	tasksClaimedTotal  *prometheus.CounterVec
	taskDuration       *prometheus.HistogramVec
	taskRetriesTotal   *prometheus.CounterVec
	leasesExpiredTotal prometheus.Counter
	httpRequestsTotal  *prometheus.CounterVec
	httpRequestDur     *prometheus.HistogramVec
}

// New builds the collectors and registers them on a fresh registry.
func New() *Metrics {
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		executionsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "relay",
			Name:      "executions_total",
			Help:      "Executions that reached a terminal status, labeled by workflow and terminal status.",
		}, []string{"workflow", "status"}),
		tasksClaimedTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "relay",
			Name:      "tasks_claimed_total",
			Help:      "Tasks leased by workers, labeled by task kind.",
		}, []string{"kind"}),
		taskDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "relay",
			Name:      "task_duration_seconds",
			Help:      "Time spent processing a claimed task, including failed attempts.",
			Buckets:   taskDurationBuckets,
		}, []string{"kind"}),
		taskRetriesTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "relay",
			Name:      "task_retries_total",
			Help:      "Failed task attempts released back to the queue for another try.",
		}, []string{"kind"}),
		leasesExpiredTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Namespace: "relay",
			Name:      "leases_expired_total",
			Help:      "Tasks whose worker lease expired and were requeued by the reaper.",
		}),
		httpRequestsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: "relay",
			Name:      "http_requests_total",
			Help:      "HTTP requests served, labeled by method, normalized route and status code.",
		}, []string{"method", "route", "status"}),
		httpRequestDur: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Namespace: "relay",
			Name:      "http_request_duration_seconds",
			Help:      "HTTP request latency, labeled by method, normalized route and status code.",
			Buckets:   httpDurationBuckets,
		}, []string{"method", "route", "status"}),
	}

	m.registry.MustRegister(
		m.executionsTotal,
		m.tasksClaimedTotal,
		m.taskDuration,
		m.taskRetriesTotal,
		m.leasesExpiredTotal,
		m.httpRequestsTotal,
		m.httpRequestDur,
		collectors.NewGoCollector(),
	)
	return m
}

// ExecutionFinished counts one execution that reached a terminal status.
func (m *Metrics) ExecutionFinished(workflow, status string) {
	if m == nil {
		return
	}
	m.executionsTotal.WithLabelValues(workflow, status).Inc()
}

// TaskClaimed counts one task successfully leased by a worker.
func (m *Metrics) TaskClaimed(kind string) {
	if m == nil {
		return
	}
	m.tasksClaimedTotal.WithLabelValues(kind).Inc()
}

// ObserveTaskDuration records how long one task attempt took to process.
func (m *Metrics) ObserveTaskDuration(kind string, d time.Duration) {
	if m == nil {
		return
	}
	m.taskDuration.WithLabelValues(kind).Observe(d.Seconds())
}

// TaskRetried counts one failed task attempt that was requeued.
func (m *Metrics) TaskRetried(kind string) {
	if m == nil {
		return
	}
	m.taskRetriesTotal.WithLabelValues(kind).Inc()
}

// AddLeasesExpired counts tasks requeued after their lease expired.
func (m *Metrics) AddLeasesExpired(n int64) {
	if m == nil || n <= 0 {
		return
	}
	m.leasesExpiredTotal.Add(float64(n))
}

// ObserveHTTPRequest records latency and request count for one response.
// route must be a normalized route pattern, never a raw path with IDs.
func (m *Metrics) ObserveHTTPRequest(method, route string, status int, d time.Duration) {
	if m == nil {
		return
	}
	statusLabel := strconv.Itoa(status)
	labels := []string{method, route, statusLabel}
	m.httpRequestsTotal.WithLabelValues(labels...).Inc()
	m.httpRequestDur.WithLabelValues(labels...).Observe(d.Seconds())
}

// Handler serves the Prometheus text exposition for this registry.
func (m *Metrics) Handler() http.Handler {
	if m == nil {
		return http.NotFoundHandler()
	}
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}
