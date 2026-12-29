package middleware

import (
	"crypto/rand"
	"encoding/hex"

	"github.com/labstack/echo/v4"
)

// RequestIDHeader is returned on every response and accepted from callers so a
// request can be correlated across logs, proxies and async processing jobs.
const RequestIDHeader = "X-Request-ID"

const requestIDContextKey = "request_id"

// RequestID assigns a request id when the caller did not supply a safe one.
// Inbound values are restricted to a conservative charset/length so a client
// cannot inject newlines or oversized values into structured logs and headers.
func RequestID() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			id := c.Request().Header.Get(RequestIDHeader)
			if !validRequestID(id) {
				id = newRequestID()
			}
			c.Set(requestIDContextKey, id)
			c.Response().Header().Set(RequestIDHeader, id)
			return next(c)
		}
	}
}

// RequestIDFromContext returns the request id assigned by RequestID middleware.
func RequestIDFromContext(c echo.Context) string {
	if v, ok := c.Get(requestIDContextKey).(string); ok {
		return v
	}
	return ""
}

func validRequestID(id string) bool {
	if len(id) < 8 || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		ch := id[i]
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' || ch == '.' {
			continue
		}
		return false
	}
	return true
}

func newRequestID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand failing is effectively unrecoverable for a process, but
		// keep serving with a deterministic-looking fallback rather than panic.
		return "req-fallback"
	}
	return hex.EncodeToString(b[:])
}
