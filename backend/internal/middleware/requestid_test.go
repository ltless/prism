package middleware

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v4"
)

func TestRequestID_GeneratesAndEchoesHeader(t *testing.T) {
	e := echo.New()
	e.Use(RequestID())
	e.GET("/ping", func(c echo.Context) error {
		return c.String(http.StatusOK, RequestIDFromContext(c))
	})

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	headerID := rec.Header().Get(RequestIDHeader)
	if !validRequestID(headerID) {
		t.Fatalf("generated request id %q is not valid", headerID)
	}
	if rec.Body.String() != headerID {
		t.Fatalf("context id %q != response header %q", rec.Body.String(), headerID)
	}
}

func TestRequestID_ReusesSafeInboundID(t *testing.T) {
	e := echo.New()
	e.Use(RequestID())
	e.GET("/ping", func(c echo.Context) error {
		return c.String(http.StatusOK, RequestIDFromContext(c))
	})

	req := httptest.NewRequest(http.MethodGet, "/ping", nil)
	req.Header.Set(RequestIDHeader, "req-12345678")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if got := rec.Header().Get(RequestIDHeader); got != "req-12345678" {
		t.Fatalf("response request id = %q, want req-12345678", got)
	}
	if got := rec.Body.String(); got != "req-12345678" {
		t.Fatalf("context request id = %q, want req-12345678", got)
	}
}

func TestRequestID_ReplacesUnsafeInboundID(t *testing.T) {
	for _, inbound := range []string{"short", "bad id with spaces", "line\nbreak", "x" + string(make([]byte, 200))} {
		e := echo.New()
		e.Use(RequestID())
		e.GET("/ping", func(c echo.Context) error {
			return c.String(http.StatusOK, RequestIDFromContext(c))
		})

		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		req.Header.Set(RequestIDHeader, inbound)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		got := rec.Header().Get(RequestIDHeader)
		if got == inbound || !validRequestID(got) {
			t.Fatalf("unsafe inbound id %q produced %q", inbound, got)
		}
	}
}

type captureHandler struct {
	mu      sync.Mutex
	records []slog.Record
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	h.records = append(h.records, r.Clone())
	h.mu.Unlock()
	return nil
}

func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }

func (h *captureHandler) WithGroup(string) slog.Handler { return h }

func (h *captureHandler) snapshot() []slog.Record {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]slog.Record, len(h.records))
	copy(out, h.records)
	return out
}

func TestQuietLogger_LogsServerErrorsWithRequestID(t *testing.T) {
	prev := slog.Default()
	capture := &captureHandler{}
	slog.SetDefault(slog.New(capture))
	t.Cleanup(func() { slog.SetDefault(prev) })

	e := echo.New()
	e.Use(RequestID())
	e.Use(QuietLogger())
	e.GET("/boom", func(c echo.Context) error {
		return echo.NewHTTPError(http.StatusInternalServerError, "boom")
	})

	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	req.Header.Set(RequestIDHeader, "req-boom-123")
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}

	records := capture.snapshot()
	if len(records) != 1 {
		t.Fatalf("captured %d log records, want 1", len(records))
	}
	attrs := map[string]any{}
	records[0].Attrs(func(a slog.Attr) bool {
		attrs[a.Key] = a.Value.Any()
		return true
	})
	if attrs["event"] != "http_request" {
		t.Fatalf("event = %v, want http_request", attrs["event"])
	}
	if attrs["request_id"] != "req-boom-123" {
		t.Fatalf("request_id = %v, want req-boom-123", attrs["request_id"])
	}
	if attrs["status"] != int64(http.StatusInternalServerError) {
		t.Fatalf("status = %v, want 500", attrs["status"])
	}
	if attrs["method"] != http.MethodGet || attrs["path"] != "/boom" {
		t.Fatalf("method/path = %v/%v, want GET//boom", attrs["method"], attrs["path"])
	}
}

func TestQuietLogger_SkipsFastSuccessfulRequests(t *testing.T) {
	prev := slog.Default()
	capture := &captureHandler{}
	slog.SetDefault(slog.New(capture))
	t.Cleanup(func() { slog.SetDefault(prev) })

	e := echo.New()
	e.Use(RequestID())
	e.Use(QuietLogger())
	e.GET("/ok", func(c echo.Context) error { return c.NoContent(http.StatusOK) })

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ok", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := len(capture.snapshot()); got != 0 {
		t.Fatalf("captured %d records for fast 200, want 0", got)
	}
}

func TestQuietLogger_LogsSlowRequests(t *testing.T) {
	prev := slog.Default()
	capture := &captureHandler{}
	slog.SetDefault(slog.New(capture))
	t.Cleanup(func() { slog.SetDefault(prev) })

	e := echo.New()
	e.Use(RequestID())
	e.Use(QuietLogger())
	e.GET("/slow", func(c echo.Context) error {
		time.Sleep(510 * time.Millisecond)
		return c.NoContent(http.StatusOK)
	})

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/slow", nil))
	if got := len(capture.snapshot()); got != 1 {
		t.Fatalf("captured %d records for slow request, want 1", got)
	}
}
