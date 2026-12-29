package metrics

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/labstack/echo/v4"
)

// Default is the process-wide registry. Handlers and middleware increment
// counters directly; there's no setup step and no config to get wrong.
var Default = New()

type counter struct {
	value atomic.Int64
}

type gauge struct {
	value atomic.Int64
}

// Metrics is a small Prometheus-text registry. Counters cover cumulative
// events (request rate, upload failures, vault lockouts) and gauges cover
// point-in-time state (processing backlog, consecutive maintenance failures).
// No dependencies; labels are baked into the metric name.
type Metrics struct {
	mu       sync.Mutex
	counters map[string]*counter
	gauges   map[string]*gauge
}

func New() *Metrics {
	return &Metrics{
		counters: map[string]*counter{},
		gauges:   map[string]*gauge{},
	}
}

// Add changes a named counter by delta, creating it on first use.
func (m *Metrics) Add(name string, delta int64) {
	m.mu.Lock()
	c := m.counters[name]
	if c == nil {
		c = &counter{}
		m.counters[name] = c
	}
	m.mu.Unlock()
	c.value.Add(delta)
}

// Inc increments a named counter by one.
func (m *Metrics) Inc(name string) { m.Add(name, 1) }

// SetGauge records the current value of a point-in-time measurement.
func (m *Metrics) SetGauge(name string, value int64) {
	m.mu.Lock()
	g := m.gauges[name]
	if g == nil {
		g = &gauge{}
		m.gauges[name] = g
	}
	m.mu.Unlock()
	g.value.Store(value)
}

// Handler renders all counters and gauges in Prometheus text exposition format.
func (m *Metrics) Handler(c echo.Context) error {
	m.mu.Lock()
	counterNames := make([]string, 0, len(m.counters))
	for n := range m.counters {
		counterNames = append(counterNames, n)
	}
	counters := make(map[string]*counter, len(m.counters))
	for n, cv := range m.counters {
		counters[n] = cv
	}
	gaugeNames := make([]string, 0, len(m.gauges))
	for n := range m.gauges {
		gaugeNames = append(gaugeNames, n)
	}
	gauges := make(map[string]*gauge, len(m.gauges))
	for n, gv := range m.gauges {
		gauges[n] = gv
	}
	m.mu.Unlock()

	sort.Strings(counterNames)
	sort.Strings(gaugeNames)
	out := "# TYPE prism counter\n"
	for _, n := range counterNames {
		out += fmt.Sprintf("%s %d\n", n, counters[n].value.Load())
	}
	if len(gaugeNames) > 0 {
		out += "# TYPE prism gauge\n"
		for _, n := range gaugeNames {
			out += fmt.Sprintf("%s %d\n", n, gauges[n].value.Load())
		}
	}
	return c.String(http.StatusOK, out)
}

// Middleware wraps every request, recording status class and seconds spent.
func (m *Metrics) Middleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		start := time.Now()
		err := next(c)
		code := c.Response().Status
		if err != nil {
			if he, ok := err.(*echo.HTTPError); ok {
				code = he.Code
			} else {
				code = http.StatusInternalServerError
			}
		}
		class := strconv.Itoa(code/100) + "xx"
		m.Inc(`prism_http_requests_total{status="` + class + `"}`)
		m.Add(`prism_http_duration_ms_total{status="`+class+`"}`, time.Since(start).Milliseconds())
		return err
	}
}
