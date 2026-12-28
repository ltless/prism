package media

import (
	"log"
	"net/http"
	"regexp"
	"strconv"

	"github.com/labstack/echo/v4"
	"github.com/ltless/prism/internal/auth"
)

// requireClaims wraps auth.GetClaimsOrErr so handlers share one call site.
func requireClaims(c echo.Context) (*auth.Claims, error) {
	return auth.GetClaimsOrErr(c)
}

// internalError logs the underlying error and returns a generic 500 to the client.
func internalError(op string, err error) error {
	log.Printf("%s: %v", op, err)
	return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
}

// controlCharRe matches raw control bytes (0x00-0x1F, 0x7F) and their JSON
// unicode escape forms (\u0000-\u001f, \u007f). Go's json.Marshal encodes
// control chars as \u00XX escape sequences, so after marshaling the raw bytes
// are gone — only escapes remain. PostgreSQL JSONB rejects \u0000 with
// SQLSTATE 22P05. We strip all control char escapes to be safe.
var controlCharRe = regexp.MustCompile(`[\x00-\x1f\x7f]|\\u000[0-9a-fA-F]|\\u001[0-9a-fA-F]|\\u007[fF]`)

// sanitizeMetadata strips control characters from a JSON string so it can be
// safely stored in a PostgreSQL JSONB column.
func sanitizeMetadata(s string) string {
	return controlCharRe.ReplaceAllString(s, "")
}

func parseInt(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
