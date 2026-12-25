package media

import (
	"log"
	"net/http"
	"strconv"

	"github.com/labstack/echo/v4"
	"github.com/ltless/prism/internal/auth"
)

// Similar returns media ranked by visual similarity to the given item using
// stored CLIP embeddings.
func (h *Handler) Similar(c echo.Context) error {
	claims, err := auth.GetClaimsOrErr(c)
	if err != nil {
		return err
	}

	id := c.Param("id")
	ctx := c.Request().Context()
	unlocked := h.vaultMgr.Unlocked(c, claims.UserID)

	item, err := h.svc.Get(ctx, claims.UserID, id)
	if err != nil {
		return echo.NewHTTPError(http.StatusNotFound, "media not found")
	}
	// Vault items stay hidden while locked, same as GET /media/:id.
	if item.IsVault && !unlocked {
		return echo.NewHTTPError(http.StatusNotFound, "media not found")
	}

	limit, _ := strconv.Atoi(c.QueryParam("limit"))
	resp, err := h.svc.FindSimilar(ctx, claims.UserID, id, unlocked, limit)
	if err != nil {
		log.Printf("Similar error: %v", err)
		return echo.NewHTTPError(http.StatusInternalServerError, "internal error")
	}
	return c.JSON(http.StatusOK, resp)
}
