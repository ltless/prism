package middleware

import (
	"log/slog"
	"time"

	"github.com/labstack/echo/v4"
)

// QuietLogger replaces Echo's default request logger. It only emits structured
// entries when the response status is >=500 (server error) or the request took
// longer than 500ms (slow). Normal traffic stays silent. RequestID middleware
// runs before this so request_id always correlates with client traces.
func QuietLogger() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			start := time.Now()
			err := next(c)
			elapsed := time.Since(start)
			status := c.Response().Status
			if err != nil {
				if he, ok := err.(*echo.HTTPError); ok {
					status = he.Code
				} else {
					status = 500
				}
			}
			if status >= 500 || elapsed > 500*time.Millisecond {
				level := slog.LevelWarn
				if status >= 500 {
					level = slog.LevelError
				}
				slog.Log(c.Request().Context(), level, "http request",
					"event", "http_request",
					"request_id", RequestIDFromContext(c),
					"method", c.Request().Method,
					"path", c.Path(),
					"status", status,
					"duration_ms", elapsed.Milliseconds(),
				)
			}
			return err
		}
	}
}
